package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const freshGiB = int64(1 << 30)

// Owner-approved admission for one serial Qwen job. This is distinct from the
// unchanged critical host floor and the administered 4GiB Qwen cgroup cap.
const freshVoiceAdmissionMemory = 6 * freshGiB
const freshCriticalMemory = 7 * freshGiB / 2

type freshConfig struct {
	Version          int    `json:"version"`
	InputKind        string `json:"input_kind,omitempty"`
	RunID            string `json:"run_id"`
	Journal          string `json:"journal"`
	MetricsFile      string `json:"metrics_file"`
	QuotaReceiptFile string `json:"quota_receipt_file"`
	WallSeconds      int    `json:"wall_seconds"`
	WaitSeconds      int    `json:"resource_wait_seconds"`
	// Actual maximum physically overlapping broker/scratch reservations, reviewed
	// by admin. These are not output-duration/product limits.
	RegularReserve  int64 `json:"regular_reserve_bytes"`
	VoiceReserve    int64 `json:"voice_reserve_bytes"`
	AssemblyReserve int64 `json:"assembly_reserve_bytes"`
}
type freshMetrics struct {
	UTC          time.Time `json:"utc"`
	Root         int64     `json:"root_free_bytes"`
	Annex        int64     `json:"annex_free_bytes"`
	Memory       int64     `json:"mem_available_bytes"`
	DiskPressure bool      `json:"disk_pressure"`
}

func freshRead(path string, limit int64, protected bool) ([]byte, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("fresh_file_path")
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, errors.New("fresh_file_unavailable")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit || protected && (st.Mode().Perm()&0027 != 0 || st.Mode().Perm()&0111 != 0) {
		return nil, errors.New("fresh_file_permissions")
	}
	raw, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(raw)) != st.Size() {
		return nil, errors.New("fresh_file_read")
	}
	return raw, nil
}
func freshLoad(path string) (freshConfig, error) {
	var c freshConfig
	raw, e := freshRead(path, 8192, true)
	if e != nil {
		return c, e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || c.Version != 1 || !pinIDPattern.MatchString(c.RunID) || c.WallSeconds < 60 || c.WallSeconds > 86400 || c.WaitSeconds < 30 || c.WaitSeconds > 1800 || c.RegularReserve < 5*freshGiB || c.VoiceReserve < 2*freshGiB || c.AssemblyReserve < 3*freshGiB || c.RegularReserve > 20*freshGiB || c.VoiceReserve > 20*freshGiB || c.AssemblyReserve > 20*freshGiB {
		return c, errors.New("fresh_config_contract")
	}
	if _, e := freshInputKind(c); e != nil {
		return c, e
	}
	if candidateDirectory(c.Journal) != nil {
		return c, errors.New("fresh_journal")
	}
	return c, nil
}
func freshReadMetrics(path string) (freshMetrics, error) {
	var m freshMetrics
	raw, e := freshRead(path, 4096, false)
	if e != nil {
		return m, e
	}
	if json.Unmarshal(raw, &m) != nil || m.UTC.IsZero() || time.Since(m.UTC) > 10*time.Second || time.Until(m.UTC) > 2*time.Second || m.Root < 10*freshGiB || m.Annex < 10*freshGiB+freshGiB/4 || m.Memory < freshCriticalMemory || m.DiskPressure {
		return m, errors.New("fresh_resource_guard")
	}
	return m, nil
}
func freshAtomic(path string, v any) error {
	raw, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	raw = append(raw, '\n')
	f, e := os.CreateTemp(filepath.Dir(path), ".fresh-*.partial")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(raw); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(name, path); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(path))
}
func freshEmpty(root string) error {
	if candidateDirectory(root) != nil {
		return errors.New("fresh_directory")
	}
	items, e := os.ReadDir(root)
	if e != nil || len(items) != 0 {
		return errors.New("fresh_cache_not_empty")
	}
	return nil
}

type freshLimitedBuffer struct {
	bytes.Buffer
	Limit int
}

func (b *freshLimitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.Limit {
		return 0, errors.New("fresh_tool_output_limit")
	}
	return b.Buffer.Write(p)
}

type freshArtifact struct {
	Size     int64  `json:"size"`
	SHA      string `json:"sha256"`
	Duration int64  `json:"duration_ms"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Decoded  bool   `json:"fully_decoded"`
}

func freshExpectedMedia(path string, expectedMS int64, width, height int) (freshArtifact, error) {
	var a freshArtifact
	fp, e := fingerprint(path, MaxMediaBytes)
	if e != nil {
		return a, errors.New("fresh_artifact_file")
	}
	if expectedMS <= 0 || expectedMS > maxDubbingOutputMS || !validDirectGeometry(width, height) {
		return a, errors.New("fresh_artifact_expectation")
	}
	a.Size, a.SHA, a.Duration, a.Width, a.Height = fp.Size, fp.SHA256, expectedMS, width, height
	return a, nil
}
func freshHTTPError(status int) error { return fmt.Errorf("fresh_api_http_%d", status) }
func freshPhaseReserve(c freshConfig, phase string) (int64, int64) {
	switch phase {
	case "voice":
		return c.VoiceReserve, freshVoiceAdmissionMemory
	case "assembly":
		return c.AssemblyReserve, 9 * freshGiB / 2
	case "verify":
		return 0, 4 * freshGiB
	default:
		return c.RegularReserve, 9 * freshGiB / 2
	}
}
func freshErrorCategory(e error) string {
	if e == nil {
		return ""
	}
	s := e.Error()
	if strings.HasPrefix(s, "fresh_") && len(s) < 100 && !strings.ContainsAny(s, " \n\r/:") {
		return s
	}
	if errors.Is(e, context.DeadlineExceeded) {
		return "fresh_deadline"
	}
	if errors.Is(e, context.Canceled) {
		return "fresh_interrupted"
	}
	return "fresh_native_operation_failed"
}

// No bodies, CSRF/session, provider keys or subtitle text enter public logs.
type freshFilteredLog struct{ File *os.File }

func (w freshFilteredLog) Write(p []byte) (int, error) {
	raw, _ := json.Marshal(map[string]any{"utc": time.Now().UTC(), "event": "native_worker_log", "sha256": shaHex(p), "bytes": len(p)})
	_, e := w.File.Write(append(raw, '\n'))
	return len(p), e
}

// Private bootstrap uses Auth.session itself, not a replacement auth middleware.
type freshCookieWriter struct{ HeaderMap http.Header }

func (w *freshCookieWriter) Header() http.Header         { return w.HeaderMap }
func (w *freshCookieWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *freshCookieWriter) WriteHeader(int)             {}
