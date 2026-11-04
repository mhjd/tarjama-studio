package studio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareTwoLotFinalInputs(t *testing.T) {
	root := t.TempDir()
	paths := []string{filepath.Join(root, "first"), filepath.Join(root, "second")}
	plan := finalAudioPlan{Version: 1, SampleRate: 48000, OutputSamples: 96000}
	for i, name := range []string{"part-0000.flac", "part-0001.flac"} {
		if err := os.WriteFile(paths[i], []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		fp, err := fingerprint(paths[i], 16<<20)
		if err != nil {
			t.Fatal(err)
		}
		plan.Parts = append(plan.Parts, finalAudioPart{Name: name, Size: fp.Size, SHA256: fp.SHA256, Samples: 48000})
	}
	got, err := prepareTwoLotFinalInputs(plan, paths)
	if err != nil || len(got.Paths) != 2 || len(got.Identity) != 3 {
		t.Fatal("valid plan", err)
	}
	var decoded finalAudioPlan
	if err = json.Unmarshal(got.Manifest, &decoded); err != nil || decoded.OutputSamples != plan.OutputSamples {
		t.Fatal("manifest", err)
	}
	bad := plan
	bad.Parts = append([]finalAudioPart(nil), plan.Parts...)
	bad.Parts[0].Name = "../other.flac"
	if _, err = prepareTwoLotFinalInputs(bad, paths); err == nil {
		t.Fatal("arbitrary filename accepted")
	}
	bad = plan
	bad.OutputSamples--
	if _, err = prepareTwoLotFinalInputs(bad, paths); err == nil {
		t.Fatal("sample mismatch accepted")
	}
	if err = os.WriteFile(paths[1], []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareTwoLotFinalInputs(plan, paths); err == nil {
		t.Fatal("tampered part accepted")
	}
	if err = os.Remove(paths[1]); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(paths[0], paths[1]); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareTwoLotFinalInputs(plan, paths); err == nil {
		t.Fatal("symlink accepted")
	}
}
