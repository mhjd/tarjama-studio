package studio

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// Validate the producer's attestation before committing or ACKing the job.
// The broker separately verifies the FLAC hash and decoding.
func validateOnepassResultFile(path, manifestSHA string, samples int64, want inputFingerprint) error {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 2048 {
		return ErrConflict
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if uniqueJSON(check, 0) != nil {
		return ErrConflict
	}
	if _, err = check.Token(); err != io.EOF {
		return ErrConflict
	}
	var result struct {
		Version     int    `json:"version"`
		ManifestSHA string `json:"manifest_sha256"`
		Size        int64  `json:"size"`
		SHA         string `json:"sha256"`
		Samples     int64  `json:"samples"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&result) != nil || result.Version != 1 || result.ManifestSHA != manifestSHA || result.Size != want.Size || result.SHA != want.SHA256 || result.Samples != samples {
		return ErrConflict
	}
	return nil
}
