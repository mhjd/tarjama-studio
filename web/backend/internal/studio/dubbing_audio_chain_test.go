package studio

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pure/synthetic candidate chain: the VAD and future profile outputs are
// fixtures. It exercises plan, checkpoint identities, S1 and render manifest,
// but does not claim an actual broker render or audiovisual qualification.
func TestDirectAudioSyntheticChainThreeTakes(t *testing.T) {
	sha := strings.Repeat("a", 64)
	p := Project{Media: "source.mp4", Generation: 1, Duration: 12000, Width: 640, Height: 360, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 100, SHA256: sha}, Segments: []Segment{{ID: "a", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour."}, {ID: "b", Start: 4000, End: 8000, Arabic: "نص", French: "Bienvenue."}, {ID: "c", Start: 8000, End: 12000, Arabic: "نص", French: "Merci."}}}
	groups := []DubbingParagraph{{IDs: []string{"a"}, Start: 0, End: 4000, Text: "Bonjour."}, {IDs: []string{"b"}, Start: 4000, End: 8000, Text: "Bienvenue."}, {IDs: []string{"c"}, Start: 8000, End: 12000, Text: "Merci."}}
	takes := []directVoiceTake{{DurationMS: 1000, Regions: [][]int64{{100, 900}}}, {DurationMS: 1000, Regions: [][]int64{{100, 900}}}, {DurationMS: 1000, Regions: [][]int64{{100, 900}}}}
	pieces, positions, windows, duration, err := directTimeline(groups, takes, p.Duration, "24", [][]int64{{0, 11900}})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cps := make([]directTakeCheckpoint, 3)
	aligns := make([][]byte, 3)
	for i, g := range groups {
		path := filepath.Join(root, string(rune('a'+i)))
		if err = os.WriteFile(path, []byte(g.Text), 0600); err != nil {
			t.Fatal(err)
		}
		fp, e := fingerprint(path, 16<<20)
		if e != nil {
			t.Fatal(e)
		}
		cps[i] = directTakeCheckpoint{AudioPath: path, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: fp.SHA256}}
		words, _ := json.Marshal(g.Text)
		aligns[i] = []byte(`{"words":[{"word":` + string(words) + `,"start":0.1,"end":0.9}]}`)
	}
	if _, err = buildAudioComposeManifest(cps, positions, duration); err != nil {
		t.Fatal(err)
	}
	ass, err := directAlignedASS(context.Background(), p, groups, takes, positions, aligns)
	if err != nil || !strings.Contains(ass, "Bonjour") {
		t.Fatal("S1", err)
	}
	voice := inputFingerprint{Size: 100, SHA256: strings.Repeat("b", 64)}
	sub := inputFingerprint{Size: int64(len(ass)), SHA256: strings.Repeat("c", 64)}
	manifest := directManifest{Version: 1, Source: inputFingerprint{Size: 100, SHA256: sha}, Voice: voice, Subtitles: sub, SourceMS: p.Duration, OutputMS: duration, FPS: "24", Width: p.Width, Height: p.Height, Pieces: pieces, Windows: windows}
	raw, _ := json.Marshal(manifest)
	if _, err = validateDirectManifest(raw, p, voice, sub); err != nil {
		t.Fatal("render manifest", err)
	}
}
