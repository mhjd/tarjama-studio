package studio

// This is an offline planning primitive. It is deliberately not connected to
// the worker until the deployed runner exposes its exact tokenizer and a
// bounded, authenticated context-exhaustion signal.
import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type dubbingContextUsage struct {
	PromptTokens, TextTokens, AudioTokens, SafetyTokens int
}

type dubbingContextPart struct {
	StartByte, EndByte int
	// Source timestamps belong to the whole paragraph. We do not invent word
	// timecodes for fragments; alignment happens after the audio is assembled.
	SourceStartMS, SourceEndMS int64
	Usage                      dubbingContextUsage
}

type dubbingContextOracle func(string) (dubbingContextUsage, error)

func contextFits(u dubbingContextUsage, limit int) bool {
	if limit <= 0 {
		return false
	}
	remaining := limit
	for _, value := range []int{u.PromptTokens, u.TextTokens, u.AudioTokens, u.SafetyTokens} {
		if value < 0 || value > remaining {
			return false
		}
		remaining -= value
	}
	return u.TextTokens > 0 && u.AudioTokens > 0
}

// splitDubbingContext preserves all bytes and never splits a whitespace-
// separated word. The oracle must count with the actual model tokenizer and
// provide a hard audio generation reservation, not a predicted average. It
// returns an error, never a truncated or partially acceptable plan.
func splitDubbingContext(text string, startMS, endMS int64, limit, maxParts int, oracle dubbingContextOracle) ([]dubbingContextPart, error) {
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || startMS < 0 || endMS <= startMS || len(text) > 16000 || limit <= 0 || maxParts < 1 || maxParts > 128 || oracle == nil {
		return nil, errors.New("invalid context plan input")
	}
	ends := make([]int, 0, 128)
	lastSpace := false
	for i, r := range text {
		if unicode.IsSpace(r) {
			lastSpace = true
			continue
		}
		if lastSpace && i > 0 {
			ends = append(ends, i)
		}
		lastSpace = false
	}
	ends = append(ends, len(text))
	// Bounded even if text consists of thousands of one-character words.
	if len(ends) > 4096 {
		return nil, errors.New("too many word boundaries")
	}
	var result []dubbingContextPart
	start, first, calls := 0, 0, 0
	for start < len(text) {
		if len(result) >= maxParts {
			return nil, errors.New("context subdivision limit exceeded")
		}
		chosen := -1
		var usage dubbingContextUsage
		// Search from longest to shortest; token counts need not be monotonic.
		for j := len(ends) - 1; j >= first; j-- {
			calls++
			if calls > 4096 {
				return nil, errors.New("context evaluation limit exceeded")
			}
			u, err := oracle(text[start:ends[j]])
			if err != nil {
				return nil, err
			}
			if contextFits(u, limit) {
				chosen = j
				usage = u
				break
			}
		}
		if chosen < 0 {
			return nil, errors.New("single word exceeds context budget")
		}
		// Prefer a sentence or clause boundary when it retains at least half of the
		// maximal fitting word span; avoid fragmenting into one-word takes.
		floor := first + (chosen-first)/2
		for j := chosen - 1; chosen < len(ends)-1 && j >= floor; j-- {
			prefix := strings.TrimSpace(text[start:ends[j]])
			if !strings.HasSuffix(prefix, ".") && !strings.HasSuffix(prefix, "!") && !strings.HasSuffix(prefix, "?") && !strings.HasSuffix(prefix, ",") && !strings.HasSuffix(prefix, ";") && !strings.HasSuffix(prefix, ":") {
				continue
			}
			calls++
			if calls > 4096 {
				return nil, errors.New("context evaluation limit exceeded")
			}
			u, err := oracle(text[start:ends[j]])
			if err != nil {
				return nil, err
			}
			if contextFits(u, limit) {
				chosen = j
				usage = u
				break
			}
		}
		end := ends[chosen]
		if end <= start || strings.TrimSpace(text[start:end]) == "" {
			return nil, errors.New("invalid context boundary")
		}
		result = append(result, dubbingContextPart{StartByte: start, EndByte: end, SourceStartMS: startMS, SourceEndMS: endMS, Usage: usage})
		start = end
		first = chosen + 1
	}
	return result, nil
}

// bisectDubbingContext is a deterministic fallback after an authenticated
// context-exhaustion signal. It preserves bytes exactly, never invents source
// word timecodes and refuses an unsplittable word. The caller must persist the
// parent identity and child checkpoints before any broker retry.
func bisectDubbingContext(text string, startMS, endMS int64, depth int) ([]dubbingContextPart, error) {
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || len(text) > 16000 || startMS < 0 || endMS <= startMS || depth < 0 || depth >= 6 {
		return nil, errors.New("invalid context subdivision input")
	}
	var boundaries []int
	space := false
	for i, r := range text {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && i > 0 && strings.TrimSpace(text[:i]) != "" {
			boundaries = append(boundaries, i)
		}
		space = false
	}
	if len(boundaries) == 0 {
		return nil, errors.New("single word cannot be subdivided")
	}
	chosen := len(boundaries) / 2
	// Prefer nearby clause boundaries, but never choose an empty fragment.
	bestDistance := len(boundaries) + 1
	for i, offset := range boundaries {
		left := strings.TrimSpace(text[:offset])
		if !strings.HasSuffix(left, ".") && !strings.HasSuffix(left, "!") && !strings.HasSuffix(left, "?") && !strings.HasSuffix(left, ",") && !strings.HasSuffix(left, ";") && !strings.HasSuffix(left, ":") {
			continue
		}
		d := i - len(boundaries)/2
		if d < 0 {
			d = -d
		}
		if d < bestDistance && d <= len(boundaries)/4 {
			bestDistance = d
			chosen = i
		}
	}
	offset := boundaries[chosen]
	if strings.TrimSpace(text[:offset]) == "" || strings.TrimSpace(text[offset:]) == "" {
		return nil, errors.New("invalid context subdivision")
	}
	return []dubbingContextPart{{StartByte: 0, EndByte: offset, SourceStartMS: startMS, SourceEndMS: endMS}, {StartByte: offset, EndByte: len(text), SourceStartMS: startMS, SourceEndMS: endMS}}, nil
}

// contextRunnerPayload preserves the fragment byte-for-byte. The candidate
// runner's -f processing removes exactly the single LF appended here; it must
// be paired with the same qualified --no-escape tokenizer and runner version.
// It is not used by the existing synthesis path.
func contextRunnerPayload(text string) ([]byte, error) {
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || len(text) > 15999 || strings.ContainsRune(text, '\x00') {
		return nil, errors.New("invalid context runner text")
	}
	return append([]byte(text), '\n'), nil
}

// contextUsageFromCount consumes a future authenticated count from the exact
// runner/tokenizer pair. Prompt positions already include wrapped text tokens;
// separate the terms so that text is not counted twice. Audio reservation and
// EOS safety are supplied by the caller and are not inferred from text length.
func contextUsageFromCount(wrappedTokens, promptPositions, reservedFrames, safetyPositions int) (dubbingContextUsage, error) {
	if wrappedTokens <= 0 || promptPositions < wrappedTokens || reservedFrames <= 0 || reservedFrames >= 768 || safetyPositions <= 0 {
		return dubbingContextUsage{}, errors.New("invalid counted context budget")
	}
	return dubbingContextUsage{PromptTokens: promptPositions - wrappedTokens, TextTokens: wrappedTokens, AudioTokens: reservedFrames, SafetyTokens: safetyPositions}, nil
}
