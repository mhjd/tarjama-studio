package studio

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDubbingReconcilesCommittedCheckpointAck(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	remote := strings.Repeat("a", 32)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); err != nil {
			return err
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cp := DubbingCheckpoint{ArtifactSHA256: strings.Repeat("b", 64), RemoteID: remote}
	if err = s.RecordDubbingUnit(ctx, work, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	ackCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/jobs/"+remote && r.Method == "GET" {
			json.NewEncoder(w).Encode(map[string]string{"id": remote, "state": "succeeded"})
			return
		}
		if r.URL.Path == "/v1/jobs/"+remote+"/ack" && r.Method == "POST" {
			ackCount++
			w.WriteHeader(204)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: strings.Repeat("x", 32), HTTP: server.Client()}
	if err = s.ReconcileDubbingAcknowledgements(ctx, client); err != nil {
		t.Fatal(err)
	}
	if err = s.ReconcileDubbingAcknowledgements(ctx, client); err != nil {
		t.Fatal(err)
	}
	if ackCount != 1 {
		t.Fatal("ACK non idempotent", ackCount)
	}
}

func TestDubbingReconcilesCancelledRemoteOperation(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); err != nil {
			return err
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	key, err := dubbingOperationKey(work)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingOperation(ctx, work, key, "tarjama-tts-qwen-v1"); err != nil {
		t.Fatal(err)
	}
	remote := strings.Repeat("b", 32)
	if err = s.recordDubbingRemote(ctx, work, key, remote); err != nil {
		t.Fatal(err)
	}
	_, api := testAPI(t, s)
	other, _ := fixture(t, s)
	otherToken, otherCSRF := sessionFor(t, s, other)
	token, csrf := sessionFor(t, s, owner)
	path := "/api/projects/" + p.ID + "/doublages/" + work.ID + "/cancel"
	if code, _ := call(t, api, otherToken, otherCSRF, "POST", path, nil); code != 404 {
		t.Fatal("autre utilisateur", code)
	}
	if code, _ := call(t, api, token, csrf, "POST", path, nil); code != 204 {
		t.Fatal("annulation", code)
	}
	state := "running"
	cancels, acks := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/jobs/"+remote && r.Method == "GET":
			json.NewEncoder(w).Encode(map[string]string{"id": remote, "state": state})
		case r.URL.Path == "/v1/jobs/"+remote+"/cancel":
			cancels++
			state = "cancelled"
			w.WriteHeader(204)
		case r.URL.Path == "/v1/jobs/"+remote+"/ack":
			acks++
			state = "acknowledged"
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: strings.Repeat("x", 32), HTTP: server.Client()}
	for i := 0; i < 3; i++ {
		if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
			t.Fatal(err)
		}
	}
	if cancels != 1 || acks != 1 {
		t.Fatal("nettoyage incohérent", cancels, acks)
	}
}

func TestDubbingCleanupSurvivesProjectDeletion(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	remote := strings.Repeat("c", 32)
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES('orphan-key','deleted-job','deleted-owner','deleted-project',0,'synthesize','tarjama-tts-qwen-v1','4482',$1)`, remote)
	if err != nil {
		t.Fatal(err)
	}
	state := "running"
	cancels, acks := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/jobs/"+remote && r.Method == "GET":
			json.NewEncoder(w).Encode(map[string]string{"id": remote, "state": state})
		case r.URL.Path == "/v1/jobs/"+remote+"/cancel":
			cancels++
			state = "cancelled"
			w.WriteHeader(204)
		case r.URL.Path == "/v1/jobs/"+remote+"/ack":
			acks++
			state = "acknowledged"
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: strings.Repeat("x", 32), HTTP: server.Client()}
	for i := 0; i < 3; i++ {
		if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
			t.Fatal(err)
		}
	}
	if cancels != 1 || acks != 1 {
		t.Fatal("nettoyage absent", cancels, acks)
	}
}
