package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Explicit private qualification: never loads a live project or contacts a
// broker. It compares the two already generated takes with the actual worker
// grouping without printing the source text.
func TestRealConferenceTakeGrouping(t *testing.T) {
	root := os.Getenv("TARJAMA_REAL_CONFERENCE_DIR")
	if root == "" {
		t.Skip("private fixture not requested")
	}
	raw, err := os.ReadFile(filepath.Join(root, "segments.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Segments []Segment `json:"segments"`
	}
	if err = json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	groups, err := dubbingParagraphs(input.Segments)
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]bool{}
	for _, dir := range []string{"worker-take-01", "worker-take-02"} {
		var state struct {
			InputHashes struct {
				Text string `json:"text"`
			} `json:"input_hashes"`
		}
		data, e := os.ReadFile(filepath.Join(root, dir, "state.json"))
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(data, &state); e != nil || !validSHA(state.InputHashes.Text) {
			t.Fatal("invalid campaign")
		}
		wanted[state.InputHashes.Text] = true
	}
	matches := 0
	for _, group := range groups {
		sum := sha256.Sum256([]byte(group.Text + "\n"))
		if wanted[hex.EncodeToString(sum[:])] {
			matches++
		}
		t.Logf("paragraph: %d–%d ms, %d segments", group.Start, group.End, len(group.IDs))
	}
	t.Logf("worker paragraphs: %d; reusable generated takes: %d of 2", len(groups), matches)
	if len(groups) != 2 || matches != 2 {
		t.Fatal("generated takes do not match worker paragraphs")
	}
}

func TestRealConferencePreparedArtifacts(t *testing.T) {
	root := os.Getenv("TARJAMA_REAL_CONFERENCE_DIR")
	if root == "" {
		t.Skip("private fixture not requested")
	}
	raw, err := os.ReadFile(filepath.Join(root, "segments.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Segments []Segment `json:"segments"`
	}
	if json.Unmarshal(raw, &input) != nil {
		t.Fatal("invalid segments")
	}
	groups, err := dubbingParagraphs(input.Segments)
	if err != nil || len(groups) != 2 {
		t.Fatal("invalid paragraphs", err)
	}
	for i, g := range groups {
		dir := filepath.Join(root, "worker-take-0"+string(rune('1'+i)))
		var state struct {
			InputHashes struct {
				Text string `json:"text"`
			} `json:"input_hashes"`
			Tasks map[string]struct {
				Complete bool                        `json:"complete"`
				Outputs  map[string]inputFingerprint `json:"outputs"`
			} `json:"tasks"`
		}
		data, e := os.ReadFile(filepath.Join(dir, "state.json"))
		if e != nil || json.Unmarshal(data, &state) != nil {
			t.Fatal("invalid state")
		}
		textHash := sha256.Sum256([]byte(g.Text + "\n"))
		if hex.EncodeToString(textHash[:]) != state.InputHashes.Text {
			t.Fatal("text identity")
		}
		audio, e := fingerprint(filepath.Join(dir, "4482-qwen-audio.wav"), 16<<20)
		if e != nil || !state.Tasks["4482-qwen"].Complete || state.Tasks["4482-qwen"].Outputs["audio.wav"] != audio {
			t.Fatal("audio identity", e)
		}
		var meta struct {
			Voice     string  `json:"voice_id"`
			SHA       string  `json:"audio_sha256"`
			Reference string  `json:"voice_sha256"`
			Recipe    string  `json:"recipe"`
			Seconds   float64 `json:"audio_seconds"`
		}
		data, e = os.ReadFile(filepath.Join(dir, "4482-qwen-manifest.json"))
		if e != nil || json.Unmarshal(data, &meta) != nil || meta.Voice != "4482" || meta.SHA != audio.SHA256 || meta.Reference != "93fc6d6cfaf93382c9a841fd16f30130ac8051e1e273251aa3e89ec184494792" || meta.Recipe != "qwen-b11669-q4-v1" || meta.Seconds <= 0 || meta.Seconds >= 766.0/12.0 {
			t.Fatal("voice manifest")
		}
		alignment, e := os.ReadFile(filepath.Join(dir, "4482-whisper-alignment.json"))
		if e != nil {
			t.Fatal(e)
		}
		fp := dubbingInputFingerprints(map[string][]byte{"alignment.json": alignment})["alignment.json"]
		if !state.Tasks["4482-whisper"].Complete || state.Tasks["4482-whisper"].Outputs["alignment.json"] != fp || validateBrokerAlignment(alignment, g.Text, int64(math.Round(meta.Seconds*1000))) != nil {
			t.Fatal("alignment identity or coverage")
		}
	}
}
