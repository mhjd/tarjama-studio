package studio

import (
	"errors"
	"strings"
	"unicode"
)

const respectSpeechPolicy = "respect-annotations-v1"

// This whitelist is deliberately narrow. Ordinary parentheses, explanations,
// references, full prayers and bare words like "Ra" are never removed.
func respectfulSpeechAnnotation(text string) bool {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '.' {
			return -1
		}
		return unicode.ToLower(r)
	}, text)
	return normalized == "sws" || normalized == "saws" || normalized == "ra" || normalized == "ﷺ"
}

func respectSpeechText(display string) string {
	var out strings.Builder
	removed := false
	for i := 0; i < len(display); {
		if display[i] == '(' {
			depth, end := 1, i+1
			nested := false
			for end < len(display) && depth > 0 {
				if display[end] == '(' {
					depth++
					nested = true
				}
				if display[end] == ')' {
					depth--
				}
				end++
			}
			if depth != 0 {
				out.WriteString(display[i:])
				break
			}
			if !nested && respectfulSpeechAnnotation(display[i+1:end-1]) {
				out.WriteByte(' ')
				removed = true
			} else {
				out.WriteString(display[i:end])
			}
			i = end
			continue
		}
		if strings.HasPrefix(display[i:], "ﷺ") {
			out.WriteByte(' ')
			removed = true
			i += len("ﷺ")
			continue
		}
		out.WriteByte(display[i])
		i++
	}
	text := strings.Join(strings.Fields(out.String()), " ")
	// Removing an incise must not create a space before its punctuation.
	if !removed {
		return text
	}
	for _, mark := range []string{",", ".", "…"} {
		text = strings.ReplaceAll(text, " "+mark, mark)
	}
	return text
}

func validateDubbingSpeechParagraph(p DubbingParagraph) error {
	if p.SpeechPolicy == "" && p.DisplayText == "" {
		return nil
	} // immutable legacy snapshot
	if p.SpeechPolicy != respectSpeechPolicy || p.DisplayText == "" || p.Text == "" ||
		p.Text == p.DisplayText || respectSpeechText(p.DisplayText) != p.Text {
		return errors.New("Texte parlé et texte affiché incohérents")
	}
	return nil
}
