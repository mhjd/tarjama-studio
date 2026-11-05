package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectHandoffReceiptAndTombstone(t *testing.T) {
	created, cancelled := false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/jobs/job1/handoff":
			if cancelled {
				http.Error(w, "cancelled", http.StatusConflict)
				return
			}
			created = true
		case r.Method == "POST" && r.URL.Path == "/v1/jobs/job1/handoff/cancel":
			cancelled = true
			created = false
		case r.Method == "GET" && r.URL.Path == "/v1/jobs/job1/handoff":
			if !created {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(dubbingHandoffReceipt{JobID: "job1", Name: "job1.mp4", Size: 12, SHA256: strings.Repeat("a", 64)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		receipt, err := c.directHandoff(ctx, "job1", true)
		if err != nil || receipt.Size != 12 {
			t.Fatal("handoff replay", err)
		}
	}
	if err := c.json(ctx, "POST", "/v1/jobs/job1/handoff/cancel", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.directHandoff(ctx, "job1", true); err == nil {
		t.Fatal("late handoff accepted")
	}
	if _, err := c.directHandoff(ctx, "../job1", true); err == nil {
		t.Fatal("unsafe job id accepted")
	}
}

func TestDirectAbortPersistsBeforeRemoteAndRecovers(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	pub := id()
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state) VALUES($1,'key','job1','owner','project','job',1,1,'lease','pin','source','voice',1,'subs',1,'manifest','{}','output',1,1,1,'prepared')`, pub)
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var state string
		if e := s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); e != nil || state != "abort_requested" {
			t.Error("remote cancel before durable intention", e, state)
		}
		attempts++
		if attempts == 1 {
			w.WriteHeader(202)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
	if err = s.requestDirectHandoffAbort(ctx, c, pub); err == nil {
		t.Fatal("interrupted cancellation succeeded")
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "abort_requested" {
		t.Fatal("lost cancellation intent", state, err)
	}
	if err = s.requestDirectHandoffAbort(ctx, c, pub); err != nil {
		t.Fatal("reconciliation", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "aborted" {
		t.Fatal("abort not completed", state, err)
	}
}

func TestDirectRetentionPersistsAndRetriesDeletion(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	pub := id()
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state,published_at,acknowledged) VALUES($1,'key','job1','owner','project','job',1,1,'lease','pin','source','voice',1,'subs',1,'manifest','{}','output',1,1,1,'committed',clock_timestamp()-interval '8 days',true)`, pub)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.scheduleExpiredDirectPublications(ctx); err != nil {
		t.Fatal(err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "delete_requested" {
		t.Fatal("expiry intent", state, err)
	}
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" || r.URL.Path != "/v1/jobs/job1/handoff" {
			t.Error("unexpected deletion")
			w.WriteHeader(400)
			return
		}
		attempts++
		if attempts == 1 {
			w.WriteHeader(202)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
	if err = s.reconcileDirectHandoffDeletes(ctx, c); err == nil {
		t.Fatal("pending deletion accepted")
	}
	if err = s.reconcileDirectHandoffDeletes(ctx, c); err != nil {
		t.Fatal("retry deletion", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "deleted" {
		t.Fatal("deletion state", state, err)
	}
}

func TestDirectOrphanRetentionWaitsForAck(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	pub := id()
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state,published_at) VALUES($1,'key','job2','owner','deleted-project','deleted-job',1,1,'lease','pin','source','voice',1,'subs',1,'manifest','{}','output',1,1,1,'committed',clock_timestamp())`, pub)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.scheduleExpiredDirectPublications(ctx); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { attempts++; w.WriteHeader(200) }))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
	if err = s.reconcileDirectHandoffDeletes(ctx, c); err != nil || attempts != 0 {
		t.Fatal("unacknowledged object deleted", err)
	}
	if err = s.MarkDirectPublicationAcknowledged(ctx, "job2"); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDirectHandoffDeletes(ctx, c); err != nil || attempts != 1 {
		t.Fatal("orphan not cleaned", err)
	}
}

// The handoff is the actual downloadable MP4, not a redundant temporary link.
// It must survive ACK and be removed only after expiry or deletion of the job.
func TestDirectHandoffSurvivesAckUntilRetentionExpires(t *testing.T) {
	s, owner, p, _, _ := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='succeeded',lease='',lease_until=NULL WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	pub := id()
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state,published_at,acknowledged) VALUES($1,'key','job-retention',$2,$3,$4,1,1,'lease','pin','source','voice',1,'subs',1,'manifest','{}','output',1,1,1,'committed',clock_timestamp(),true)`, pub, owner, p.ID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" || r.URL.Path != "/v1/jobs/job-retention/handoff" {
			t.Error("unexpected request")
		}
		attempts++
		out.WriteHeader(200)
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
	if err = s.scheduleExpiredDirectPublications(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDirectHandoffDeletes(ctx, client); err != nil || attempts != 0 {
		t.Fatal("live publication deleted", attempts, err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "committed" {
		t.Fatal(state, err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_publications SET published_at=clock_timestamp()-interval '8 days' WHERE id=$1`, pub); err != nil {
		t.Fatal(err)
	}
	if err = s.scheduleExpiredDirectPublications(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDirectHandoffDeletes(ctx, client); err != nil || attempts != 1 {
		t.Fatal("expired publication not cleaned", attempts, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, pub).Scan(&state); err != nil || state != "deleted" {
		t.Fatal(state, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&state); err != nil || state != "expired" {
		t.Fatal("job not expired", state, err)
	}
}

func TestHandoffTerminalResponseRequiredForAudioAndVideo(t *testing.T) {
	for _, tc := range []struct{ method, suffix string }{{"POST", "/handoff/cancel"}, {"DELETE", "/handoff"}} {
		t.Run(tc.method, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != "/v1/jobs/job1"+tc.suffix {
					t.Error("unexpected action")
				}
				calls++
				if calls == 1 {
					w.WriteHeader(202)
					return
				}
				w.WriteHeader(200)
			}))
			defer server.Close()
			client := &IsolatedClient{URL: server.URL, Token: "test", HTTP: server.Client()}
			if err := client.confirmedHandoffAction(context.Background(), "job1", tc.method, tc.suffix); err == nil {
				t.Fatal("pending accepted as terminal")
			}
			if err := client.confirmedHandoffAction(context.Background(), "job1", tc.method, tc.suffix); err != nil {
				t.Fatal(err)
			}
		})
	}
}
