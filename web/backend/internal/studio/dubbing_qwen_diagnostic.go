package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
)

var errQwenDiagnosticReview = errors.New("Diagnostic Qwen privé à examiner avant acquittement")

// Only an exact structured category is trusted. Raw diagnostics may contain
// user text or credentials: never write them to the database, files or logs.
func qwenDiagnosticCategory(raw []byte) string {
	var data struct {
		Category string `json:"category"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return "unknown"
	}
	switch data.Category {
	case "out_of_memory", "storage_full", "time_limit", "invalid_input", "model_unavailable":
		return data.Category
	default:
		return "unknown"
	}
}

func (c *IsolatedClient) qwenDiagnosticCategory(ctx context.Context, remote string) string {
	path, err := operationPath(remote)
	if err != nil {
		return "unavailable"
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := c.do(bounded, "GET", path+"/diagnostics", nil, 0, nil)
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32769))
	if err != nil || len(data) > 32768 {
		return "unavailable"
	}
	return qwenDiagnosticCategory(data)
}

// Persist before ACK. A definitive unknown is quarantined for human review;
// temporary retrieval failure can be retried without re-running synthesis.
func (s *Store) prepareQwenFailureDiagnostic(ctx context.Context, c *IsolatedClient, key, remote string) error {
	var priorRemote, category string
	err := s.DB.QueryRow(ctx, `SELECT remote_id,category FROM dubbing_qwen_failure_diagnostics WHERE operation_key=$1`, key).Scan(&priorRemote, &category)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		if priorRemote != remote {
			return ErrConflict
		}
		if category == "unknown" {
			return errQwenDiagnosticReview
		}
		if category != "unavailable" {
			return nil
		}
	}
	category = c.qwenDiagnosticCategory(ctx, remote)
	tag, err := s.DB.Exec(ctx, `INSERT INTO dubbing_qwen_failure_diagnostics(operation_key,remote_id,category) VALUES($1,$2,$3) ON CONFLICT(operation_key) DO UPDATE SET category=EXCLUDED.category,updated_at=now() WHERE dubbing_qwen_failure_diagnostics.remote_id=EXCLUDED.remote_id AND dubbing_qwen_failure_diagnostics.category='unavailable'`, key, remote, category)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	if category == "unknown" || category == "unavailable" {
		return errQwenDiagnosticReview
	}
	return nil
}
