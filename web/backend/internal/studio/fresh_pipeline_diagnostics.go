package studio

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func freshRedactor(c Config, r DubbingRuntimeCandidate) func(string) string {
	secrets := []string{c.DB, c.GroqKey, c.OpenRouterKey, c.JobsToken, c.MediaToken, base64.StdEncoding.EncodeToString(c.EncryptionKey)}
	for _, path := range []string{r.TokenFile, r.KeyFile} {
		if raw, e := freshRead(path, 65536, true); e == nil {
			secrets = append(secrets, strings.TrimSpace(string(raw)))
		}
	}
	credential := regexp.MustCompile(`(?i)(bearer\s+|tarjama_session[=:]\s*|X-CSRF-Token[=:]\s*)[^\s";,]+`)
	return func(s string) string {
		for _, secret := range secrets {
			if len(secret) > 3 {
				s = strings.ReplaceAll(s, secret, "[REDACTED]")
			}
		}
		return credential.ReplaceAllString(s, "[REDACTED-CREDENTIAL]")
	}
}

type freshPrivateLog struct {
	Public, Private *os.File
	Redact          func(string) string
}

func (w freshPrivateLog) Write(p []byte) (int, error) {
	// Private evidence is useful text, not only its digest; bounded and redacted.
	st, e := w.Private.Stat()
	if e != nil {
		return 0, e
	}
	line := w.Redact(string(p))
	if len(line) > 16384 {
		line = line[:16384] + " [TRUNCATED]\n"
	}
	if st.Size() < 4<<20 {
		if _, e = w.Private.WriteString(line); e != nil {
			return 0, e
		}
		_ = w.Private.Sync()
	}
	return freshFilteredLog{w.Public}.Write(p)
}
func (f *freshCampaign) captureFailure(cause error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	redact := freshRedactor(f.Config, f.Runtime)
	evidence := map[string]any{"utc": time.Now().UTC(), "phase": f.Report.Phase, "native_type": fmt.Sprintf("%T", cause), "native_cause": redact(cause.Error()), "project": f.Report.Project, "original": f.Report.Original, "dub": f.Report.Dub, "no_ack_sent_by_capture": true}
	// Read-only DB evidence: bounded operational metadata, never business writes.
	rows, e := f.S.DB.Query(ctx, `SELECT kind,state,message,attempts FROM jobs ORDER BY created_at`)
	if e == nil {
		var jobs []map[string]any
		for rows.Next() {
			var kind, state, message string
			var attempts int
			if rows.Scan(&kind, &state, &message, &attempts) != nil {
				break
			}
			jobs = append(jobs, map[string]any{"kind": kind, "state": state, "native_message": redact(message), "attempts": attempts})
		}
		rows.Close()
		evidence["jobs"] = jobs
	}
	client, e := (qualificationMTLSIdentity{Address: f.Runtime.Address, Socket: f.Runtime.Socket, TokenFile: f.Runtime.TokenFile, CAFile: f.Runtime.CAFile, CertFile: f.Runtime.CertFile, KeyFile: f.Runtime.KeyFile}).client()
	if e == nil {
		defer client.HTTP.CloseIdleConnections()
		rows, x := f.S.DB.Query(ctx, `SELECT remote_id,profile FROM dubbing_operations WHERE remote_id<>'' ORDER BY updated_at DESC LIMIT 8`)
		type pending struct{ Remote, Profile string }
		var items []pending
		if x == nil {
			for rows.Next() {
				var p pending
				if rows.Scan(&p.Remote, &p.Profile) == nil {
					items = append(items, p)
				}
			}
			rows.Close()
		}
		var remotes []map[string]any
		for _, p := range items {
			op, x := client.status(ctx, p.Remote)
			entry := map[string]any{"id": p.Remote, "profile": p.Profile}
			if x != nil {
				entry["read_error"] = redact(x.Error())
			} else {
				entry["state"], entry["final_state"], entry["error"] = op.State, op.FinalState, redact(op.Error)
				if op.State == "failed" || op.State == "cancelled" {
					api, x := operationPath(p.Remote)
					if x == nil {
						res, x := client.do(ctx, "GET", api+"/diagnostics", nil, 0, nil)
						if x == nil {
							raw, x := io.ReadAll(io.LimitReader(res.Body, 8193))
							res.Body.Close()
							if x == nil {
								if len(raw) > 8192 {
									raw = raw[:8192]
									entry["diagnostic_truncated"] = true
								}
								entry["diagnostic"] = redact(string(raw))
							}
						}
					}
				}
			}
			remotes = append(remotes, entry)
		}
		evidence["dubbing_remote"] = remotes
	}
	evidence["ordinary_remote"] = f.captureOrdinaryRemotes(ctx, redact)
	_ = freshAtomic(filepath.Join(f.C.Journal, "private", "failure.json"), evidence)
	// The raw brokers and DB are retained. No ACK, retry, pin retirement or
	// SQL recovery is attempted after an autonomy failure.
}

