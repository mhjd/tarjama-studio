package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const directManifestLimit = 2 << 20
const directVoiceLimit = maxHandoffFLAC
const directASSLimit = 4 << 20

var directFPSPattern = regexp.MustCompile(`^[0-9]{1,10}(/[0-9]{1,10})?$`)

// FFprobe can return a fraction with more than six digits. Preserve it exactly
// while bounding each component to the positive signed 32-bit FFmpeg range.
func parseDirectFPS(text string) (*big.Rat, bool) {
	if !directFPSPattern.MatchString(text) {
		return nil, false
	}
	for _, part := range strings.Split(text, "/") {
		value, err := strconv.ParseUint(part, 10, 31)
		if err != nil || value == 0 {
			return nil, false
		}
	}
	fps, ok := new(big.Rat).SetString(text)
	if !ok || fps.Cmp(big.NewRat(1, 1)) < 0 || fps.Cmp(big.NewRat(60, 1)) > 0 {
		return nil, false
	}
	return fps, true
}

type directPiece struct {
	SourceStart int64 `json:"source_start_ms"`
	SourceEnd   int64 `json:"source_end_ms"`
	OutputStart int64 `json:"output_start_ms"`
	OutputEnd   int64 `json:"output_end_ms"`
}
type directManifest struct {
	Version   int              `json:"version"`
	Source    inputFingerprint `json:"source"`
	Voice     inputFingerprint `json:"voice"`
	Subtitles inputFingerprint `json:"subtitles"`
	SourceMS  int64            `json:"source_ms"`
	OutputMS  int64            `json:"output_ms"`
	FPS       string           `json:"fps"`
	Width     int              `json:"width"`
	Height    int              `json:"height"`
	Pieces    []directPiece    `json:"pieces"`
	Windows   [][]int64        `json:"windows"`
}

// validateDirectManifest binds broker inputs to a current project snapshot.
// It is not a substitute for validating each source checkpoint or generating
// the ASS from the project's own S1-aligned segments in the future loader.
func validateDirectManifest(raw []byte, p Project, voice, ass inputFingerprint) (directManifest, error) {
	var m directManifest
	bad := errors.New("Manifeste de rendu direct invalide")
	if len(raw) == 0 || len(raw) > directManifestLimit || !currentMediaIdentity(p) {
		return m, bad
	}
	// Reject duplicate keys to avoid Go/Python parser disagreement.
	tokens := json.NewDecoder(bytes.NewReader(raw))
	tokens.UseNumber()
	if err := uniqueJSON(tokens, 0); err != nil {
		return m, bad
	}
	if _, err := tokens.Token(); err != io.EOF {
		return m, bad
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, bad
	}
	if m.Version != 1 || m.Source.SHA256 != p.MediaIdentity.SHA256 || m.Source.Size != p.MediaIdentity.Size || m.Voice != voice || m.Subtitles != ass || !validSHA(voice.SHA256) || !validSHA(ass.SHA256) || voice.Size <= 0 || voice.Size > directVoiceLimit || ass.Size <= 0 || ass.Size > directASSLimit {
		return m, bad
	}
	if m.SourceMS != p.Duration || m.SourceMS <= 0 || m.SourceMS > maxDubbingSourceMS || m.OutputMS <= 0 || m.OutputMS > maxDubbingOutputMS || m.Width != p.Width || m.Height != p.Height || m.Width < 2 || m.Width > 1920 || m.Height < 2 || m.Height > 1080 {
		return m, bad
	}
	if _, ok := parseDirectFPS(m.FPS); !ok {
		return m, bad
	}
	if len(m.Pieces) == 0 || len(m.Pieces) > 1000 || m.Windows == nil || len(m.Windows) > 1000 {
		return m, bad
	}
	var source, output int64
	for _, piece := range m.Pieces {
		if piece.SourceStart != source || piece.OutputStart != output || piece.SourceEnd <= source || piece.OutputEnd <= output || piece.SourceEnd > m.SourceMS || piece.OutputEnd > m.OutputMS {
			return m, bad
		}
		a, b := piece.SourceEnd-source, piece.OutputEnd-output
		if a*2 < b || a > b*4 {
			return m, bad
		}
		source, output = piece.SourceEnd, piece.OutputEnd
	}
	if source != m.SourceMS || output != m.OutputMS {
		return m, bad
	}
	for _, window := range m.Windows {
		if len(window) != 2 || window[0] < 0 || window[1] <= window[0] || window[1] > output {
			return m, bad
		}
	}
	return m, nil
}

func uniqueJSON(d *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("depth")
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return e
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return errors.New("duplicate")
			}
			seen[name] = true
			if e = uniqueJSON(d, depth+1); e != nil {
				return e
			}
		}
		end, e := d.Token()
		if e != nil || end != json.Delim('}') {
			return errors.New("object")
		}
	case '[':
		for d.More() {
			if e := uniqueJSON(d, depth+1); e != nil {
				return e
			}
		}
		end, e := d.Token()
		if e != nil || end != json.Delim(']') {
			return errors.New("array")
		}
	default:
		return errors.New("token")
	}
	return nil
}
