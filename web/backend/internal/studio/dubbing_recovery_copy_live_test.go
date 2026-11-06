package studio

import (
	"encoding/json"
	"os"
	"testing"
)

// Optional private-copy audit: never accesses the broker or writes the source.
func TestPrivateCancelledTakeAudit(t *testing.T) {
	path, root := os.Getenv("TARJAMA_PRIVATE_RECOVERY_JSON"), os.Getenv("TARJAMA_PRIVATE_RECOVERY_ROOT")
	if path == "" || root == "" {
		t.Skip("private copy not supplied")
	}
	var input struct {
		ID         string             `json:"id"`
		Owner      string             `json:"owner"`
		Project    string             `json:"project"`
		Voice      string             `json:"voice"`
		Quality    string             `json:"quality"`
		Recipe     string             `json:"recipe"`
		Version    int64              `json:"version"`
		Generation int64              `json:"generation"`
		Pin        string             `json:"pin"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
		Rows       []struct {
			Ordinal    int               `json:"ordinal"`
			Phase      string            `json:"phase"`
			Checkpoint DubbingCheckpoint `json:"checkpoint"`
		} `json:"rows"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	w := DubbingWork{ID: input.ID, Owner: input.Owner, ProjectID: input.Project, Voice: input.Voice, Quality: input.Quality, Recipe: input.Recipe, Version: input.Version, Generation: input.Generation, Paragraphs: input.Paragraphs}
	rows := make([]recoveryCheckpoint, len(input.Rows))
	for i, r := range input.Rows {
		rows[i] = recoveryCheckpoint{Ordinal: r.Ordinal, Phase: r.Phase, Checkpoint: r.Checkpoint}
	}
	out, err := auditCancelledTakes(w, input.Pin, root, rows)
	if err != nil {
		t.Fatal("private checkpoint audit failed:", err)
	}
	if out.Synthesized != 34 || out.Aligned != 34 || out.NextOrdinal != 34 || out.NextPhase != "synthesize" {
		t.Fatal("unexpected private checkpoint prefix", out)
	}
	t.Logf("PRIVATE_CHECKPOINT_AUDIT_PASS synth=%d align=%d next=%d/%s", out.Synthesized, out.Aligned, out.NextOrdinal, out.NextPhase)
}