func (f *freshCampaign) cancelActive() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	record := map[string]any{"utc": time.Now().UTC(), "policy": "ordinary cancellation only; never ACK diagnostics, retry or recover failed jobs"}
	var outcomes []map[string]any
	jobs, e := f.S.Jobs(ctx, f.Owner, f.Report.Project)
	if e == nil {
		for _, j := range jobs {
			if j.State == "queued" || j.State == "running" || j.State == "waiting_provider" {
				x := f.api(ctx, "POST", "/api/projects/"+f.Report.Project+"/jobs/"+j.ID+"/cancel", nil, nil)
				outcomes = append(outcomes, map[string]any{"job": j.ID, "api_cancel_confirmed": x == nil})
			}
		}
	}
	dubbing, e := f.S.DubbingJobs(ctx, f.Owner, f.Report.Project)
	if e == nil {
		for _, j := range dubbing {
			if j.State == "queued" || j.State == "running" {
				x := f.api(ctx, "POST", "/api/projects/"+f.Report.Project+"/doublages/"+j.ID+"/cancel", nil, nil)
				outcomes = append(outcomes, map[string]any{"job": j.ID, "api_cancel_confirmed": x == nil})
			}
		}
	}
	type item struct {
		Remote string
		Media  bool
	}
	rows, e := f.S.DB.Query(ctx, `SELECT remote_id,true FROM media_operations WHERE remote_id<>'' AND NOT retired UNION ALL SELECT remote_id,false FROM dubbing_operations WHERE remote_id<>'' AND NOT retired`)
	var items []item
	if e == nil {
		for rows.Next() {
			var x item
			if rows.Scan(&x.Remote, &x.Media) == nil {
				items = append(items, x)
			}
		}
		rows.Close()
	}
	media, me := NewIsolatedClient(f.Config.JobsURL, f.Config.JobsToken, f.Config.JobsCA)
	dub, de := (qualificationMTLSIdentity{Address: f.Runtime.Address, Socket: f.Runtime.Socket, TokenFile: f.Runtime.TokenFile, CAFile: f.Runtime.CAFile, CertFile: f.Runtime.CertFile, KeyFile: f.Runtime.KeyFile}).client()
	if me == nil {
		defer media.HTTP.CloseIdleConnections()
	}
	if de == nil {
		defer dub.HTTP.CloseIdleConnections()
	}
	for _, x := range items {
		client := dub
		if x.Media {
			client = media
		}
		if client == nil {
			continue
		}
		op, e := client.status(ctx, x.Remote)
		if e == nil && dubbingRemotePending(op.State) {
			e = client.action(ctx, x.Remote, "cancel")
			outcomes = append(outcomes, map[string]any{"remote": x.Remote, "cancel_requested": e == nil, "terminal_confirmed": false})
		}
	}
	record["outcomes"] = outcomes
	_ = freshAtomic(filepath.Join(f.C.Journal, "private", "cancellation.json"), record)
}

func (f *freshCampaign) captureOrdinaryRemotes(ctx context.Context, redact func(string) string) []map[string]any {
	client, e := NewIsolatedClient(f.Config.JobsURL, f.Config.JobsToken, f.Config.JobsCA)
	if e != nil {
		return nil
	}
	defer client.HTTP.CloseIdleConnections()
	rows, e := f.S.DB.Query(ctx, `SELECT remote_id,definition->'request'->>'profile' FROM media_operations WHERE remote_id<>'' ORDER BY updated_at DESC LIMIT 8`)
	if e != nil {
		return nil
	}
	type item struct{ ID, Profile string }
	var items []item
	for rows.Next() {
		var p item
		if rows.Scan(&p.ID, &p.Profile) == nil {
			items = append(items, p)
		}
	}
	rows.Close()
	var evidence []map[string]any
	for _, p := range items {
		entry := map[string]any{"id": p.ID, "profile": p.Profile}
		op, e := client.status(ctx, p.ID)
		if e != nil {
			entry["read_error"] = redact(e.Error())
		} else {
			entry["state"], entry["error"] = op.State, redact(op.Error)
			if op.State == "failed" || op.State == "cancelled" {
				api, e := operationPath(p.ID)
				if e == nil {
					res, e := client.do(ctx, "GET", api+"/diagnostics", nil, 0, nil)
					if e == nil {
						raw, e := io.ReadAll(io.LimitReader(res.Body, 8192))
						res.Body.Close()
						if e == nil {
							entry["diagnostic"] = redact(string(raw))
						}
					}
				}
			}
		}
		evidence = append(evidence, entry)
	}
	return evidence
}
