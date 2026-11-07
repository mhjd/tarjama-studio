package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDirectManifestBindsSourceAndRejectsAmbiguity(t *testing.T) {
	source := inputFingerprint{Size: 100, SHA256: strings.Repeat("a", 64)}
	voice := inputFingerprint{Size: 200, SHA256: strings.Repeat("b", 64)}
	ass := inputFingerprint{Size: 300, SHA256: strings.Repeat("c", 64)}
	p := Project{Media: "source.mp4", Generation: 3, Duration: 4000, Width: 1920, Height: 1080, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 3, Size: source.Size, SHA256: source.SHA256}}
	m := directManifest{Version: 1, Source: source, Voice: voice, Subtitles: ass, SourceMS: 4000, OutputMS: 5000, FPS: "24000/1001", Width: 1920, Height: 1080,
		Pieces: []directPiece{{SourceStart: 0, SourceEnd: 2000, OutputStart: 0, OutputEnd: 2000}, {SourceStart: 2000, SourceEnd: 4000, OutputStart: 2000, OutputEnd: 5000}}, Windows: [][]int64{{2200, 4200}}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = validateDirectManifest(raw, p, voice, ass); err != nil {
		t.Fatal("valid manifest rejected", err)
	}
	boundary := m
	boundary.OutputMS = 8000
	boundary.Pieces = []directPiece{{SourceStart: 0, SourceEnd: 4000, OutputStart: 0, OutputEnd: 8000}}
	boundary.Windows = [][]int64{}
	boundaryRaw, _ := json.Marshal(boundary)
	if _, err = validateDirectManifest(boundaryRaw, p, voice, ass); err != nil {
		t.Fatal("half-speed manifest rejected", err)
	}
	boundary.OutputMS++
	boundary.Pieces[0].OutputEnd++
	boundaryRaw, _ = json.Marshal(boundary)
	if _, err = validateDirectManifest(boundaryRaw, p, voice, ass); err == nil {
		t.Fatal("manifest slower than half speed accepted")
	}
	m.FPS = "24168000/1008263"
	rationalRaw, _ := json.Marshal(m)
	parsed, err := validateDirectManifest(rationalRaw, p, voice, ass)
	if err != nil || parsed.FPS != m.FPS {
		t.Fatal("fractional cadence changed or rejected", err)
	}
	bads := []string{
		strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(string(raw), `"source_ms":4000`, `"source_ms":4001`, 1),
		strings.Replace(string(raw), `"source_start_ms":2000`, `"source_start_ms":2001`, 1),
		strings.Replace(string(raw), `"fps":"24000/1001"`, `"fps":"1/0"`, 1),
		strings.Replace(string(raw), `"windows":[[2200,4200]]`, `"windows":null`, 1),
		strings.Replace(string(raw), `"width":1920`, `"width":1920,"path":"/etc/passwd"`, 1),
		string(raw) + ` {}`,
	}
	for _, bad := range bads {
		if _, err = validateDirectManifest([]byte(bad), p, voice, ass); err == nil {
			t.Fatal("bad manifest accepted", bad)
		}
	}
	changed := p
	changed.Generation++
	if _, err = validateDirectManifest(raw, changed, voice, ass); err == nil {
		t.Fatal("old media generation accepted")
	}
	voice.SHA256 = strings.Repeat("d", 64)
	if _, err = validateDirectManifest(raw, p, voice, ass); err == nil {
		t.Fatal("different voice accepted")
	}
}
