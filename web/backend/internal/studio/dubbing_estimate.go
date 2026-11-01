package studio

import (
	"math"
	"sort"
)

// Same recipe/voice/quality observations only. TTS-only throughput is explicitly
// insufficient for an end-to-end estimate. No pseudo precision below one minute.
type dubbingObservation struct {
	Phase                        string
	ElapsedMS, AudioMS, SourceMS int64
	TextChars                    int
}

func median(values []float64) float64 {
	sort.Float64s(values)
	n := len(values)
	if n%2 == 0 {
		return (values[n/2-1] + values[n/2]) / 2
	}
	return values[n/2]
}
func estimateDubbingSeconds(chars int, sourceMS int64, history []dubbingObservation) *int64 {
	if chars < 0 || sourceMS < 0 {
		return nil
	}
	synth, align, render, assemble, audioPerChar := []float64{}, []float64{}, []float64{}, []float64{}, []float64{}
	for _, h := range history {
		if h.ElapsedMS <= 0 || h.AudioMS < 0 || h.SourceMS < 0 || h.TextChars < 0 {
			continue
		}
		switch h.Phase {
		case "synthesize":
			if h.TextChars > 0 && h.AudioMS > 0 {
				synth = append(synth, float64(h.ElapsedMS)/float64(h.TextChars))
				audioPerChar = append(audioPerChar, float64(h.AudioMS)/float64(h.TextChars))
			}
		case "align":
			if h.AudioMS > 0 {
				align = append(align, float64(h.ElapsedMS)/float64(h.AudioMS))
			}
		case "render":
			if h.SourceMS > 0 {
				render = append(render, float64(h.ElapsedMS)/float64(h.SourceMS))
			}
		case "assemble":
			if h.SourceMS > 0 {
				assemble = append(assemble, float64(h.ElapsedMS)/float64(h.SourceMS))
			}
		}
	}
	for _, v := range [][]float64{synth, align, render, assemble, audioPerChar} {
		if len(v) < 3 {
			return nil
		}
	}
	ms := median(synth)*float64(chars) + median(align)*median(audioPerChar)*float64(chars) + (median(render)+median(assemble))*float64(sourceMS)
	if math.IsInf(ms, 0) || math.IsNaN(ms) || ms < 0 || ms > 365*24*3600*1000 {
		return nil
	}
	seconds := int64(math.Ceil(ms/60000)) * 60
	return &seconds
}
