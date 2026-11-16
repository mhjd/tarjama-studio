package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"tarjama/web/internal/references"
	"time"

	"github.com/jackc/pgx/v5"
)

const freshURL = "https://www.youtube.com/watch?v=YuV8IY-Bgoc"

type freshReport struct {
	Version                  int                      `json:"version"`
	InputKind                string                   `json:"input_kind"`
	QualificationURLDownload bool                     `json:"qualification_url_download"`
	InputMedia               *freshInputMedia         `json:"input_media,omitempty"`
	RunID                    string                   `json:"run_id"`
	Status                   string                   `json:"status"`
	Phase                    string                   `json:"phase"`
	Failure                  string                   `json:"failure_category,omitempty"`
	Started                  time.Time                `json:"started"`
	Deadline                 time.Time                `json:"deadline"`
	Finished                 *time.Time               `json:"finished,omitempty"`
	Project                  string                   `json:"project_id,omitempty"`
	Original                 string                   `json:"original_job_id,omitempty"`
	Dub                      string                   `json:"dubbing_job_id,omitempty"`
	Calls                    int                      `json:"native_worker_calls"`
	RetryCount               int                      `json:"ordinary_recovery_records"`
	RangeChecks              int                      `json:"first_export_availability_checks"`
	Units                    int                      `json:"completed_dubbing_units"`
	SourceMS                 int64                    `json:"source_ms"`
	Segments                 int                      `json:"segment_count"`
	TranslationPrompt        string                   `json:"translation_prompt"`
	TranslationSHA           string                   `json:"translation_prompt_sha256"`
	MediaBroker              string                   `json:"qualification_media_broker,omitempty"`
	SpeechPolicy             string                   `json:"speech_policy,omitempty"`
	SpeechSHA                string                   `json:"speech_sha256,omitempty"`
	SpeechParagraphs         int                      `json:"speech_filtered_paragraphs"`
	VoiceAdmissionMemory     int64                    `json:"voice_admission_memory_bytes,omitempty"`
	TextSHA                  map[string]string        `json:"text_sha256,omitempty"`
	Budget                   map[string]any           `json:"external_budget,omitempty"`
	Artifacts                map[string]freshArtifact `json:"artifacts"`
	Bypasses                 []string                 `json:"not_tested_or_bypassed"`
	MinMetrics               *freshMetrics            `json:"minimum_resources,omitempty"`
}
type freshCampaign struct {
	C                           freshConfig
	Config                      Config
	Runtime                     DubbingRuntimeCandidate
	S                           *Store
	Report                      freshReport
	Budget                      *freshBudget
	HTTP                        *http.Client
	Origin, Cookie, CSRF, Owner string
	Events                      *os.File
	RemoteRender                string
	firstPrefixSHA              string
	lastSignature               string
	lastProgress                time.Time
}

