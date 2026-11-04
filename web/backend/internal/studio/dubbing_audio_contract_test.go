package studio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAudioComposeManifestThreeTakesAndBounds(t *testing.T) {
	root := t.TempDir()
	takes := make([]directTakeCheckpoint, 3)
	for i := range takes {
		path := filepath.Join(root, string(rune('a'+i)))
		if err := os.WriteFile(path, []byte{byte(i + 1)}, 0600); err != nil {
			t.Fatal(err)
		}
		fp, err := fingerprint(path, 16<<20)
		if err != nil {
			t.Fatal(err)
		}
		takes[i] = directTakeCheckpoint{AudioPath: path, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: fp.SHA256}}
	}
	positions := []directPlacement{{VoiceStart: 500, End: 1800}, {VoiceStart: 2500, End: 3800}, {VoiceStart: 4500, End: 5800}}
	m, err := buildAudioComposeManifest(takes, positions, 6000)
	if err != nil || len(m.Takes) != 3 || m.OutputSamples != 288000 || m.Takes[1].StartSample != 120000 || m.Takes[2].Name != "take-0002.wav" {
		t.Fatal(m, err)
	}
	positions[1].VoiceStart = 1000
	if _, err = buildAudioComposeManifest(takes, positions, 6000); err == nil {
		t.Fatal("overlap accepted")
	}
	positions[1].VoiceStart = 2500
	if err = os.WriteFile(takes[1].AudioPath, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = buildAudioComposeManifest(takes, positions, 6000); err == nil {
		t.Fatal("modified take accepted")
	}
}
