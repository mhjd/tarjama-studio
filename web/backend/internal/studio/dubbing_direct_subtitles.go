package studio

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
)

// directAlignedASS preserves the user's original segment text and identity.
// Only timestamps are derived from verified word-alignment checkpoints; S1
// then performs the same visual grouping as the normal web export.
func directAlignedASS(ctx context.Context, project Project, groups []DubbingParagraph, takes []directVoiceTake, placements []directPlacement, alignment [][]byte) (string, error) {
	bad := errors.New("Alignement de sous-titres invalide")
	if len(groups) == 0 || len(groups) != len(takes) || len(groups) != len(placements) || len(groups) != len(alignment) {
		return "", bad
	}
	rows := append([]Segment(nil), project.Segments...)
	cursor := 0
	var rendered []Segment
	for i, g := range groups {
		if validateDubbingSpeechParagraph(g) != nil || validateBrokerAlignment(alignment[i], g.Text, takes[i].DurationMS) != nil {
			return "", bad
		}
		var decoded struct {
			Words []struct {
				Word       string `json:"word"`
				Start, End float64
			} `json:"words"`
		}
		if json.Unmarshal(alignment[i], &decoded) != nil {
			return "", bad
		}
		type bounds struct{ a, b int64 }
		var ts []string
		var times []bounds
		for _, w := range decoded.Words {
			parts := dubbingTokens(w.Word)
			for range parts {
				times = append(times, bounds{int64(math.RoundToEven(w.Start * 1000)), int64(math.RoundToEven(w.End * 1000))})
			}
			ts = append(ts, parts...)
		}
		var expected []string
		var displayed []string
		groupStart := cursor
		for _, id := range g.IDs {
			if cursor >= len(rows) || rows[cursor].ID != id {
				return "", bad
			}
			displayed = append(displayed, strings.Join(strings.Fields(rows[cursor].French), " "))
			spoken := rows[cursor].French
			if g.SpeechPolicy != "" {
				spoken = respectSpeechText(spoken)
			}
			expected = append(expected, dubbingTokens(spoken)...)
			cursor++
		}
		if g.SpeechPolicy != "" && strings.Join(displayed, " ") != g.DisplayText {
			return "", bad
		}
		if !reflect.DeepEqual(ts, expected) {
			return "", bad
		}
		word := 0
		renderStart := len(rendered)
		var leading []string
		for row := groupStart; row < cursor; row++ {
			spoken := rows[row].French
			if g.SpeechPolicy != "" {
				spoken = respectSpeechText(spoken)
			}
			n := len(dubbingTokens(spoken))
			if n == 0 && g.SpeechPolicy != "" {
				// Non-spoken, visible incise follows its neighbour's timing. Fold
				// only this render copy; all source IDs were validated above.
				if len(rendered) > renderStart {
					rendered[len(rendered)-1].French += " " + rows[row].French
				} else {
					leading = append(leading, rows[row].French)
				}
				continue
			}
			if n == 0 || word+n > len(times) {
				return "", bad
			}
			rows[row].Start = placements[i].VoiceStart + times[word].a
			rows[row].End = placements[i].VoiceStart + times[word+n-1].b
			if rows[row].End <= rows[row].Start || rows[row].End > placements[i].End {
				return "", bad
			}
			if len(leading) > 0 {
				rows[row].French = strings.Join(leading, " ") + " " + rows[row].French
				leading = nil
			}
			rendered = append(rendered, rows[row])
			word += n
		}
		if len(leading) > 0 {
			return "", bad
		}
	}
	if cursor != len(rows) {
		return "", bad
	}
	return DubbingASS(ctx, rendered, project.Width, project.Height)
}
