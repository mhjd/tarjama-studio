package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFreshUploadClosedConfigurationAndURLDefault(t *testing.T) {
	t.Setenv("APP_MODE", "test")
	c := freshConfig{Version: 1, RunID: id(), Journal: t.TempDir(), WallSeconds: 86400, WaitSeconds: 30, RegularReserve: 5 * freshGiB, VoiceReserve: 2 * freshGiB, AssemblyReserve: 3 * freshGiB}
	path := filepath.Join(t.TempDir(), "config.json")
	for _, kind := range []string{"", "url", "upload", "file", "/tmp/other.mp4"} {
		t.Run("kind="+kind, func(t *testing.T) {
			c.InputKind = kind
			if err := freshAtomic(path, c); err != nil {
				t.Fatal(err)
			}
			_, err := freshLoad(path)
			if (err != nil) != (kind == "file" || kind == "/tmp/other.mp4") {
				t.Fatal(err)
			}
		})
	}
	c.InputKind = "upload"
	freshAtomic(path, c)
	for _, mode := range []string{"production", "development", ""} {
		t.Setenv("APP_MODE", mode)
		if _, err := freshLoad(path); err == nil {
			t.Fatal("upload accepted outside test", mode)
		}
	}
	t.Setenv("APP_MODE", "test")
	raw, _ := json.Marshal(c)
	var doc map[string]any
	json.Unmarshal(raw, &doc)
	for _, key := range []string{"input_path", "upload_sha256", "upload_url"} {
		doc[key] = "unreviewed"
		freshAtomic(path, doc)
		if _, err := freshLoad(path); err == nil {
			t.Fatal("arbitrary source config accepted", key)
		}
		delete(doc, key)
	}
	if kind, err := freshInputKind(freshConfig{}); err != nil || kind != "url" {
		t.Fatal("URL default changed", err)
	}
}

