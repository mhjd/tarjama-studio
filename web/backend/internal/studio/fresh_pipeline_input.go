package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"syscall"
)

const freshUploadPath = "/preloaded/sirat-source.mp4"
const freshUploadSize int64 = 315186658
const freshUploadSHA = "81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"

type freshInputMedia struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func freshInputKind(c freshConfig) (string, error) {
	switch c.InputKind {
	case "", "url":
		return "url", nil
	case "upload":
		if os.Getenv("APP_MODE") != "test" {
			return "", errors.New("fresh_upload_requires_test")
		}
		return "upload", nil
	default:
		return "", errors.New("fresh_input_kind")
	}
}

func freshMatchInput(ctx context.Context, r io.Reader, size int64, sha string) error {
	h := sha256.New()
	var n int64
	limited := io.LimitReader(r, size+1)
	buf := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		read, err := limited.Read(buf)
		n += int64(read)
		h.Write(buf[:read])
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("fresh_upload_read")
		}
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != sha {
		return errors.New("fresh_upload_identity")
	}
	return nil
}

func freshOpenUpload(ctx context.Context) (*os.File, error) {
	f, err := os.OpenFile(freshUploadPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.New("fresh_upload_file_unavailable")
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != freshUploadSize || !dubbingReadOnlyMount(freshUploadPath) {
		return nil, errors.New("fresh_upload_requires_readonly_exact_file")
	}
	if err = freshMatchInput(ctx, f, freshUploadSize, freshUploadSHA); err != nil {
		return nil, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.New("fresh_upload_seek")
	}
	ok = true
	return f, nil
}

func freshInputPreflight(ctx context.Context, c freshConfig) error {
	kind, err := freshInputKind(c)
	if err != nil {
		return err
	}
	if kind == "url" {
		return nil
	}
	f, err := freshOpenUpload(ctx)
	if err != nil {
		return err
	}
	return f.Close()
}

func (f *freshCampaign) setInputReport() error {
	kind, err := freshInputKind(f.C)
	if err != nil {
		return err
	}
	f.Report.InputKind = kind
	f.Report.QualificationURLDownload = kind == "url"
	f.Report.InputMedia = nil
	if kind == "upload" {
		f.Report.InputMedia = &freshInputMedia{Path: freshUploadPath, Size: freshUploadSize, SHA256: freshUploadSHA}
	}
	return nil
}

func freshInputSummary(r freshReport) string {
	if r.InputKind == "upload" {
		return "Upload privé via API (téléchargement YouTube NON qualifié)"
	}
	return "URL YouTube"
}

// The same ordinary authenticated API as the browser; no pre-seeded media/job.
// The caller holds the descriptor verified by freshOpenUpload until completion.
func (f *freshCampaign) uploadInput(ctx context.Context, r io.Reader, size int64, wantSHA string) error {
	req, err := http.NewRequestWithContext(ctx, "PUT", f.Origin+"/api/projects/"+f.Report.Project+"/media", io.LimitReader(r, size+1))
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "video/mp4")
	req.AddCookie(&http.Cookie{Name: "tarjama_session", Value: f.Cookie})
	req.Header.Set("Origin", f.Origin)
	req.Header.Set("X-CSRF-Token", f.CSRF)
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return errors.New("fresh_upload_transport")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return freshHTTPError(resp.StatusCode)
	}
	var p Project
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p) != nil || p.ID != f.Report.Project || p.URL != "" || p.Stage != "preparing" || p.SourceSHA256 != wantSHA {
		return errors.New("fresh_upload_response_identity")
	}
	return nil
}

func freshAttestedInput(c freshConfig, report *freshReport) error {
	kind, e := freshInputKind(c)
	legacyURL := kind == "url" && report.InputKind == "" && report.InputMedia == nil
	if kind == "url" && !legacyURL && (!report.QualificationURLDownload || report.InputMedia != nil) {
		return errors.New("fresh_input_attestation_mismatch")
	}
	if e != nil || (report.InputKind != kind && !legacyURL) || (kind == "upload" && (report.QualificationURLDownload || report.InputMedia == nil || *report.InputMedia != (freshInputMedia{Path: freshUploadPath, Size: freshUploadSize, SHA256: freshUploadSHA}))) {
		return errors.New("fresh_input_attestation_mismatch")
	}
	report.InputKind, report.QualificationURLDownload = kind, kind == "url"
	return nil
}
