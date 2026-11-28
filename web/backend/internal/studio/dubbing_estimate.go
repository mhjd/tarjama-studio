package studio

import (
	"context"
	"math"
	"slices"
	"sort"
	"unicode/utf8"
)

type dubbingObservation struct {
	Phase                        string
	ElapsedMS, AudioMS, SourceMS int64
	TextChars                    int
}

type dubbingRemaining struct {
	SynthesisChars, AlignmentChars               int
	AlignmentMS, ExtractMS, RenderMS, AssemblyMS int64
}

func median(values []float64) float64 {
	sort.Float64s(values)
	n := len(values)
	if n%2 == 0 {
		return (values[n/2-1] + values[n/2]) / 2
	}
	return values[n/2]
}

// The complete forecast needs a measured rate for each remaining phase. A
// measured synth rate alone can still give an explicitly synth-only estimate.
func estimateDubbingSeconds(work dubbingRemaining, history []dubbingObservation) (*int64, string) {
	if work.SynthesisChars < 0 || work.AlignmentChars < 0 || work.AlignmentMS < 0 ||
		work.ExtractMS < 0 || work.RenderMS < 0 || work.AssemblyMS < 0 {
		return nil, ""
	}
	rates := make(map[string][]float64)
	for _, h := range history {
		if h.ElapsedMS <= 0 || h.AudioMS < 0 || h.SourceMS < 0 || h.TextChars < 0 {
			continue
		}
		var units int64
		switch h.Phase {
		case "synthesize":
			if h.AudioMS > 0 && h.TextChars > 0 {
				units = int64(h.TextChars)
				rates["audio_per_char"] = append(rates["audio_per_char"], float64(h.AudioMS)/float64(units))
			}
		case "align":
			units = h.AudioMS
		case "extract", "render", "assemble":
			units = h.SourceMS
		}
		if units > 0 {
			rates[h.Phase] = append(rates[h.Phase], float64(h.ElapsedMS)/float64(units))
		}
	}
	cost := func(phase string, units float64) (float64, bool) {
		if units == 0 {
			return 0, true
		}
		samples := rates[phase]
		if len(samples) == 0 {
			return 0, false
		}
		return median(samples) * units, true
	}
	round := func(ms float64) *int64 {
		if math.IsInf(ms, 0) || math.IsNaN(ms) || ms <= 0 || ms > 365*24*3600*1000 {
			return nil
		}
		seconds := int64(math.Ceil(ms/60000)) * 60
		return &seconds
	}
	synthesisMS, synthKnown := cost("synthesize", float64(work.SynthesisChars))
	if !synthKnown {
		return nil, ""
	}
	futureVoiceMS, audioKnown := cost("audio_per_char", float64(work.AlignmentChars))
	alignMS, alignKnown := cost("align", float64(work.AlignmentMS)+futureVoiceMS)
	extractMS, extractKnown := cost("extract", float64(work.ExtractMS))
	renderMS, renderKnown := cost("render", float64(work.RenderMS))
	assemblyMS, assemblyKnown := cost("assemble", float64(work.AssemblyMS))
	if audioKnown && alignKnown && extractKnown && renderKnown && assemblyKnown {
		return round(synthesisMS + alignMS + extractMS + renderMS + assemblyMS), ""
	}
	if estimate := round(synthesisMS); estimate != nil {
		return estimate, "synthesis"
	}
	return nil, ""
}

func (s *Store) populateDubbingProgress(ctx context.Context, owner string, job *DubbingJob, recipe string, duration int64, paragraphs []DubbingParagraph) error {
	phases, err := dubbingPhases(recipe)
	if err != nil || len(paragraphs) == 0 {
		return nil
	}
	job.TotalPassages = len(paragraphs)
	// The current job supplies its real progress and recent measurements. Use
	// only that owner's recent completed jobs with the same recipe, voice and
	// quality. Legacy checkpoints with zero elapsed time still count as done.
	rows, err := s.DB.Query(ctx, `
WITH comparable AS (
	SELECT id FROM dubbing_jobs
	WHERE owner_id=$2 AND state='succeeded' AND recipe=$3 AND voice_id=$4 AND quality=$5
	ORDER BY updated_at DESC LIMIT 8
)
SELECT u.job_id=$1,u.ordinal,u.phase,u.elapsed_ms,u.audio_ms,u.source_ms,u.text_chars
FROM dubbing_units u
WHERE u.job_id=$1 OR (u.job_id IN (SELECT id FROM comparable) AND u.elapsed_ms>0)`,
		job.ID, owner, recipe, job.Voice, job.Quality)
	if err != nil {
		return err
	}
	defer rows.Close()
	completed := make(map[recoveryUnit]dubbingObservation)
	var history []dubbingObservation
	for rows.Next() {
		var current bool
		var ordinal int
		var unit dubbingObservation
		if err := rows.Scan(&current, &ordinal, &unit.Phase, &unit.ElapsedMS, &unit.AudioMS, &unit.SourceMS, &unit.TextChars); err != nil {
			return err
		}
		if current {
			completed[recoveryUnit{Ordinal: ordinal, Phase: unit.Phase}] = unit
		}
		if unit.ElapsedMS > 0 {
			history = append(history, unit)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var remaining dubbingRemaining
	for ordinal, p := range paragraphs {
		chars := utf8.RuneCountInString(p.Text)
		made, synthesized := completed[recoveryUnit{Ordinal: ordinal, Phase: "synthesize"}]
		if !synthesized {
			remaining.SynthesisChars += chars
		}
		if _, ok := completed[recoveryUnit{Ordinal: ordinal, Phase: "align"}]; ok {
			job.PreparedPassages++
		} else if made.AudioMS > 0 {
			remaining.AlignmentMS += made.AudioMS
		} else {
			remaining.AlignmentChars += chars
		}
		if _, ok := completed[recoveryUnit{Ordinal: ordinal, Phase: "extract"}]; !ok && slices.Contains(phases, "extract") {
			remaining.ExtractMS += p.End - p.Start
		}
		if _, ok := completed[recoveryUnit{Ordinal: ordinal, Phase: "render"}]; !ok && slices.Contains(phases, "render") {
			remaining.RenderMS += p.End - p.Start
		}
		duration = max(duration, p.End)
	}
	if _, ok := completed[recoveryUnit{Ordinal: len(paragraphs), Phase: "assemble"}]; !ok {
		remaining.AssemblyMS = duration
	}
	job.Estimate, job.EstimateScope = estimateDubbingSeconds(remaining, history)
	return nil
}
