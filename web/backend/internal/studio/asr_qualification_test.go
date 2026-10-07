package studio

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Reuse the administrator's public provider responses without credentials or
// provider calls. Keep the evidence outside the repository and read-only.
func TestASRQualificationSavedResponsesOnWorker(t *testing.T) {
	path := os.Getenv("ASR_QUALIFICATION_CASES")
	if path == "" {
		t.Skip("public qualification fixtures not supplied")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		ID       string  `json:"id"`
		Duration float64 `json:"duration"`
		Raw      string  `json:"raw"`
	}
	if err = json.Unmarshal(data, &cases); err != nil || len(cases) != 20 {
		t.Fatalf("expected 20 retained responses: %d %v", len(cases), err)
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			var response ASRResponse
			if err := json.Unmarshal([]byte(c.Raw), &response); err != nil {
				t.Fatal(err)
			}
			chunk := ASRChunk{Duration: c.Duration, Response: response, Raw: json.RawMessage(c.Raw)}
			duration := int64(math.Round(c.Duration * 1000))
			want, err := MergeASR([]ASRChunk{chunk}, duration)
			if err != nil {
				t.Fatal(err)
			}
			if err = ValidateSegments(want); err != nil {
				t.Fatal(err)
			}
			s := testStore(t)
			ctx := context.Background()
			owner, project := fixture(t, s)
			project.Stage, project.Segments, project.Duration = "preparing", nil, duration
			_, err = s.Mutate(ctx, owner, project.ID, func(p *Project, tx pgx.Tx) error {
				*p = project
				return enqueue(ctx, tx, owner, *p, "transcribe")
			})
			if err != nil {
				t.Fatal(err)
			}
			job, err := s.Claim(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Chunk(ctx, job, 0, chunk, GroqModel, "asr-desktop-v1", 99); err != nil {
				t.Fatal(err)
			}
			// Nil Media/Providers make any unexpected download/API call fail.
			worked, err := (&Worker{Store: s}).Once(ctx)
			if err != nil || !worked {
				t.Fatal(worked, err)
			}
			saved, err := s.Get(ctx, owner, project.ID)
			if err != nil || saved.Stage != "cleaning" || len(saved.Segments) != len(want) {
				t.Fatal(saved.Stage, err)
			}
			for i := range want {
				want[i].ID = saved.Segments[i].ID // IDs are generated at publication.
			}
			if !reflect.DeepEqual(saved.Segments, want) {
				t.Fatal("persisted transcription changed during worker resume")
			}
			retained, err := s.Chunks(ctx, job)
			if err != nil || len(retained) != 1 {
				t.Fatal(len(retained), err)
			}
			var raw ASRChunk
			if err = json.Unmarshal(retained[0], &raw); err != nil || !reflect.DeepEqual(raw.Response, response) {
				t.Fatal("original response modified", err)
			}
		})
	}
}
