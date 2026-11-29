package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReviewTimingPlan(t *testing.T) {
	groups := []reviewGroup{{Start: 0, End: 1000}, {Start: 1000, End: 2500}, {Start: 2700, End: 4200}}
	for _, c := range []struct {
		name              string
		index             int
		start, end, limit int64
		previous, next    bool
		errorContains     string
	}{
		{"push next", 1, 1000, 2800, 4200, false, true, ""},
		{"pull previous", 1, 500, 2500, 4200, true, false, ""},
		{"both edges", 1, 499, 2801, 4200, true, true, ""},
		{"new blank before and after", 1, 1500, 2000, 4200, false, false, ""},
		{"consume existing gap", 1, 1000, 2670, 4200, false, false, ""},
		{"edges touch", 1, 1000, 2700, 4200, false, false, ""},
		{"first", 0, 0, 500, 4200, false, false, ""},
		{"last", 2, 2400, 4200, 4200, true, false, ""},
		{"unknown duration", 2, 2700, 4201, 0, false, false, ""},
		{"one millisecond", 2, 4199, 4200, 4200, false, false, ""},
		{"negative", 0, -1, 500, 4200, false, false, "00:00:00,000"},
		{"zero or crossed", 0, 999, 999, 4200, false, false, "1 ms"},
		{"after source", 2, 3000, 4201, 4200, false, false, "00:00:04,200"},
		{"remove previous", 1, 0, 2500, 4200, false, false, "00:00:00,001"},
		{"remove next", 1, 1000, 4200, 4200, false, false, "00:00:04,199"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := planReviewTiming(groups, c.index, c.start, c.end, c.limit)
			if c.errorContains != "" {
				if err == nil || !strings.Contains(err.Error(), c.errorContains) {
					t.Fatalf("expected %q, got %v", c.errorContains, err)
				}
			} else if err != nil || got.start != c.start || got.end != c.end || got.movePrevious != c.previous || got.moveNext != c.next {
				t.Fatalf("unexpected plan %+v, %v", got, err)
			}
		})
	}
}

