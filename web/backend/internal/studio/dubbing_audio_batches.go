package studio

import "errors"

// audioBatch is a half-open output interval. Take indices refer to the
// original checkpoint list; an empty list represents pure silence and needs
// a separately qualified producer. No take is split or time-stretched.
type audioBatch struct {
	StartMS, EndMS int64
	TakeIndices    []int
}

func planAudioBatches(takes []directTakeCheckpoint, placements []directPlacement, outputMS int64) ([]audioBatch, error) {
	bad := errors.New("Plan de lots audio invalide")
	if len(takes) == 0 || len(takes) != len(placements) || len(takes) > 1000 || outputMS <= 0 || outputMS > maxDubbingOutputMS {
		return nil, bad
	}
	var previous int64
	for i, t := range takes {
		a := placements[i].VoiceStart
		d := t.Audio.AudioMS
		if d <= 0 || d > 60000 || a < previous || a < 0 || a+d > outputMS || a+d > placements[i].End {
			return nil, bad
		}
		previous = a + d
	}
	var out []audioBatch
	cursor := int64(0)
	index := 0
	for cursor < outputMS {
		end := min(cursor+60000, outputMS)
		count := 0
		for j := index; j < len(takes); j++ {
			start := placements[j].VoiceStart
			finish := start + takes[j].Audio.AudioMS
			if start >= end {
				break
			}
			if count == 3 || finish > end {
				end = start
				break
			}
			count++
		}
		if end <= cursor {
			return nil, bad
		}
		batch := audioBatch{StartMS: cursor, EndMS: end, TakeIndices: []int{}}
		for index < len(takes) && placements[index].VoiceStart < end {
			batch.TakeIndices = append(batch.TakeIndices, index)
			index++
		}
		out = append(out, batch)
		if len(out) > 1000 {
			return nil, bad
		}
		cursor = end
	}
	if index != len(takes) {
		return nil, bad
	}
	return out, nil
}

func batchComposeManifest(batch audioBatch, takes []directTakeCheckpoint, placements []directPlacement) (audioComposeManifest, error) {
	if batch.StartMS < 0 || batch.EndMS <= batch.StartMS || len(batch.TakeIndices) == 0 || len(batch.TakeIndices) > 3 {
		return audioComposeManifest{}, ErrConflict
	}
	selected := make([]directTakeCheckpoint, 0, len(batch.TakeIndices))
	relative := make([]directPlacement, 0, len(batch.TakeIndices))
	last := -1
	for _, i := range batch.TakeIndices {
		if i < 0 || i >= len(takes) || i >= len(placements) || i <= last {
			return audioComposeManifest{}, ErrConflict
		}
		last = i
		p := placements[i]
		p.VoiceStart -= batch.StartMS
		p.Start -= batch.StartMS
		p.End = min(p.End, batch.EndMS) - batch.StartMS
		selected = append(selected, takes[i])
		relative = append(relative, p)
	}
	return buildAudioComposeManifest(selected, relative, batch.EndMS-batch.StartMS)
}
