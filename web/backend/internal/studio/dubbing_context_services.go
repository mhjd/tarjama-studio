package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
)

// Only a single filtered JSON receipt may authorize subdivision.
func readContextFailure(ctx context.Context, c *IsolatedClient, remote string) (*contextSubdivisionStop, error) {
	base, err := operationPath(remote)
	if err != nil {
		return nil, err
	}
	res, err := c.do(ctx, "GET", base+"/diagnostics", nil, 0, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(raw) > 8192 {
		return nil, ErrConflict
	}
	tokens := json.NewDecoder(bytes.NewReader(raw))
	tokens.UseNumber()
	if uniqueJSON(tokens, 0) != nil {
		return nil, errors.New("Diagnostic vocal non structuré à préserver")
	}
	if _, err = tokens.Token(); err != io.EOF {
		return nil, ErrConflict
	}
	var d struct {
		Event     string `json:"event"`
		Category  string `json:"category"`
		Context   *int   `json:"context_tokens"`
		Limit     *int   `json:"frame_limit"`
		Frames    *int   `json:"frames"`
		Exit      *int   `json:"exit_code"`
		Prompt    *int   `json:"prompt_positions"`
		Safety    *int   `json:"safety_positions"`
		Reason    string `json:"reason"`
		Exception string `json:"exception_type"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil {
		return nil, ErrConflict
	}
	if d.Event != "qwen_engine_failed" || (d.Category != "context_exhausted" && d.Category != "generation_limit") {
		return nil, nil
	}
	if d.Context != nil && *d.Context != 1536 || d.Limit != nil && *d.Limit != 768 || d.Safety != nil && *d.Safety != 32 || d.Prompt != nil && (*d.Prompt < 0 || *d.Prompt > 1<<20) || d.Frames != nil && (*d.Frames < 0 || *d.Frames > 1<<20) {
		return nil, ErrConflict
	}
	return &contextSubdivisionStop{Category: d.Category, RemoteID: remote}, nil
}
func (s *Store) recordContextFailure(ctx context.Context, w DubbingWork, key, remote, profile, inputSHA, category string) error {
	if !validSHA(inputSHA) || !safeID.MatchString(remote) || (category != "context_exhausted" && category != "generation_limit") || profile != "tarjama-tts-qwen-4cpu-v1" {
		return ErrConflict
	}
	tag, err := s.DB.Exec(ctx, `INSERT INTO dubbing_context_failures(operation_key,remote_id,category,input_sha256,profile) SELECT o.key,o.remote_id,$4,$5,o.profile FROM dubbing_operations o JOIN dubbing_jobs d ON d.id=o.job_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE o.key=$1 AND o.remote_id=$2 AND o.profile=$3 AND o.job_id=$6 AND NOT o.retired AND NOT o.cancel_requested AND d.state='running' AND d.lease=$7 AND d.lease_until>now() AND d.source_version=$8 AND d.generation=$9 AND (p.document->>'version')::bigint=$8 AND (p.document->>'generation')::bigint=$9 ON CONFLICT(operation_key) DO UPDATE SET operation_key=EXCLUDED.operation_key WHERE dubbing_context_failures.remote_id=EXCLUDED.remote_id AND dubbing_context_failures.category=EXCLUDED.category AND dubbing_context_failures.input_sha256=EXCLUDED.input_sha256 AND dubbing_context_failures.profile=EXCLUDED.profile`, key, remote, profile, category, inputSHA, w.ID, w.Lease, w.Version, w.Generation)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

type brokerContextServices struct {
	Counter      *brokerContextCounter
	Models       *BrokerDubbingExecutor
	RunnerSHA256 string
}

func (s *brokerContextServices) Count(ctx context.Context, p []byte) (contextCountReceipt, error) {
	if s.Counter == nil {
		return contextCountReceipt{}, ErrConflict
	}
	return s.Counter.Count(ctx, p)
}
func (s *brokerContextServices) Synthesize(ctx context.Context, w DubbingWork, key string, payload []byte) (contextFragmentOutput, error) {
	var empty contextFragmentOutput
	if s.Models == nil || s.RunnerSHA256 != qualifiedContextRunnerSHA {
		return empty, ErrConflict
	}
	text, err := contextTextFromPayload(payload)
	if err != nil {
		return empty, err
	}
	models := *s.Models
	models.contextKey = key
	models.contextText = text
	models.contextRunnerSHA = s.RunnerSHA256
	unit, err := models.Prepare(ctx, w)
	if err != nil {
		return empty, err
	}
	if unit == nil {
		return empty, ErrConflict
	}
	cp := unit.Checkpoint()
	return contextFragmentOutput{RemoteID: cp.RemoteID, SHA256: cp.ArtifactSHA256, AudioMS: cp.AudioMS, FinishReason: "runner_guard_passed", RunnerSHA256: s.RunnerSHA256}, nil
}
func (s *brokerContextServices) Verify(ctx context.Context, key string, n dubbingContextNode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Models == nil {
		return ErrConflict
	}
	_, err := verifyContextWAV(s.Models.Root, key, n)
	return err
}
func (s *brokerContextServices) Acknowledge(ctx context.Context, remote string) error {
	if s.Models == nil || s.Models.Client == nil {
		return ErrConflict
	}
	return s.Models.Client.action(ctx, remote, "ack")
}
func (s *brokerContextServices) Assemble(ctx context.Context, w DubbingWork, nodes []dubbingContextNode) (PreparedDubbingUnit, error) {
	if s.Models == nil {
		return nil, ErrConflict
	}
	return assembleContextWAV(ctx, s.Models.Root, w, nodes)
}