func TestFreshUploadSHAAndSizeBeforeAnyRequest(t *testing.T) {
	raw := []byte("synthetic upload bytes only")
	for _, tc := range []struct {
		name string
		data []byte
		sha  string
		size int64
		bad  bool
	}{
		{"valid", raw, shaHex(raw), int64(len(raw)), false},
		{"wrong hash", raw, strings.Repeat("0", 64), int64(len(raw)), true},
		{"short", raw[:len(raw)-1], shaHex(raw), int64(len(raw)), true},
		{"long", append(append([]byte{}, raw...), 1), shaHex(raw), int64(len(raw)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := freshMatchInput(context.Background(), bytes.NewReader(tc.data), tc.size, tc.sha)
			if (err != nil) != tc.bad {
				t.Fatal(err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if freshMatchInput(ctx, bytes.NewReader(raw), int64(len(raw)), shaHex(raw)) == nil {
		t.Fatal("cancelled hash accepted")
	}
}

func TestFreshUploadPreflightBranchFailsBeforeDatabaseOrProvider(t *testing.T) {
	t.Setenv("APP_MODE", "test")
	if err := freshInputPreflight(context.Background(), freshConfig{}); err != nil {
		t.Fatal("URL preflight touched absent upload", err)
	}
	config := Config{Mode: "test", MediaEngine: "isolated-jobs", JobsURL: freshQualificationMediaBroker}
	runtime := DubbingRuntimeCandidate{QwenProfile: "tarjama-tts-qwen-4cpu-v1", AdaptiveContext: true, SafePinRetirement: true, CancelByKey: true}
	if _, err := os.Lstat(freshUploadPath); !os.IsNotExist(err) {
		t.Skip("fixed live source must not be touched by this negative unit test")
	}
	if err := freshPreflight(context.Background(), freshConfig{InputKind: "upload"}, nil, config, runtime); err == nil || err.Error() != "fresh_upload_file_unavailable" {
		t.Fatal("missing upload did not stop preflight before DB", err)
	}
	config.Mode = "production"
	if err := freshPreflight(context.Background(), freshConfig{InputKind: "upload"}, nil, config, runtime); err == nil || err.Error() != "fresh_runtime_contract" {
		t.Fatal("production accepted", err)
	}
}

func TestFreshUploadReportAndAttestationDoNotClaimYouTube(t *testing.T) {
	t.Setenv("APP_MODE", "test")
	f := &freshCampaign{C: freshConfig{InputKind: "upload"}}
	if err := f.setInputReport(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(f.Report)
	if f.Report.InputKind != "upload" || f.Report.QualificationURLDownload || !bytes.Contains(raw, []byte(`"qualification_url_download":false`)) || f.Report.InputMedia == nil || f.Report.InputMedia.SHA256 != freshUploadSHA || f.Report.InputMedia.Size != freshUploadSize || !strings.Contains(freshInputSummary(f.Report), "NON qualifié") {
		t.Fatal("misleading input provenance")
	}
	if err := freshAttestedInput(f.C, &f.Report); err != nil {
		t.Fatal(err)
	}
	bad := f.Report
	bad.QualificationURLDownload = true
	if freshAttestedInput(f.C, &bad) == nil {
		t.Fatal("upload attested as URL download")
	}
	bad = f.Report
	wrong := *bad.InputMedia
	wrong.SHA256 = strings.Repeat("0", 64)
	bad.InputMedia = &wrong
	if freshAttestedInput(f.C, &bad) == nil {
		t.Fatal("wrong source attested")
	}
	if freshAttestedInput(freshConfig{}, &f.Report) == nil {
		t.Fatal("upload report with URL config accepted")
	}
	wrongURL := freshReport{InputKind: "url", QualificationURLDownload: false}
	if freshAttestedInput(freshConfig{}, &wrongURL) == nil {
		t.Fatal("modern URL report without URL qualification accepted")
	}
	legacy := freshReport{}
	if freshAttestedInput(freshConfig{}, &legacy) != nil || legacy.InputKind != "url" || !legacy.QualificationURLDownload {
		t.Fatal("legacy URL report changed")
	}
}

func TestFreshUploadUsesRealAuthenticatedAPIAndPrepareJob(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	c := Config{Mode: "test", Storage: t.TempDir()}
	auth, err := NewAuth(ctx, s, c)
	if err != nil {
		t.Fatal(err)
	}
	api := &API{Store: s, Config: c, Auth: auth}
	server := httptest.NewServer(api.Routes())
	defer server.Close()
	auth.Config.Origin = server.URL
	owner, err := s.User(ctx, "urn:qualification:fresh", id())
	if err != nil {
		t.Fatal(err)
	}
	cookie, csrf := sessionFor(t, s, owner)
	f := &freshCampaign{Config: c, S: s, Owner: owner, HTTP: server.Client(), Origin: server.URL, Cookie: cookie, CSRF: csrf}
	var p Project
	if err = f.api(ctx, "POST", "/api/projects", map[string]any{"title": "Private synthetic upload only"}, &p); err != nil {
		t.Fatal(err)
	}
	f.Report.Project = p.ID
	raw := []byte("ordinary synthetic API upload content")
	f.CSRF = "invalid"
	if err = f.uploadInput(ctx, bytes.NewReader(raw), int64(len(raw)), shaHex(raw)); err == nil {
		t.Fatal("CSRF bypass")
	}
	f.CSRF = csrf
	if err = f.uploadInput(ctx, bytes.NewReader(raw), int64(len(raw)), shaHex(raw)); err != nil {
		t.Fatal(err)
	}
	p, err = s.Get(ctx, owner, p.ID)
	if err != nil || p.URL != "" || p.Stage != "preparing" || p.SourceSHA256 != shaHex(raw) {
		t.Fatal("ordinary upload publication differs", err)
	}
	jobs, err := s.Jobs(ctx, owner, p.ID)
	if err != nil || len(jobs) != 1 || jobs[0].Kind != "prepare" || jobs[0].State != "queued" {
		t.Fatal("expected ordinary prepare, not download", jobs, err)
	}
	other, err := s.User(ctx, "urn:qualification:fresh", id())
	if err != nil {
		t.Fatal(err)
	}
	otherCookie, otherCSRF := sessionFor(t, s, other)
	stranger := *f
	stranger.Cookie = otherCookie
	stranger.CSRF = otherCSRF
	if err = stranger.uploadInput(ctx, bytes.NewReader(raw), int64(len(raw)), shaHex(raw)); err == nil {
		t.Fatal("owner isolation bypass")
	}
	worker := &Worker{Store: s, Config: c, Media: freshTestMedia{}, Providers: freshTestProviders{}}
	if _, err = worker.Once(ctx); err != nil {
		t.Fatal(err)
	}
	p, err = s.Get(ctx, owner, p.ID)
	if err != nil || p.Stage != "transcribing" {
		t.Fatal("ordinary prepare worker not used", p.Stage, err)
	}
}

func TestFreshUploadChecksAPISourceHash(t *testing.T) {
	f := &freshCampaign{Origin: "http://127.0.0.1", Report: freshReport{Project: "project"}, HTTP: &http.Client{Transport: freshRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "PUT" || r.URL.Path != "/api/projects/project/media" || r.ContentLength != 16 || r.Header.Get("Content-Type") != "video/mp4" {
			t.Fatal("wrong upload request")
		}
		io.Copy(io.Discard, r.Body)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"project","stage":"preparing","source_sha256":"wrong"}`))}, nil
	})}}
	if err := f.uploadInput(context.Background(), strings.NewReader("0123456789abcdef"), 16, freshUploadSHA); err == nil {
		t.Fatal("unmatched server hash accepted")
	}
}
