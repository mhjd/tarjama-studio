package studio

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"strings"
	"testing"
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
