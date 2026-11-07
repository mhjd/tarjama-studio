package studio

import (
	"errors"
	"math"
)

// directTimeline preserves natural French speed and makes all picture pieces
// frame-aligned. The activity windows must come from verified VAD checkpoints;
// this pure function does not run a model, decoder, or access user media.
type directVoiceTake struct {
	DurationMS int64
	Regions    [][]int64
}
type directPlacement struct{ Start, End, VoiceStart int64 }

var errDubbingExcessiveSlowdown = errors.New("Le doublage nécessiterait de trop ralentir la vidéo. Réduisez le texte ou découpez la vidéo, puis réessayez.")

func directTimeline(groups []DubbingParagraph, takes []directVoiceTake, sourceMS int64, fpsText string, sourceRegions [][]int64) ([]directPiece, []directPlacement, [][]int64, int64, error) {
	bad := errors.New("Plan vocal invalide")
	fps, ok := parseDirectFPS(fpsText)
	if !ok || len(groups) == 0 || len(groups) != len(takes) || len(groups) > 1000 || sourceMS <= 0 || sourceMS > maxDubbingSourceMS {
		return nil, nil, nil, 0, bad
	}
	f, _ := fps.Float64()
	var pieces []directPiece
	var placements []directPlacement
	var windows [][]int64
	var sourceCursor, frames, previousSpeechEnd int64
	haveSpeech := false
	appendPiece := func(a, b, duration int64) (int64, int64, error) {
		if b <= a || duration <= 0 {
			return 0, 0, bad
		}
		n := int64(math.Ceil(float64(duration) * f / 1000))
		if n < 1 {
			n = 1
		}
		start := int64(math.RoundToEven(float64(frames) * 1000 / f))
		frames += n
		end := int64(math.RoundToEven(float64(frames) * 1000 / f))
		if (b-a)*2 < end-start {
			return 0, 0, errDubbingExcessiveSlowdown
		}
		if b-a > (end-start)*4 {
			return 0, 0, bad
		}
		pieces = append(pieces, directPiece{SourceStart: a, SourceEnd: b, OutputStart: start, OutputEnd: end})
		return start, end, nil
	}
	lastRegion := int64(0)
	for _, r := range sourceRegions {
		if len(r) != 2 || r[0] < lastRegion || r[1] <= r[0] || r[1] > sourceMS {
			return nil, nil, nil, 0, bad
		}
		lastRegion = r[1]
	}
	for i, g := range groups {
		if g.Start < sourceCursor || g.End <= g.Start || g.End > sourceMS || takes[i].DurationMS <= 0 {
			return nil, nil, nil, 0, bad
		}
		if g.Start > sourceCursor {
			if _, _, e := appendPiece(sourceCursor, g.Start, g.Start-sourceCursor); e != nil {
				return nil, nil, nil, 0, e
			}
		}
		var speech [][]int64
		for _, r := range sourceRegions {
			if r[0] < g.End && r[1] > g.Start {
				a, b := max(r[0], g.Start), min(r[1], g.End)
				speech = append(speech, []int64{a, b})
			}
		}
		if len(speech) == 0 {
			return nil, nil, nil, 0, bad
		}
		start := g.Start
		if !haveSpeech || speech[0][0]-previousSpeechEnd >= 3000 {
			var available int64
			for _, r := range speech {
				available += max(int64(0), min(r[1], g.End-300)-r[0])
			}
			budget := int64(1500)
			if available < budget {
				budget = available / 2
			}
			if budget < 240 {
				return nil, nil, nil, 0, bad
			}
			remaining := budget
			for _, r := range speech {
				end := min(r[1], g.End-300)
				if end <= r[0] {
					continue
				}
				if end-r[0] >= remaining {
					start = r[0] + remaining
					break
				}
				remaining -= end - r[0]
			}
			if _, _, e := appendPiece(g.Start, start, start-g.Start); e != nil {
				return nil, nil, nil, 0, e
			}
		}
		previousSpeechEnd = speech[len(speech)-1][1]
		haveSpeech = true
		a, b, e := appendPiece(start, g.End, takes[i].DurationMS+550)
		if e != nil {
			return nil, nil, nil, 0, e
		}
		lead := min(int64(350), (b-a)/10)
		origin := a + lead
		slotEnd := b - min(int64(200), (b-a)/10)
		if origin+takes[i].DurationMS > slotEnd {
			return nil, nil, nil, 0, bad
		}
		placements = append(placements, directPlacement{Start: a, End: b, VoiceStart: origin})
		if len(takes[i].Regions) == 0 {
			return nil, nil, nil, 0, bad
		}
		var last int64
		for _, r := range takes[i].Regions {
			if len(r) != 2 || r[0] < last || r[1] <= r[0] || r[1] > takes[i].DurationMS {
				return nil, nil, nil, 0, bad
			}
			last = r[1]
		}
		wa := origin + takes[i].Regions[0][0]
		wb := min(slotEnd, origin+last) + 300
		if len(windows) > 0 && wa-windows[len(windows)-1][1] <= 3000 {
			windows[len(windows)-1][1] = wb
		} else {
			windows = append(windows, []int64{wa, wb})
		}
		sourceCursor = g.End
	}
	if sourceCursor < sourceMS {
		if _, _, e := appendPiece(sourceCursor, sourceMS, sourceMS-sourceCursor); e != nil {
			return nil, nil, nil, 0, e
		}
	}
	output := int64(math.RoundToEven(float64(frames) * 1000 / f))
	if len(pieces) > 1000 || output > maxDubbingOutputMS {
		return nil, nil, nil, 0, bad
	}
	for _, r := range windows {
		r[1] = min(r[1], output)
		if r[1] <= r[0] {
			return nil, nil, nil, 0, bad
		}
	}
	return pieces, placements, windows, output, nil
}