func (f *freshCampaign) save() error {
	f.Report.Budget = f.Budget.snapshot()
	if e := freshAtomic(filepath.Join(f.C.Journal, "report.json"), f.Report); e != nil {
		return e
	}
	md := fmt.Sprintf("# Qualification fraîche Sirat\n\nEntrée : **%s**.\n\nÉtat : **%s**. Phase : `%s`. Motif : `%s`.\n\nProjet `%s`; original `%s`; doublage `%s`.\n\nWorker calls %d; checkpoints %d; contrôles du premier MP4 %d.\n\nPrompt `%s`, SHA `%s`.\n\nLogin/OIDC et interface non testés. Validation linguistique humaine remplacée par une validation structurelle explicite du scénario. Succès technique éventuel limité à cette vidéo réelle d’une heure, sans garantie 2h ni jugement d’écoute.\n\nLes détails et empreintes sont dans report.json; aucun secret ou texte utilisateur n’est écrit dans ce rapport.\n", freshInputSummary(f.Report), f.Report.Status, f.Report.Phase, f.Report.Failure, f.Report.Project, f.Report.Original, f.Report.Dub, f.Report.Calls, f.Report.Units, f.Report.RangeChecks, f.Report.TranslationPrompt, f.Report.TranslationSHA)
	return writeFreshMarkdown(filepath.Join(f.C.Journal, "report.md"), md)
}
func writeFreshMarkdown(path, s string) error {
	tmp := path + ".partial"
	if e := os.WriteFile(tmp, []byte(s), 0600); e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func (f *freshCampaign) event(kind string, fields map[string]any) error {
	fields["event"], fields["utc"], fields["phase"] = kind, time.Now().UTC(), f.Report.Phase
	raw, e := json.Marshal(fields)
	if e != nil {
		return e
	}
	if _, e = f.Events.Write(append(raw, '\n')); e != nil {
		return e
	}
	return f.Events.Sync()
}
func (f *freshCampaign) metrics() (freshMetrics, error) {
	m, e := freshReadMetrics(f.C.MetricsFile)
	if e != nil {
		return m, e
	}
	if f.Report.MinMetrics == nil {
		x := m
		f.Report.MinMetrics = &x
	} else {
		q := f.Report.MinMetrics
		q.Root = min(q.Root, m.Root)
		q.Annex = min(q.Annex, m.Annex)
		q.Memory = min(q.Memory, m.Memory)
	}
	return m, nil
}
func (f *freshCampaign) awaitResources(ctx context.Context, phase string) error {
	reserve, memory := freshPhaseReserve(f.C, phase)
	end := time.Now().Add(time.Duration(f.C.WaitSeconds) * time.Second)
	for {
		m, e := f.metrics()
		if e != nil {
			return e
		}
		if m.Annex >= 10*freshGiB+reserve && m.Memory >= memory {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("fresh_resource_wait_timeout")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
func (f *freshCampaign) monitored(ctx context.Context, phase string, fn func(context.Context) error) error {
	if e := f.awaitResources(ctx, phase); e != nil {
		return e
	}
	unit, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(unit) }()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	nextAvailability := time.Now().Add(30 * time.Second)
	stop := func(e error) error {
		cancel()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
		}
		return e
	}
	for {
		select {
		case e := <-done:
			return e
		case <-ctx.Done():
			return stop(ctx.Err())
		case <-tick.C:
			if _, e := f.metrics(); e != nil {
				return stop(e)
			}
			if f.Report.Original != "" && f.Report.Phase == "dubbing" && time.Now().After(nextAvailability) {
				if e := f.checkOriginalRange(unit); e != nil {
					return stop(e)
				}
				nextAvailability = time.Now().Add(30 * time.Second)
			}
		}
	}
}
func (f *freshCampaign) request(ctx context.Context, method, path string, payload any) (*http.Response, error) {
	var body io.Reader
	if payload != nil {
		raw, e := json.Marshal(payload)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(raw)
	}
	req, e := http.NewRequestWithContext(ctx, method, f.Origin+path, body)
	if e != nil {
		return nil, e
	}
	req.AddCookie(&http.Cookie{Name: "tarjama_session", Value: f.Cookie})
	req.Header.Set("Origin", f.Origin)
	req.Header.Set("X-CSRF-Token", f.CSRF)
	req.Header.Set("Content-Type", "application/json")
	return f.HTTP.Do(req)
}
func (f *freshCampaign) api(ctx context.Context, method, path string, payload, out any) error {
	res, e := f.request(ctx, method, path, payload)
	if e != nil {
		return errors.New("fresh_api_transport")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return freshHTTPError(res.StatusCode)
	}
	if out != nil {
		if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out) != nil {
			return errors.New("fresh_api_response")
		}
	}
	return nil
}
func (f *freshCampaign) project(ctx context.Context) (Project, []Job, error) {
	var out struct {
		Project Project `json:"project"`
		Jobs    []Job   `json:"jobs"`
	}
	e := f.api(ctx, "GET", "/api/projects/"+f.Report.Project, nil, &out)
	if e != nil {
		return out.Project, nil, e
	}
	for _, j := range out.Jobs {
		if j.State == "failed" || j.State == "cancelled" || j.State == "expired" {
			return out.Project, out.Jobs, errors.New("fresh_ordinary_job_failed")
		}
	}
	return out.Project, out.Jobs, nil
}
func (f *freshCampaign) tickProgress(ctx context.Context) error {
	if f.Budget != nil && f.Budget.snapshot()["limit_reached"] == true {
		return errors.New("fresh_provider_budget")
	}
	if f.Report.Calls > 4096 {
		return errors.New("fresh_worker_call_budget")
	}
	var retries, contexts int
	if e := f.S.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_memory_retries)+(SELECT COALESCE(sum(attempts),0) FROM jobs),(SELECT count(*) FROM dubbing_context_failures)`).Scan(&retries, &contexts); e != nil {
		return e
	}
	f.Report.RetryCount = retries
	if retries > 24 || contexts > 256 {
		return errors.New("fresh_retry_budget")
	}
	var signature string
	if e := f.S.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM job_chunks)::text||':'||(SELECT count(*) FROM dubbing_units)::text||':'||(SELECT COALESCE(string_agg(state,',' ORDER BY id),'') FROM jobs)||':'||(SELECT COALESCE(string_agg(state,',' ORDER BY id),'') FROM dubbing_jobs)`).Scan(&signature); e != nil {
		return e
	}
	if signature != f.lastSignature {
		f.lastSignature = signature
		f.lastProgress = time.Now()
	}
	if time.Since(f.lastProgress) > 30*time.Minute && f.Report.Phase != "dubbing" {
		return errors.New("fresh_no_progress_timeout")
	}
	return f.save()
}
func freshReview(p Project, french bool) error {
	if p.Duration < 3300000 || p.Duration > 3900000 || p.Width <= 0 || p.Height <= 0 || p.Width > 1920 || p.Height > 1080 || !currentMediaIdentity(p) || len(p.Segments) == 0 || len(p.Segments) > 4000 || ValidateSegments(p.Segments) != nil {
		return errors.New("fresh_source_or_transcript_contract")
	}
	total := 0
	for _, s := range p.Segments {
		if strings.TrimSpace(s.Arabic) == "" || french && strings.TrimSpace(s.French) == "" {
			return errors.New("fresh_empty_text")
		}
		total += len(s.Arabic) + len(s.French)
	}
	if total > 400000 {
		return errors.New("fresh_text_length_budget")
	}
	if french {
		parts, e := dubbingParagraphs(p.Segments)
		if e != nil || len(parts) == 0 || len(parts) > 250 {
			return errors.New("fresh_paragraph_budget")
		}
	}
	return nil
}
func (f *freshCampaign) textEvidence(p Project) {
	var ar, fr strings.Builder
	for _, s := range p.Segments {
		ar.WriteString(s.Arabic)
		ar.WriteByte('\n')
		fr.WriteString(s.French)
		fr.WriteByte('\n')
	}
	f.Report.SourceMS, f.Report.Segments = p.Duration, len(p.Segments)
	f.Report.TextSHA = map[string]string{"arabic": shaHex([]byte(ar.String())), "french": shaHex([]byte(fr.String()))}
}
func (f *freshCampaign) checkOriginalRange(ctx context.Context) error {
	req, e := http.NewRequestWithContext(ctx, "GET", f.Origin+"/api/projects/"+f.Report.Project+"/exports/"+f.Report.Original, nil)
	if e != nil {
		return e
	}
	req.AddCookie(&http.Cookie{Name: "tarjama_session", Value: f.Cookie})
	req.Header.Set("Range", "bytes=0-65535")
	res, e := f.HTTP.Do(req)
	if e != nil {
		return errors.New("fresh_first_export_unavailable")
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 65537))
	if e != nil || res.StatusCode != 206 || len(raw) != 65536 {
		return errors.New("fresh_first_export_range")
	}
	sha := shaHex(raw)
	if f.firstPrefixSHA != "" && sha != f.firstPrefixSHA {
		return errors.New("fresh_first_export_changed")
	}
	f.firstPrefixSHA = sha
	f.Report.RangeChecks++
	return nil
}
func (f *freshCampaign) streamArtifact(ctx context.Context, path string, want freshArtifact) error {
	res, e := f.request(ctx, "GET", path, nil)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return freshHTTPError(res.StatusCode)
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(res.Body, want.Size+1))
	if e != nil || n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA {
		return errors.New("fresh_api_download_hash")
	}
	return nil
}
func (f *freshCampaign) run(ctx context.Context, w *Worker) error {
	if e := f.setInputReport(); e != nil {
		return e
	}
	kind := f.Report.InputKind
	f.Report.Phase = "create_from_" + kind
	if e := f.save(); e != nil {
		return e
	}
	var input *os.File
	if kind == "upload" {
		var e error
		input, e = freshOpenUpload(ctx)
		if e != nil {
			return e
		}
		defer input.Close()
	}
	payload := map[string]any{"title": "Qualification fraîche Sirat " + f.C.RunID}
	if kind == "url" {
		payload["url"] = freshURL
	}
	var p Project
	if e := f.api(ctx, "POST", "/api/projects", payload, &p); e != nil {
		return e
	}
	f.Report.Project = p.ID
	if kind == "upload" {
		f.Report.Phase = "upload_source"
		if e := f.save(); e != nil {
			return e
		}
		if e := f.monitored(ctx, "regular", func(c context.Context) error { return f.uploadInput(c, input, freshUploadSize, freshUploadSHA) }); e != nil {
			return e
		}
	}
	// No fixture text, edits, seed jobs or Store.Mutate: every business transition
	// below is the real API, every processing turn is the production worker.
	for _, target := range []string{"arabic", "review"} {
		f.Report.Phase = "ordinary_" + target
		for {
			var e error
			p, _, e = f.project(ctx)
			if e != nil {
				return e
			}
			if p.Stage == target {
				break
			}
			f.Report.Calls++
			if e = f.monitored(ctx, "regular", func(c context.Context) error {
				if scoped, ok := w.Media.(*freshMedia); ok {
					if native, ok := scoped.Native.(*IsolatedMedia); ok {
						if e := native.Reconcile(c); e != nil {
							return e
						}
					}
				}
				_, e := w.Once(c)
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				return e
			}); e != nil {
				return e
			}
			if e = f.tickProgress(ctx); e != nil {
				return e
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		french := target == "review"
		if e := freshReview(p, french); e != nil {
			return e
		}
		f.textEvidence(p)
		stage := "arabic"
		if french {
			stage = "review"
		}
		if e := f.event("scenario_review_approval", map[string]any{"stage": stage, "version": p.Version, "human_review": false, "structural_validation": true}); e != nil {
			return e
		}
		if e := f.api(ctx, "POST", "/api/projects/"+p.ID+"/advance", map[string]any{"version": p.Version, "stage": stage}, &p); e != nil {
			return e
		}
	}
	if e := f.api(ctx, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": p.Version, "track": "fr", "quality": "high", "dub": true}, &p); e != nil {
		return e
	}
	f.Report.Phase = "first_export"
	for {
		_, jobs, e := f.project(ctx)
		if e != nil {
			return e
		}
		done := false
		for _, j := range jobs {
			if j.Kind == "export_fr_high" {
				f.Report.Original = j.ID
				done = j.State == "succeeded"
			}
		}
		if done {
			break
		}
		f.Report.Calls++
		if e = f.monitored(ctx, "regular", func(c context.Context) error {
			if scoped, ok := w.Media.(*freshMedia); ok {
				if native, ok := scoped.Native.(*IsolatedMedia); ok {
					if e := native.Reconcile(c); e != nil {
						return e
					}
				}
			}
			_, e := w.Once(c)
			if errors.Is(e, pgx.ErrNoRows) {
				return nil
			}
			return e
		}); e != nil {
			return e
		}
		if e = f.tickProgress(ctx); e != nil {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	firstPath := storagePath(f.Config.Storage, f.Report.Original+".mp4")
	if e := f.monitored(ctx, "verify", func(c context.Context) error {
		a, e := freshExpectedMedia(firstPath, p.Duration, p.Width, p.Height)
		if e == nil {
			f.Report.Artifacts["original_subtitled"] = a
			e = f.streamArtifact(c, "/api/projects/"+p.ID+"/exports/"+f.Report.Original, a)
		}
		return e
	}); e != nil {
		return e
	}
	if e := f.checkOriginalRange(ctx); e != nil {
		return e
	}
	f.Report.Phase = "dubbing"
	speechParts, err := dubbingParagraphs(p.Segments)
	if err != nil {
		return err
	}
	var spoken strings.Builder
	for _, part := range speechParts {
		spoken.WriteString(part.Text)
		spoken.WriteByte('\n')
		if part.SpeechPolicy != "" {
			f.Report.SpeechParagraphs++
		}
	}
	f.Report.SpeechSHA = shaHex([]byte(spoken.String()))
	for {
		var jobs []DubbingJob
		if e := f.api(ctx, "GET", "/api/projects/"+p.ID+"/doublages", nil, &jobs); e != nil {
			return e
		}
		if len(jobs) != 1 {
			return errors.New("fresh_dubbing_job_count")
		}
		j := jobs[0]
		f.Report.Dub, f.Report.Units = j.ID, j.Completed
		if j.State == "failed" || j.State == "cancelled" || j.State == "expired" {
			return errors.New("fresh_dubbing_failed")
		}
		if j.State == "succeeded" {
			break
		}
		phase := "voice"
		parts, _ := dubbingParagraphs(p.Segments)
		if j.Completed == len(parts)*2 {
			phase = "assembly"
		}
		f.Report.Calls++
		e := f.monitored(ctx, phase, func(c context.Context) error {
			worker, e := NewDubbingWorkerCandidate(f.S, f.Runtime)
			if e != nil {
				return e
			}
			defer worker.Broker.HTTP.CloseIdleConnections()
			_, e = worker.Once(c)
			if errors.Is(e, errDubbingAckPending) || errors.Is(e, errIsolatedAdmissionWait) {
				return nil
			}
			var pe *ProviderError
			if errors.As(e, &pe) && pe.Temporary {
				return nil
			}
			return e
		})
		if e != nil {
			return e
		}
		if e = f.checkOriginalRange(ctx); e != nil {
			return e
		}
		if e = f.tickProgress(ctx); e != nil {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	f.Report.Phase = "verify_second_export"
	var remote string
	var outputMS int64
	if e := f.S.DB.QueryRow(ctx, `SELECT remote_job_id,output_ms FROM dubbing_publications WHERE dubbing_job_id=$1 AND state='committed'`, f.Report.Dub).Scan(&remote, &outputMS); e != nil {
		return e
	}
	f.RemoteRender = remote
	if !pinIDPattern.MatchString(remote) {
		return errors.New("fresh_delivery_identity")
	}
	if e := f.monitored(ctx, "verify", func(c context.Context) error {
		a, e := freshExpectedMedia(filepath.Join(f.Runtime.QuarantineRoot, remote+".mp4"), outputMS, p.Width, p.Height)
		if e == nil {
			f.Report.Artifacts["french_dubbed"] = a
			e = f.streamArtifact(c, "/api/projects/"+p.ID+"/doublages/"+f.Report.Dub, a)
		}
		return e
	}); e != nil {
		return e
	}
	// Recheck the COMPLETE first MP4 after the second publication, without a copy.
	if e := f.streamArtifact(ctx, "/api/projects/"+p.ID+"/exports/"+f.Report.Original, f.Report.Artifacts["original_subtitled"]); e != nil {
		return e
	}
	// Complete ordinary ACK/retirement reconciliation after publication too.
	// A lost final ACK must not be mistaken for an entirely finished campaign.
	f.Report.Phase = "ordinary_final_reconciliation"
	for attempt := 0; attempt < 24; attempt++ {
		if e := f.monitored(ctx, "verify", func(c context.Context) error {
			worker, e := NewDubbingWorkerCandidate(f.S, f.Runtime)
			if e != nil {
				return e
			}
			defer worker.Broker.HTTP.CloseIdleConnections()
			worked, e := worker.Once(c)
			if worked {
				return errors.New("fresh_unexpected_post_publication_work")
			}
			return e
		}); e != nil {
			return e
		}
		var pending int
		if e := f.S.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_publications WHERE dubbing_job_id=$1 AND NOT acknowledged)+(SELECT count(*) FROM source_pin_operations WHERE job_id=$1 AND state NOT IN ('retired','aborted'))`, f.Report.Dub).Scan(&pending); e != nil {
			return e
		}
		if pending == 0 {
			return f.tickProgress(ctx)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return errors.New("fresh_final_reconciliation_timeout")
}

// Fixed, private R2 endpoint only. This is not a configurable URL allowlist
// and does not change Config.JobsURL or any public media profile defaults.
const freshQualificationMediaBroker = "https://172.31.250.1:40008"

func freshQualificationRuntimeAllowed(config Config, runtime DubbingRuntimeCandidate) bool {
	return config.Mode == "test" && config.MediaEngine == "isolated-jobs" && config.JobsURL == freshQualificationMediaBroker && runtime.QwenProfile == "tarjama-tts-qwen-4cpu-v1" && runtime.AdaptiveContext && runtime.SafePinRetirement && runtime.CancelByKey && PromptVersion("translate") == "translation-v7-short-respect-marks"
}

func freshPreflight(ctx context.Context, c freshConfig, s *Store, config Config, runtime DubbingRuntimeCandidate) error {
	if !freshQualificationRuntimeAllowed(config, runtime) {
		return errors.New("fresh_runtime_contract")
	}
	if e := freshInputPreflight(ctx, c); e != nil {
		return e
	}
	if os.Getenv("QUALIFICATION_NAMESPACE") != "tts-fresh-"+c.RunID[:8] {
		return errors.New("fresh_namespace")
	}
	var db, sc string
	var count int
	if e := s.DB.QueryRow(ctx, `SELECT current_database(),current_schema(),(SELECT count(*) FROM users)+(SELECT count(*) FROM projects)+(SELECT count(*) FROM jobs)+(SELECT count(*) FROM job_chunks)+(SELECT count(*) FROM dubbing_jobs)+(SELECT count(*) FROM dubbing_units)+(SELECT count(*) FROM media_operations)+(SELECT count(*) FROM source_pin_operations)`).Scan(&db, &sc, &count); e != nil || db != "qualification" || sc != "test_"+c.RunID || count != 0 {
		return errors.New("fresh_database_not_empty")
	}
	if config.ReferenceCorpus == "" {
		return errors.New("fresh_reference_corpus_missing")
	}
	if _, e := references.Load(config.ReferenceCorpus); e != nil {
		return errors.New("fresh_reference_corpus")
	}
	if s.Ready(ctx) != nil {
		return errors.New("fresh_migrations_pending")
	}
	for _, root := range []string{config.Storage, runtime.CheckpointRoot, runtime.SourceRoot, runtime.ComposeRoot, runtime.VADRoot, runtime.RenderInputRoot, runtime.ContextRoot} {
		if e := freshEmpty(root); e != nil {
			return e
		}
	}
	var quota struct {
		Broker               string `json:"broker"`
		Profile              string `json:"export_profile"`
		Bytes                int64  `json:"export_output_bytes"`
		PrivateLibrary       string `json:"private_library"`
		PublicLibraryMounted bool   `json:"public_library_mounted"`
		Approved             bool   `json:"admin_reviewed"`
	}
	raw, e := freshRead(c.QuotaReceiptFile, 8192, true)
	if e != nil {
		return e
	}
	if json.Unmarshal(raw, &quota) != nil || !quota.Approved || quota.PublicLibraryMounted || quota.Broker != config.JobsURL || quota.Profile != "tarjama-export-v1" || quota.Bytes < MaxMediaBytes || quota.PrivateLibrary != config.Storage {
		return errors.New("fresh_media_quota_or_library_unqualified")
	}
	if _, e = freshReadMetrics(c.MetricsFile); e != nil {
		return e
	}
	client, e := NewIsolatedClient(config.JobsURL, config.JobsToken, config.JobsCA)
	if e != nil {
		return e
	}
	client.HTTP.CloseIdleConnections()
	worker, e := NewDubbingWorkerCandidate(s, runtime)
	if e != nil {
		return e
	}
	worker.Broker.HTTP.CloseIdleConnections()
	return nil
}

// FreshPipelineQualificationCommand is a closed, single-campaign native entry
// point. It deliberately cannot resume/repair an existing campaign.
func FreshPipelineQualificationCommand(ctx context.Context, args []string) error {
	if len(args) == 5 && args[0] == "attest" && args[1] == "--config-file" && args[3] == "--verification-file" && os.Getenv("APP_MODE") == "test" {
		return freshAttest(args[2], args[4])
	}

	if len(args) != 3 || (args[0] != "preflight" && args[0] != "run" && args[0] != "finalize") || args[1] != "--config-file" || os.Getenv("APP_MODE") != "test" {
		return errors.New("fresh_command_contract")
	}
	cfg, e := freshLoad(args[2])
	if e != nil {
		return e
	}
	if args[0] == "finalize" {
		raw, e := freshRead(filepath.Join(cfg.Journal, "report.json"), 1<<20, true)
		if e != nil {
			return e
		}
		var r freshReport
		if json.Unmarshal(raw, &r) != nil || r.RunID != cfg.RunID {
			return errors.New("fresh_report_identity")
		}
		if r.Status == "running" || r.Status == "ready_for_external_verification" {
			now := time.Now().UTC()
			r.Status, r.Failure, r.Finished = "failed", "fresh_process_interrupted", &now
			if e = freshAtomic(filepath.Join(cfg.Journal, "report.json"), r); e != nil {
				return e
			}
			return writeFreshMarkdown(filepath.Join(cfg.Journal, "report.md"), "# Qualification interrompue\n\nÉCHEC : arrêt du processus natif sans résultat terminal. Aucun succès ni reprise automatique supposé. Voir report.json et preuves privées.\n")
		}
		return nil
	}
	// No secret fallback through environment values; mounted copies are required.
	for _, name := range []string{"DATABASE_URL", "ENCRYPTION_KEY", "GROQ_API_KEY", "OPENROUTER_API_KEY", "VPS_JOBS_TOKEN"} {
		if os.Getenv(name) != "" {
			return errors.New("fresh_secret_environment_forbidden")
		}
		if _, e = freshRead(os.Getenv(name+"_FILE"), 65536, true); e != nil {
			return e
		}
	}
	config, e := LoadWorkerConfig()
	if e != nil {
		return errors.New("fresh_application_config")
	}
	runtime, e := LoadDubbingRuntimeCandidate()
	if e != nil {
		return errors.New("fresh_dubbing_config")
	}
	for _, p := range []string{runtime.TokenFile, runtime.KeyFile} {
		if _, e = freshRead(p, 65536, true); e != nil {
			return e
		}
	}
	startup, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	s, e := OpenWhenReady(startup, config.DB)
	if e != nil {
		return errors.New("fresh_database_unavailable")
	}
	defer s.DB.Close()
	// A session-level advisory lock prevents concurrent copies even when the
	// native service was accidentally launched twice with different journals.
	conn, e := s.DB.Acquire(ctx)
	if e != nil {
		return e
	}
	defer conn.Release()
	var locked bool
	if e = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(68141114)`).Scan(&locked); e != nil || !locked {
		return errors.New("fresh_campaign_already_running")
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock(68141114)`)
	if e = freshPreflight(ctx, cfg, s, config, runtime); e != nil {
		return e
	}
	if args[0] == "preflight" {
		fmt.Println("PASS_FRESH_NATIVE_PREFLIGHT_NO_JOB")
		return nil
	}
	if e = freshEmpty(cfg.Journal); e != nil {
		return e
	}
	deadline := time.Now().Add(time.Duration(cfg.WallSeconds) * time.Second)
	bounded, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	events, e := os.OpenFile(filepath.Join(cfg.Journal, "events.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer events.Close()
	privateDir := filepath.Join(cfg.Journal, "private")
	if e = os.Mkdir(privateDir, 0700); e != nil {
		return e
	}
	privateLog, e := os.OpenFile(filepath.Join(privateDir, "native.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer privateLog.Close()
	redact := freshRedactor(config, runtime)
	oldLog := log.Writer()
	log.SetOutput(freshPrivateLog{Public: events, Private: privateLog, Redact: redact})
	defer log.SetOutput(oldLog)
	budget := &freshBudget{Next: http.DefaultTransport.(*http.Transport).Clone()}
	budget.Save = func() error {
		return freshAtomic(filepath.Join(cfg.Journal, "external-reservations.json"), map[string]any{"openrouter_http_calls": budget.TextCalls, "groq_http_calls": budget.GroqCalls, "request_bytes": budget.TextBytes, "audio_seconds": budget.AudioSeconds, "limit_reached": budget.Failed})
	}
	prompt, _ := prompts.ReadFile("prompts/translate.txt")
	f := &freshCampaign{C: cfg, Config: config, Runtime: runtime, S: s, Budget: budget, Events: events, HTTP: &http.Client{Timeout: 10 * time.Minute}, lastProgress: time.Now(), Report: freshReport{Version: 1, RunID: cfg.RunID, Status: "running", Phase: "bootstrap", Started: time.Now().UTC(), Deadline: deadline, TranslationPrompt: PromptVersion("translate"), TranslationSHA: shaHex(prompt), MediaBroker: freshQualificationMediaBroker, SpeechPolicy: respectSpeechPolicy, VoiceAdmissionMemory: freshVoiceAdmissionMemory, Artifacts: map[string]freshArtifact{}, Bypasses: []string{"synthetic identity/session through native Store.User/Auth.session; no OIDC/login", "loopback HTTP API in native process; no proxy/browser/UI", "scenario explicitly validates Arabic/French structurally; no human linguistic review", "production Worker.Once and DubbingWorker.Once scheduled serially inside native runner; not independent worker processes", "technical decode/hash/availability; no human listening or religious-text judgement"}}}
	if e = f.setInputReport(); e != nil {
		return e
	}
	if f.Report.InputKind == "upload" {
		f.Report.Bypasses = append(f.Report.Bypasses, "YouTube URL download not exercised: fixed read-only preloaded media through ordinary API upload")
	}
	if e = f.save(); e != nil {
		return e
	}
	defer func() { now := time.Now().UTC(); f.Report.Finished = &now; _ = f.save() }()
	e = f.execute(bounded)
	now := time.Now().UTC()
	f.Report.Finished = &now
	if e != nil {
		f.Report.Status, f.Report.Failure = "failed", freshErrorCategory(e)
		if _, statErr := os.Stat(filepath.Join(cfg.Journal, "private", "failure.json")); statErr != nil {
			f.captureFailure(e)
		}
		_ = f.event("campaign_failed", map[string]any{"category": f.Report.Failure})
		_ = f.save()
		return errors.New(f.Report.Failure)
	}
	f.Report.Status, f.Report.Phase = "ready_for_external_verification", "awaiting_external_decode"
	if e = freshAtomic(filepath.Join(cfg.Journal, "verification-request.json"), map[string]any{"version": 1, "run_id": cfg.RunID, "original_name": f.Report.Original + ".mp4", "dubbed_name": f.RemoteRender + ".mp4", "artifacts": f.Report.Artifacts}); e != nil {
		return e
	}
	if e = f.save(); e != nil {
		return e
	}
	fmt.Println("READY_FOR_EXTERNAL_VERIFICATION")
	return nil
}
func (f *freshCampaign) execute(ctx context.Context) error {
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return errors.New("fresh_api_listen")
	}
	defer listener.Close()
	f.Origin = "http://" + listener.Addr().String()
	f.Config.Origin = f.Origin
	f.Config.DubbingQualification, f.Config.DubbingDirectCandidate = true, true
	f.Config.DubbingQuarantine = f.Runtime.QuarantineRoot
	auth, e := NewAuth(ctx, f.S, Config{Mode: "test", Origin: f.Origin})
	if e != nil {
		return e
	}
	user, e := f.S.User(ctx, "urn:tarjama:private-fresh", f.C.RunID)
	if e != nil {
		return e
	}
	f.Owner = user
	writer := &freshCookieWriter{HeaderMap: make(http.Header)}
	req, _ := http.NewRequestWithContext(ctx, "GET", f.Origin, nil)
	if e = auth.session(writer, req, user); e != nil {
		return e
	}
	res := &http.Response{Header: writer.Header()}
	cookies := res.Cookies()
	if len(cookies) != 1 {
		return errors.New("fresh_session_bootstrap")
	}
	f.Cookie = cookies[0].Value
	api := &API{Store: f.S, Config: f.Config, Auth: auth}
	server := HTTPServer(listener.Addr().String(), api.Routes())
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer server.Close()
	var session struct {
		ID   string `json:"id"`
		CSRF string `json:"csrf"`
	}
	if e = f.api(ctx, "GET", "/api/session", nil, &session); e != nil || session.ID != user {
		return errors.New("fresh_session_auth")
	}
	f.CSRF = session.CSRF
	providers := NewProviders()
	providers.Client = &http.Client{Transport: f.Budget, Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if f.Config.ReferenceCorpus != "" {
		corpus, e := references.Load(f.Config.ReferenceCorpus)
		if e != nil {
			return errors.New("fresh_reference_corpus")
		}
		providers.References = corpus
	}
	mediaClient, e := NewIsolatedClient(f.Config.JobsURL, f.Config.JobsToken, f.Config.JobsCA)
	if e != nil {
		return e
	}
	defer mediaClient.HTTP.CloseIdleConnections()
	durations := map[string]float64{}
	media := &freshMedia{Native: &IsolatedMedia{Store: f.S, Client: mediaClient, Storage: f.Config.Storage, Unit: -1}, Durations: durations}
	worker := &Worker{Store: f.S, Config: f.Config, Providers: &freshProviders{Native: providers, AudioSeconds: durations}, Media: media}
	e = f.run(ctx, worker)
	if e != nil {
		f.captureFailure(e)
		f.cancelActive()
	}
	return e
}
