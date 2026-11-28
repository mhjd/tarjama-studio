package studio

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestUnifiedReviewRecoversLegacyArabicExactlyOnce(t *testing.T) {
	s := testStore(t)
	owner, p := fixture(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	for range 2 {
		code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/prepare-review", map[string]any{"version": p.Version})
		if code != 200 {
			t.Fatal(code, string(body))
		}
	}
	jobs, e := s.Jobs(context.Background(), owner, p.ID)
	if e != nil || len(jobs) != 1 || jobs[0].Kind != "translate" {
		t.Fatal(jobs, e)
	}
	after, _ := s.Get(context.Background(), owner, p.ID)
	if after.Stage != "translating" || after.Segments[0].Arabic != p.Segments[0].Arabic || after.Segments[0].ID != p.Segments[0].ID {
		t.Fatal("legacy source altered", after)
	}
}
func TestUnifiedReviewDoesNotReplaceFrenchOrCrossIdentities(t *testing.T) {
	s := testStore(t)
	owner, p := fixture(t, s)
	other, _ := fixture(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	bt, bc := sessionFor(t, s, other)
	_, e := s.Mutate(context.Background(), owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.TranslationSource = 1
		for i := range q.Segments {
			q.Segments[i].French = "Ma retouche française."
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	code, _ := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/prepare-review", map[string]any{"version": p.Version})
	if code != 200 {
		t.Fatal(code)
	}
	jobs, _ := s.Jobs(context.Background(), owner, p.ID)
	if len(jobs) != 0 {
		t.Fatal("retranslation enqueued", jobs)
	}
	for _, path := range []string{"review-groups", "prepare-review"} {
		method := "GET"
		var body any
		if path == "prepare-review" {
			method = "POST"
			body = map[string]any{"version": p.Version}
		}
		code, _ = call(t, server, bt, bc, method, "/api/projects/"+p.ID+"/"+path, body)
		if code != 404 {
			t.Fatal("cross account access", path, code)
		}
	}
}
func TestUnifiedReviewUsesS1WithoutChangingSource(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	before, e := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "review"
		q.TranslationSource = 1
		q.Segments[0].French = "La température"
		q.Segments[1].French = "augmente."
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	code, body := call(t, server, token, csrf, "GET", "/api/projects/"+p.ID+"/review-groups", nil)
	var got struct {
		Version int64         `json:"version"`
		Groups  []reviewGroup `json:"groups"`
	}
	json.Unmarshal(body, &got)
	if code != 200 || got.Version != before.Version || len(got.Groups) != 1 {
		t.Fatal(code, string(body))
	}
	group := got.Groups[0]
	if strings.Join(group.IDs, ",") != "one,two" || group.Start != 0 ||
		group.End != 4000 || group.French != "La température augmente." ||
		group.Arabic != strings.TrimSpace(before.Segments[0].Arabic)+" "+strings.TrimSpace(before.Segments[1].Arabic) {
		t.Fatalf("unexpected subtitle: %+v", group)
	}
	after, _ := s.Get(ctx, owner, p.ID)
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Fatal("grouping mutated stored segments")
	}
}
func TestUnifiedReviewBackfillIsExplicitIdempotentAndPreservesFrench(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	other, q := fixture(t, s)
	s.Mutate(ctx, other, q.ID, func(p *Project, _ pgx.Tx) error {
		p.TranslationSource = 1
		p.Segments[0].French = "Conserver."
		return nil
	})
	n, e := s.BackfillReview(ctx, false, 100)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	jobs, _ := s.Jobs(ctx, owner, p.ID)
	if len(jobs) != 0 {
		t.Fatal("dry report wrote jobs")
	}
	n, e = s.BackfillReview(ctx, true, 100)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	n, e = s.BackfillReview(ctx, true, 100)
	if e != nil || n != 0 {
		t.Fatal("backfill duplicated", n, e)
	}
	after, _ := s.Get(ctx, other, q.ID)
	if after.Segments[0].French != "Conserver." {
		t.Fatal("existing French changed")
	}
}

func TestUnifiedBackfillDoesNotHideEligibleProjectsBehindPartialFrench(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, partial := fixture(t, s)
	rawOwner, raw := fixture(t, s)
	eligibleOwner, eligible := fixture(t, s)
	if _, e := s.Mutate(ctx, owner, partial.ID, func(p *Project, _ pgx.Tx) error {
		p.Segments[0].French = "Retouche antérieure à conserver."
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Mutate(ctx, rawOwner, raw.ID, func(p *Project, _ pgx.Tx) error {
		p.Stage = "cleaning"
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	n, e := s.BackfillReview(ctx, false, 1)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	n, e = s.BackfillReview(ctx, true, 1)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	after, _ := s.Get(ctx, eligibleOwner, eligible.ID)
	if after.Stage != "translating" {
		t.Fatal("eligible project was not resumed", after.Stage)
	}
	jobs, _ := s.Jobs(ctx, owner, partial.ID)
	if len(jobs) != 0 {
		t.Fatal("partial French replaced")
	}
	for _, limit := range []int{0, 1001} {
		if _, e := s.BackfillReview(ctx, true, limit); e == nil {
			t.Fatal("unbounded batch accepted")
		}
	}
}

func TestReviewGroupEditPersistsOneCueAndRejectsStaleWrites(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	other, _ := fixture(t, s)
	_, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	otherToken, otherCSRF := sessionFor(t, s, other)
	before, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage, q.TranslationSource = "ready", q.ArabicVersion
		q.ConfirmedReview = q.Version
		q.Segments[0].French, q.Segments[1].French = "La température", "augmente."
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + p.ID + "/review-groups"
	code, body := call(t, server, token, csrf, "GET", path, nil)
	var review struct {
		Groups []reviewGroup `json:"groups"`
	}
	if err := json.Unmarshal(body, &review); err != nil || code != 200 || len(review.Groups) != 1 {
		t.Fatal(code, string(body), err)
	}
	group := review.Groups[0]
	edit := map[string]any{
		"ids": group.IDs, "versions": group.Versions, "generation": before.Generation,
		"field": "french", "text": "La température baisse.",
	}
	patch := path + "/one"
	if code, _ := call(t, server, otherToken, otherCSRF, "PATCH", patch, edit); code != 404 {
		t.Fatal("cross account edit", code)
	}
	partial := map[string]any{"ids": []string{"one"}, "versions": group.Versions[:1],
		"generation": before.Generation, "field": "french", "text": "Bloc incomplet."}
	if code, _ := call(t, server, token, csrf, "PATCH", patch, partial); code != 409 {
		t.Fatal("incomplete group accepted", code)
	}
	code, body = call(t, server, token, csrf, "PATCH", patch, edit)
	var saved Project
	if err := json.Unmarshal(body, &saved); err != nil || code != 200 || len(saved.Segments) != 1 {
		t.Fatal(code, string(body), err)
	}
	subtitle := saved.Segments[0]
	if subtitle.ID != "one" || subtitle.Start != group.Start || subtitle.End != group.End ||
		subtitle.Arabic != group.Arabic || subtitle.French != "La température baisse." || !subtitle.ReviewBoundary ||
		saved.Version != before.Version+1 || saved.ArabicVersion != before.ArabicVersion ||
		saved.ConfirmedReview != 0 || saved.Stage != "review" {
		t.Fatalf("unexpected project after bilingual edit: %+v", saved)
	}
	if code, _ := call(t, server, token, csrf, "PATCH", patch, edit); code != 409 {
		t.Fatal("stale members accepted", code)
	}
	edit["ids"], edit["versions"], edit["field"], edit["text"] = []string{"one"}, []int64{subtitle.Version}, "arabic", "نص مصحح"
	code, body = call(t, server, token, csrf, "PATCH", patch, edit)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	after, err := s.Get(ctx, owner, p.ID)
	if err != nil || len(after.Segments) != 1 || after.ArabicVersion != before.ArabicVersion+1 ||
		after.Segments[0].Arabic != "نص مصحح" || after.Segments[0].French != subtitle.French {
		t.Fatal(after, err)
	}
	code, body = call(t, server, token, csrf, "GET", "/api/projects/"+p.ID+"/subtitles/fr.srt?version="+strconv.FormatInt(after.Version, 10), nil)
	if code != 200 || !strings.Contains(string(body), "00:00:00,000 --> 00:00:04,000\r\nLa température baisse.") {
		t.Fatal(code, string(body))
	}
}