func powerReviewProject(t *testing.T, s *Store) (string, Project) {
	t.Helper()
	owner, p := fixture(t, s)
	p, err := s.Mutate(context.Background(), owner, p.ID, func(p *Project, _ pgx.Tx) error {
		p.Stage, p.TranslationSource, p.ConfirmedReview = "ready", 1, p.Version
		p.Width, p.Height, p.Duration = 1080, 1920, 12000
		p.Segments = []Segment{
			{ID: "short", Start: 0, End: 750, Arabic: "نعم", French: "Oui.", Version: 1, ReviewBoundary: true},
			{ID: "a", Start: 750, End: 2800, Arabic: "اقتربوا", French: "Approchez", Version: 1},
			{ID: "aa", Start: 2800, End: 5250, Arabic: "من فضلكم", French: "un peu.", Version: 1},
			{ID: "b", Start: 5250, End: 7300, Arabic: "استمعوا", French: "Écoutez", Version: 1},
			{ID: "bb", Start: 7300, End: 9750, Arabic: "جيدا", French: "bien le passage.", Version: 1},
			{ID: "last", Start: 9750, End: 12000, Arabic: "شكرا", French: "Merci.", Version: 1, ReviewBoundary: true},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return owner, p
}

func TestReviewStructureAPITimingAndUndo(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, before := powerReviewProject(t, s)
	other, _ := fixture(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	otherToken, otherCSRF := sessionFor(t, s, other)
	path := "/api/projects/" + before.ID
	read := func() Project {
		p, err := s.Get(ctx, owner, before.ID)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	start, end := int64(501), int64(5751)
	body := reviewChange{Version: before.Version, Generation: before.Generation, Width: before.Width,
		Height: before.Height, FirstID: "a", Action: "timing", Start: &start, End: &end}
	if code, _ := call(t, server, otherToken, otherCSRF, "POST", path+"/review-structure", body); code != 404 {
		t.Fatal("cross-owner edit", code)
	}
	if code, _ := call(t, server, token, "invalid", "POST", path+"/review-structure", body); code != 403 {
		t.Fatal("missing CSRF check", code)
	}
	if code, _ := call(t, server, token, csrf, "POST", path+"/review-structure", reviewChange{Version: before.Version, Generation: before.Generation, FirstID: "a", Width: 1920, Height: 1080, Action: "merge"}); code != 409 {
		t.Fatal("different layout geometry accepted", code)
	}
	bad := int64(9750)
	invalid := body
	invalid.End = &bad
	if code, raw := call(t, server, token, csrf, "POST", path+"/review-structure", invalid); code != 400 || !strings.Contains(string(raw), "00:00:09,749") {
		t.Fatal(code, string(raw))
	}
	if actual := read(); !reflect.DeepEqual(before, actual) {
		t.Fatal("invalid change partly persisted")
	}
	status, raw := call(t, server, token, csrf, "POST", path+"/review-structure", body)
	var result struct {
		Project Project
		Undo    string
	}
	if status != 200 || json.Unmarshal(raw, &result) != nil || result.Undo == "" {
		t.Fatal(status, string(raw))
	}
	p := read()
	if len(p.Segments) != 4 || p.Version != before.Version+1 || p.Generation != before.Generation ||
		p.Stage != "review" || p.ConfirmedReview != 0 || p.ArabicVersion != before.ArabicVersion ||
		p.Segments[0].End != start || p.Segments[1].Start != start || p.Segments[1].End != end ||
		p.Segments[2].Start != end || p.Segments[2].End != 9750 || p.Segments[3] != before.Segments[5] {
		t.Fatalf("wrong persisted splice: %+v", p)
	}
	if p.Segments[1].French != "Approchez un peu." || p.Segments[2].Arabic != "استمعوا جيدا" {
		t.Fatal("bilingual group content changed", p.Segments)
	}
	if code, _ := call(t, server, token, csrf, "POST", path+"/review-structure", body); code != 409 {
		t.Fatal("stale structure accepted", code)
	}
	// A stale text request can no longer edit a materialised neighbour.
	if code, _ := call(t, server, token, csrf, "PATCH", path+"/segments/b", map[string]any{"version": 1, "field": "french", "text": "Stale"}); code != 409 {
		t.Fatal("stale text overwrote a moved neighbour", code)
	}
	undo := reviewChange{Version: p.Version, Generation: p.Generation, Action: "undo", Undo: result.Undo}
	// A new handler simulates returning after a reload or web replica restart.
	_, again := testAPI(t, s)
	if code, body := call(t, again, token, csrf, "POST", path+"/review-structure", undo); code != 200 {
		t.Fatal(code, string(body))
	}
	restored := read()
	if len(restored.Segments) != len(before.Segments) || restored.Version != p.Version+1 ||
		restored.Generation != before.Generation || restored.ArabicVersion != before.ArabicVersion {
		t.Fatal(restored)
	}
	for i, row := range restored.Segments {
		want := before.Segments[i]
		if (i < 5 && row.Version <= want.Version) || (i == 5 && row.Version != want.Version) {
			t.Fatal("stale row token reused or unrelated row modified", row)
		}
		row.Version = want.Version
		if row != want {
			t.Fatal("undo altered original", row, want)
		}
	}
	undo.Version++
	if code, _ := call(t, again, token, csrf, "POST", path+"/review-structure", undo); code != 409 {
		t.Fatal("undo replay accepted", code)
	}
	// Make a blank, use part of it, then return to exact contiguity. These
	// edits must leave all stored segments of the following S1 block intact.
	following := slices.Clone(restored.Segments[3:])
	start = 750
	for _, boundary := range []int64{4750, 4901, 5250} {
		body.Version, body.End = restored.Version, &boundary
		if code, raw := call(t, server, token, csrf, "POST", path+"/review-structure", body); code != 200 {
			t.Fatal(code, string(raw))
		}
		saved := read()
		if saved.Segments[1].End != boundary || !slices.Equal(saved.Segments[2:], following) {
			t.Fatal("a blank or contiguity changed the following segments", saved.Segments)
		}
		restored = saved
	}
	if jobs, err := s.Jobs(ctx, owner, before.ID); err != nil || len(jobs) != 0 {
		t.Fatal("structure enqueued work", jobs, err)
	}
}

func TestReviewStructureUndoStack(t *testing.T) {
	s := testStore(t)
	owner, initial := powerReviewProject(t, s)
	_, server := testAPI(t, s)
	session, csrf := sessionFor(t, s, owner)
	path := "/api/projects/" + initial.ID + "/review-structure"

	type response struct {
		Project   Project
		Undo      string
		UndoDepth int `json:"undo_depth"`
	}
	send := func(current Project, action reviewChange, depth int) response {
		t.Helper()
		action.Version, action.Generation = current.Version, current.Generation
		action.Width, action.Height = current.Width, current.Height
		status, raw := call(t, server, session, csrf, "POST", path, action)
		var result response
		if status != 200 || json.Unmarshal(raw, &result) != nil || result.UndoDepth != depth ||
			(result.Undo != "") != (depth > 0) || result.Project.Version != current.Version+1 {
			t.Fatalf("invalid %s at undo depth %d: %d %s", action.Action, depth, status, raw)
		}
		return result
	}
	start, end := int64(501), int64(5751)
	timed := send(initial, reviewChange{Action: "timing", FirstID: "a", Start: &start, End: &end}, 1)
	merged := send(timed.Project, reviewChange{Action: "merge", FirstID: "a"}, 2)
	deleted := send(merged.Project, reviewChange{Action: "delete", FirstID: "a"}, 3)
	current := deleted
	for i, previous := range []response{merged, timed, {Project: initial}} {
		popped := send(current.Project, reviewChange{Action: "undo", Undo: current.Undo}, 2-i)
		if status, _ := call(t, server, session, csrf, "POST", path, reviewChange{
			Action: "undo", Undo: current.Undo, Version: popped.Project.Version, Generation: popped.Project.Generation,
		}); status != 409 {
			t.Fatal("an already used receipt was accepted", status)
		}
		got, want := popped.Project.Segments, previous.Project.Segments
		if len(got) != len(want) {
			t.Fatal("undo did not restore the segment count", len(got), len(want))
		}
		for j, row := range got {
			row.Version = want[j].Version
			if row != want[j] {
				t.Fatal("undo restored the wrong segment", row, want[j])
			}
		}
		current = popped
	}
}

func TestReviewStructureMergeSRTAndPortraitASS(t *testing.T) {
	s := testStore(t)
	owner, p := powerReviewProject(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	path := "/api/projects/" + p.ID
	body := reviewChange{Version: p.Version, Generation: p.Generation, Width: p.Width, Height: p.Height, FirstID: "a", Action: "merge"}
	last := body
	last.FirstID = "last"
	if code, _ := call(t, server, token, csrf, "POST", path+"/review-structure", last); code != 400 {
		t.Fatal("accepted last merge", code)
	}
	if code, raw := call(t, server, token, csrf, "POST", path+"/review-structure", body); code != 200 {
		t.Fatal(code, string(raw))
	}
	p, err := s.Get(context.Background(), owner, p.ID)
	if err != nil || len(p.Segments) != 3 || p.Segments[1].End-p.Segments[1].Start != 9000 || !p.Segments[1].ReviewBoundary {
		t.Fatal(p, err)
	}
	for track, text := range map[string]string{"fr": "Approchez un peu. Écoutez bien le passage.", "ar": "اقتربوا من فضلكم استمعوا جيدا"} {
		code, raw := call(t, server, token, csrf, "GET", fmt.Sprintf("%s/subtitles/%s.srt?version=%d", path, track, p.Version), nil)
		srt := string(raw)
		if code != 200 || strings.Count(srt, " --> ") != 3 || !strings.Contains(srt, "00:00:00,750 --> 00:00:09,750") ||
			!strings.Contains(strings.Join(strings.Fields(srt), " "), text) {
			t.Fatal(track, code, srt)
		}
	}
	ass, err := groupedASS(context.Background(), p.Segments, 480, 854, "fr")
	if err != nil || strings.Count(ass, "Dialogue:") != 3 || !strings.Contains(ass, ",0:00:00.75,0:00:09.75,") {
		t.Fatal(ass, err)
	}
	// The dubbing path aligns the merged cue to verified speech. Those bounds
	// are deliberately different from its nine-second source interval.
	cue := p.Segments[1]
	p.Segments = []Segment{cue}
	g := []DubbingParagraph{{IDs: []string{cue.ID}, Text: cue.French}}
	words := []map[string]any{}
	for i, token := range strings.Fields(cue.French) {
		words = append(words, map[string]any{"word": token, "start": float64(i) / 4, "end": float64(i+1) / 4})
	}
	align, _ := json.Marshal(map[string]any{"words": words})
	ass, err = directAlignedASS(context.Background(), p, g, []directVoiceTake{{DurationMS: 2500}},
		[]directPlacement{{Start: 2000, VoiceStart: 2250, End: 4750}}, [][]byte{align})
	if err != nil || strings.Count(ass, "Dialogue:") != 1 || !strings.Contains(ass, ",0:00:02.25,0:00:04.00,") {
		t.Fatal(ass, err)
	}
}

func TestReviewStructureDeletionPreservesShortBlankAndHandlesEmpty(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage, q.TranslationSource, q.Duration = "review", 1, 4400
		q.Segments = []Segment{
			{ID: "left", Start: 0, End: 2000, Arabic: "هيا بنا", French: "Nous partons", Version: 1},
			{ID: "tiny", Start: 2000, End: 2400, Arabic: "نعم", French: "Oui.", Version: 1, ReviewBoundary: true},
			{ID: "right", Start: 2400, End: 4400, Arabic: "الآن", French: "maintenant.", Version: 1},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	path := "/api/projects/" + p.ID + "/review-structure"
	for _, target := range []string{"tiny", "left", "right"} {
		code, raw := call(t, server, token, csrf, "POST", path, reviewChange{Version: p.Version, Generation: p.Generation, FirstID: target, Action: "delete"})
		var res struct {
			Project Project
			Undo    string
		}
		if code != 200 || json.Unmarshal(raw, &res) != nil || res.Undo == "" {
			t.Fatal(code, string(raw))
		}
		p = res.Project
		if target == "tiny" {
			for _, track := range []string{"ar", "fr"} {
				got, err := groupedSRT(ctx, p.Segments, track)
				if err != nil || strings.Count(got, " --> ") != 2 || !strings.Contains(got, "00:00:02,000") || !strings.Contains(got, "00:00:02,400") {
					t.Fatal(track, got, err)
				}
			}
			code, raw := call(t, server, token, csrf, "POST", path, reviewChange{
				Version: p.Version, Generation: p.Generation, FirstID: "left", Action: "merge",
			})
			if code != 200 || json.Unmarshal(raw, &res) != nil || len(res.Project.Segments) != 1 ||
				res.Project.Segments[0].Start != 0 || res.Project.Segments[0].End != 4400 {
				t.Fatal("explicit merge did not cover the blank", code, string(raw))
			}
			p = res.Project
			code, raw = call(t, server, token, csrf, "POST", path, reviewChange{
				Version: p.Version, Generation: p.Generation, Action: "undo", Undo: res.Undo,
			})
			if code != 200 || json.Unmarshal(raw, &res) != nil || len(res.Project.Segments) != 2 ||
				res.Project.Segments[1].Start != 2400 || !res.Project.Segments[1].ReviewBreakBefore {
				t.Fatal("undo did not restore the blank", code, string(raw))
			}
			p = res.Project
		} else if target == "right" {
			if len(p.Segments) != 0 {
				t.Fatal(p.Segments)
			}
			code, raw = call(t, server, token, csrf, "POST", path, reviewChange{Version: p.Version, Generation: p.Generation, Action: "undo", Undo: res.Undo})
			if code != 200 || json.Unmarshal(raw, &res) != nil || len(res.Project.Segments) != 1 || res.Project.Segments[0].ID != "right" {
				t.Fatal(code, string(raw))
			}
		}
	}
}

func TestReviewStructureRacesTextSaveAndFencesUndo(t *testing.T) {
	s := testStore(t)
	owner, p := powerReviewProject(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	path := "/api/projects/" + p.ID
	body := reviewChange{Version: p.Version, Generation: p.Generation, Width: p.Width, Height: p.Height, FirstID: "a", Action: "merge"}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var codes [2]int
	var mergeRaw []byte
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		codes[0], mergeRaw = call(t, server, token, csrf, "POST", path+"/review-structure", body)
	}()
	go func() {
		defer wg.Done()
		<-start
		codes[1], _ = call(t, server, token, csrf, "PATCH", path+"/segments/a", map[string]any{"version": 1, "field": "french", "text": "Approchez bien"})
	}()
	close(start)
	wg.Wait()
	if !slices.Contains(codes[:], 200) || !slices.Contains(codes[:], 409) {
		t.Fatal("racing edits unexpectedly accepted/rejected", codes)
	}

	p, err := s.Get(context.Background(), owner, p.ID)
	if err != nil || p.Version != 2 {
		t.Fatal(p.Version, err)
	}
	if codes[0] != 200 {
		if p.Segments[1].French != "Approchez bien" || len(p.Segments) != 6 {
			t.Fatal("lost competing text", p.Segments)
		}
		body.Version = p.Version
		code, raw := call(t, server, token, csrf, "POST", path+"/review-structure", body)
		if code != 200 {
			t.Fatal(code, string(raw))
		}
		mergeRaw = raw
	}
	var merged struct {
		Project Project
		Undo    string
	}
	if json.Unmarshal(mergeRaw, &merged) != nil || len(merged.Project.Segments) != 3 {
		t.Fatal(string(mergeRaw))
	}
	code, raw := call(t, server, token, csrf, "PATCH", path+"/segments/a", map[string]any{
		"version": merged.Project.Segments[1].Version, "field": "arabic", "text": "نص أحدث",
	})
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	// Even a crafted request using the current version cannot replay an
	// older inverse operation after a text save.
	if code, _ := call(t, server, token, csrf, "POST", path+"/review-structure", reviewChange{
		Action: "undo", Undo: merged.Undo, Version: merged.Project.Version + 1, Generation: p.Generation,
	}); code != 409 {
		t.Fatal("undo overwrote newer text", code)
	}
}
