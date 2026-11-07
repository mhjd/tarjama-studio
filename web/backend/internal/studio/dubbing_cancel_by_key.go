package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

// Candidate protocol, not wired to the public worker until the broker
// contract and the cancel/create race have been qualified together.
var dubbingBrokerKeyPattern = regexp.MustCompile(`^dub-[a-f0-9]{64}$`)

type dubbingKeyCancellation struct {
	Key      string `json:"key"`
	Fence    string `json:"fence"`
	JobID    string `json:"job_id,omitempty"`
	JobState string `json:"job_state,omitempty"`
}

// A closed fence prevents late creates, but an existing job still needs GET,
// terminal reconciliation and ACK before its local operation can be retired.
func (c *IsolatedClient) cancelDubbingByKey(ctx context.Context, key string) (dubbingKeyCancellation, error) {
	var receipt dubbingKeyCancellation
	if c == nil || !dubbingBrokerKeyPattern.MatchString(key) {
		return receipt, ErrConflict
	}
	body, err := json.Marshal(struct {
		Key string `json:"key"`
	}{key})
	if err != nil {
		return receipt, err
	}
	resp, err := c.do(ctx, http.MethodPost, "/v1/jobs/cancel-by-key", bytes.NewReader(body), int64(len(body)), map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return receipt, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(data) > 4096 {
		return receipt, errors.New("Reçu d'annulation par clé invalide")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&receipt) != nil {
		return dubbingKeyCancellation{}, errors.New("Reçu d'annulation par clé invalide")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return dubbingKeyCancellation{}, errors.New("Reçu d'annulation par clé invalide")
	}
	if (receipt.Key != "" && receipt.Key != key) || receipt.Fence != "closed" || (resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted) || (receipt.JobID == "" && receipt.JobState != "") || (receipt.JobID != "" && (!safeID.MatchString(receipt.JobID) || !(dubbingRemotePending(receipt.JobState) || remoteTerminal(receipt.JobState)))) {
		return dubbingKeyCancellation{}, errors.New("Reçu d'annulation par clé incohérent")
	}
	return receipt, nil
}
