package studio

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestVariableAudioInputsTwoHoursAndSilence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lot.flac")
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprint(path, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	var batches []audioBatch
	var paths []string
	var identities []inputFingerprint
	var at int64
	for i := 0; i < 131; i++ {
		duration := int64(55000)
		if i == 130 {
			duration = 50000
		}
		b := audioBatch{StartMS: at, EndMS: at + duration}
		p, f := "", inputFingerprint{}
		if i == 0 {
			b.TakeIndices = []int{0}
			p, f = path, fp
		}
		batches = append(batches, b)
		paths = append(paths, p)
		identities = append(identities, f)
		at += duration
	}
	if at != 7200000 {
		t.Fatal("fixture duration")
	}
	raw, sha, files, err := prepareVariableAudioInputs(batches, paths, identities, at)
	if err != nil || !validSHA(sha) || len(files) != 1 {
		t.Fatal("valid plan", err)
	}
	var m variableAudioManifest
	if json.Unmarshal(raw, &m) != nil || len(m.Parts) != 131 || m.OutputSamples != 7200000*48 || m.Parts[1].Kind != "silence" {
		t.Fatal("manifest")
	}
	if _, _, _, err = prepareVariableAudioInputs(batches, paths, identities, maxDubbingOutputMS+1); err == nil {
		t.Fatal("output above four hours accepted")
	}
	bad := append([]audioBatch(nil), batches...)
	bad[50].StartMS++
	if _, _, _, err = prepareVariableAudioInputs(bad, paths, identities, at); err == nil {
		t.Fatal("gap accepted")
	}
	paths[1] = path
	if _, _, _, err = prepareVariableAudioInputs(batches, paths, identities, at); err == nil {
		t.Fatal("file in silence accepted")
	}
}

func TestVariableAudioFourHourBoundary(t *testing.T) {
	batches := make([]audioBatch, int(maxDubbingOutputMS/60000))
	paths := make([]string, len(batches))
	identities := make([]inputFingerprint, len(batches))
	for i := range batches {
		batches[i] = audioBatch{StartMS: int64(i) * 60000, EndMS: int64(i+1) * 60000}
	}
	raw, _, files, err := prepareVariableAudioInputs(batches, paths, identities, maxDubbingOutputMS)
	if err != nil {
		t.Fatal(err)
	}
	var plan variableAudioManifest
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.OutputSamples != maxDubbingOutputSamples {
		t.Fatal(plan.OutputSamples)
	}
	if _, err := streamDubbingPartsTar(context.Background(), io.Discard, plan, files); err != nil {
		t.Fatal(err)
	}
	plan.OutputSamples++
	if _, err := streamDubbingPartsTar(context.Background(), io.Discard, plan, files); err == nil {
		t.Fatal("sample above four hours accepted")
	}
	if _, _, _, err := prepareVariableAudioInputs(batches, paths, identities, maxDubbingOutputMS+1); err == nil {
		t.Fatal("output above four hours accepted")
	}
}
