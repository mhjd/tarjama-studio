package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCancelledTakeAuditKeepsCommittedPrefixAndRejectsTampering(t *testing.T) {
	root := t.TempDir()
	pin := strings.Repeat("a", 32)
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Version: 1, Generation: 1, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Paragraphs: []DubbingParagraph{{Start: 0, End: 4000, Text: "Bonjour."}, {Start: 4000, End: 8000, Text: "Salut."}}}
	var rows []recoveryCheckpoint
	for i, phase := range []string{"synthesize", "align", "synthesize"} {
		ordinal := i / 2
		prev := w
		prev.Ordinal = ordinal
		prev.Phase = phase
		key, err := dubbingOperationKey(prev)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, key)
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		name, data := "audio.wav", []byte("synthetic audio")
		if phase == "align" {
			name = "alignment.json"
			data = []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.8}]}`)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		cp := DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(sum[:]), SourcePinID: pin, AudioMS: 1000, SourceMS: 4000, TextChars: len([]rune(w.Paragraphs[ordinal].Text))}
		rows = append(rows, recoveryCheckpoint{Ordinal: ordinal, Phase: phase, Checkpoint: cp})
	}
	got, err := auditCancelledTakes(w, pin, root, rows)
	if err != nil || got.Synthesized != 2 || got.Aligned != 1 || got.NextOrdinal != 1 || got.NextPhase != "align" {
		t.Fatal(got, err)
	}
	gap := append([]recoveryCheckpoint(nil), rows...)
	gap[1].Ordinal = 1
	if _, err = auditCancelledTakes(w, pin, root, gap); err == nil {
		t.Fatal("non-contiguous checkpoints accepted")
	}
	altered := w
	altered.Voice = "1770"
	if _, err = auditCancelledTakes(altered, pin, root, rows); err == nil {
		t.Fatal("different voice accepted")
	}
	badPin := strings.Repeat("b", 32)
	if _, err = auditCancelledTakes(w, badPin, root, rows); err == nil {
		t.Fatal("wrong historical pin accepted")
	}
	mixed := append([]recoveryCheckpoint(nil), rows...)
	mixed[len(mixed)-1].Checkpoint.SourcePinID = badPin
	if _, err = auditCancelledTakes(w, pin, root, mixed); err == nil {
		t.Fatal("mixed pins accepted without identity proof")
	}
	prev := w
	prev.Ordinal = 0
	prev.Phase = "synthesize"
	key, _ := dubbingOperationKey(prev)
	path := filepath.Join(root, key, "audio.wav")
	if err = os.WriteFile(path, []byte("modified audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = auditCancelledTakes(w, pin, root, rows); err == nil {
		t.Fatal("modified audio accepted")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("/etc/passwd", path); err != nil {
		t.Fatal(err)
	}
	if _, err = auditCancelledTakes(w, pin, root, rows); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestCancelledTakeAuditThirtyFourCompletedPairs(t *testing.T) {
	root := t.TempDir()
	pin := strings.Repeat("a", 32)
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Version: 1, Generation: 1, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe}
	for i := 0; i < 36; i++ {
		w.Paragraphs = append(w.Paragraphs, DubbingParagraph{Start: int64(i) * 4000, End: int64(i+1) * 4000, Text: "Bonjour."})
	}
	var rows []recoveryCheckpoint
	for i := 0; i < 34; i++ {
		for _, phase := range []string{"synthesize", "align"} {
			prev := w
			prev.Ordinal = i
			prev.Phase = phase
			key, err := dubbingOperationKey(prev)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, key)
			if err = os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			name, data := "audio.wav", []byte("synthetic audio")
			if phase == "align" {
				name = "alignment.json"
				data = []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.8}]}`)
			}
			if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			rows = append(rows, recoveryCheckpoint{Ordinal: i, Phase: phase, Checkpoint: DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(sum[:]), SourcePinID: pin, AudioMS: 1000, SourceMS: 4000, TextChars: 8}})
		}
	}
	got, err := auditCancelledTakes(w, pin, root, rows)
	if err != nil || got.Synthesized != 34 || got.Aligned != 34 || got.NextOrdinal != 34 || got.NextPhase != "synthesize" {
		t.Fatal(got, err)
	}
	for _, phase := range []string{"synthesize", "align"} {
		prev := w
		prev.Ordinal, prev.Phase = 34, phase
		key, err := dubbingOperationKey(prev)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, key)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		name, data := "audio.wav", []byte("new synthetic audio")
		if phase == "align" {
			name, data = "alignment.json", []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.8}]}`)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		rows = append(rows, recoveryCheckpoint{Ordinal: 34, Phase: phase, Checkpoint: DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(sum[:]), SourcePinID: pin, AudioMS: 1000, SourceMS: 4000, TextChars: 8}})
		got, err = auditCancelledTakes(w, pin, root, rows)
		if err != nil {
			t.Fatal(err)
		}
		if phase == "synthesize" && (got.Synthesized != 35 || got.Aligned != 34 || got.NextOrdinal != 34 || got.NextPhase != "align") {
			t.Fatal("69 checkpoints", got)
		}
		if phase == "align" && (got.Synthesized != 35 || got.Aligned != 35 || got.NextOrdinal != 35 || got.NextPhase != "synthesize") {
			t.Fatal("70 checkpoints", got)
		}
	}
}

func TestRecoveryQualificationCommandRejectsProduction(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	err := DubbingRecoveryQualificationCommand(context.Background(), nil, []string{"--confirmed-private-copy", strings.Repeat("a", 32), strings.Repeat("b", 32), "/tmp/checkpoints"})
	if err == nil {
		t.Fatal("production mode accepted")
	}
}
