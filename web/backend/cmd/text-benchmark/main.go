// Standalone, opt-in quality evaluation. No database, application worker or media.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"tarjama/web/internal/references"
	"tarjama/web/internal/studio"
	"time"
)

type auditTransport struct {
	dir       string
	reasoning string
	base      http.RoundTripper
	sequence  int
}

func write(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}
func (t *auditTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.sequence++
	// Only bodies are saved; headers (API key) and transport errors never are.
	request, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errors.New("request read failed")
	}
	if t.reasoning != "" {
		var payload map[string]any
		if json.Unmarshal(request, &payload) != nil {
			return nil, errors.New("invalid evaluation request")
		}
		payload["reasoning"] = map[string]string{"effort": t.reasoning}
		request, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	r.ContentLength = int64(len(request))
	r.Body = io.NopCloser(bytes.NewReader(request))
	if err = write(filepath.Join(t.dir, fmt.Sprintf("request-%02d.json", t.sequence)), request); err != nil {
		return nil, err
	}
	response, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, errors.New("provider connection failed")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	response.Body.Close()
	if err != nil || len(raw) > 4*1024*1024 {
		return nil, errors.New("provider response unreadable or oversized")
	}
	// Errors may include account identifiers: record only status, never the body.
	if response.StatusCode == 200 {
		if err = write(filepath.Join(t.dir, fmt.Sprintf("response-%02d.raw.json", t.sequence)), raw); err != nil {
			return nil, err
		}
	}
	fmt.Printf("HTTP %d\n", response.StatusCode)
	if response.StatusCode != 200 {
		// Only public quota identifiers, never messages, dimensions or account IDs.
		var failure struct {
			Error struct {
				Details []struct {
					Violations []struct {
						ID     string `json:"quotaId"`
						Metric string `json:"quotaMetric"`
						Value  string `json:"quotaValue"`
					} `json:"violations"`
				} `json:"details"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &failure) == nil {
			for _, detail := range failure.Error.Details {
				for _, violation := range detail.Violations {
					if len(violation.ID) < 180 && len(violation.Metric) < 180 {
						encoded, _ := json.Marshal(map[string]string{"quota_id": violation.ID, "quota_metric": violation.Metric, "quota_value": violation.Value})
						fmt.Println("QUOTA " + string(encoded))
					}
				}
			}
		}
	}
	response.Body = io.NopCloser(bytes.NewReader(raw))
	return response, nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	input := flag.String("input", "", "public JSON segments fixture")
	model := flag.String("model", studio.TextModel, "OpenRouter model; defaults to production model and reasoning")
	reasoning := flag.String("reasoning", "", "evaluation-only reasoning override: none, low, medium or high")
	chunkIndex := flag.Int("chunk-index", -1, "select an actual application chunk with neighboring context")
	output := flag.String("output", "", "new immutable result directory")
	printResult := flag.Bool("print-result", false, "print a bounded public-fixture result for qualification")
	read := flag.Bool("read-next", false, "read next bounded text page from a completed run")
	flag.Parse()
	if *output == "" {
		return errors.New("output directory required")
	}
	if *read {
		return readNext(*output)
	}
	if *reasoning != "" && *reasoning != "none" && *reasoning != "low" && *reasoning != "medium" && *reasoning != "high" {
		return errors.New("invalid reasoning effort")
	}
	if *input == "" {
		return errors.New("input required")
	}
	raw, err := os.ReadFile(*input)
	if err != nil {
		return errors.New("fixture unavailable")
	}
	var s []studio.Segment
	if err = json.Unmarshal(raw, &s); err != nil {
		return errors.New("invalid fixture")
	}
	if err = studio.ValidateSegments(s); err != nil {
		return err
	}
	chunks := studio.TextChunks(s)
	contextSegments := []studio.Segment{}
	if *chunkIndex >= 0 {
		if *chunkIndex >= len(chunks) {
			return errors.New("chunk index out of range")
		}
		contextSegments = studio.TextChunkContext(chunks, *chunkIndex)
		s = chunks[*chunkIndex]
	} else if len(chunks) != 1 {
		return errors.New("fixture must fit one application chunk, or select --chunk-index")
	}
	// Mkdir, never MkdirAll for the run: refuse overwriting any earlier evidence.
	if err = os.MkdirAll(filepath.Dir(*output), 0700); err != nil {
		return err
	}
	if err = os.Mkdir(*output, 0700); err != nil {
		return errors.New("result directory exists or unavailable; use a new run ID")
	}
	if err = write(filepath.Join(*output, "input.json"), raw); err != nil {
		return err
	}
	key, err := os.ReadFile(os.Getenv("OPENROUTER_API_KEY_FILE"))
	if err != nil || len(bytes.TrimSpace(key)) == 0 {
		return errors.New("registered OpenRouter secret unavailable")
	}
	p := studio.NewProviders()
	if path := os.Getenv("REFERENCE_CORPUS_DIR"); path != "" {
		corpus, err := references.Load(path)
		if err != nil {
			return errors.New("reference corpus unavailable")
		}
		p.References = corpus
	}
	p.Client.Transport = &auditTransport{dir: *output, base: http.DefaultTransport, reasoning: *reasoning}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	// Bounded readiness check without spending a model call or logging credentials.
	ready := false
	for attempt := 0; attempt < 20; attempt++ {
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://openrouter.ai/api/v1/models", nil)
		client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		response, e := client.Do(req)
		if e == nil {
			response.Body.Close()
			ready = true
			break
		}
		select {
		case <-ctx.Done():
			return errors.New("startup timed out")
		case <-time.After(2 * time.Second):
		}
	}
	if !ready {
		return errors.New("provider network unavailable after bounded wait")
	}
	start := time.Now()
	result, err := p.EvaluateOpenRouterWithContext(ctx, strings.TrimSpace(string(key)), *model, s, contextSegments)
	if err != nil {
		return err
	} // One generation attempt, no hidden quota-spending retry.
	b, _ := json.MarshalIndent(result, "", "  ")
	if err = write(filepath.Join(*output, "translation.json"), b); err != nil {
		return err
	}
	hash := sha256.Sum256(b)
	summary := map[string]any{"model": *model, "segments": len(s), "duration_ms": s[len(s)-1].End - s[0].Start, "elapsed_seconds": time.Since(start).Seconds(), "translation_sha256": hex.EncodeToString(hash[:]), "output_tokens_budget": studio.TextMaxOutputTokens, "timestamp": time.Now().UTC().Format(time.RFC3339)}
	summary["reasoning"] = "provider default (not explicitly requested)"
	if *model == studio.TextModel {
		summary["reasoning"] = "medium"
	}
	if *reasoning != "" {
		summary["reasoning"] = *reasoning
	}
	summary["chunk_index"] = *chunkIndex
	summary["context_segments"] = len(contextSegments)
	summary["start_ms"] = s[0].Start
	summary["end_ms"] = s[len(s)-1].End
	summary["prompt_version"] = studio.PromptVersion("translate")
	if len(result.Grounding) > 0 {
		var audit map[string]any
		if json.Unmarshal(result.Grounding, &audit) == nil {
			summary["research"] = audit
		}
	}
	summaryBytes, _ := json.Marshal(summary)
	if err = write(filepath.Join(*output, "summary.json"), summaryBytes); err != nil {
		return err
	}
	fmt.Println("RESULT " + string(summaryBytes))
	if *printResult {
		bounded, _ := json.Marshal(map[string]any{"segments": result.Segments})
		if len(bounded) > 2200 {
			return errors.New("result too large for public fixture log")
		}
		fmt.Println("TRANSLATION " + string(bounded))
	}
	return nil
}

// A named admin job may be rerun to retrieve small JSON-text pages through the
// broker's bounded logs. No runtime exec, secret output or external upload.
func readNext(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "translation.json"))
	if err != nil {
		return errors.New("translation unavailable")
	}
	var result studio.TextResult
	if json.Unmarshal(b, &result) != nil {
		return errors.New("invalid stored result")
	}
	cursorPath := filepath.Join(dir, "read-cursor.json")
	offset := 0
	if cursor, e := os.ReadFile(cursorPath); e == nil {
		if json.Unmarshal(cursor, &offset) != nil {
			return errors.New("invalid cursor")
		}
	} else if !os.IsNotExist(e) {
		return errors.New("cursor unavailable")
	}
	if offset < 0 || offset > len(result.Segments) {
		return errors.New("invalid cursor")
	}
	end := offset
	for end < len(result.Segments) {
		candidate, _ := json.Marshal(result.Segments[offset : end+1])
		if len(candidate) > 2200 && end > offset {
			break
		}
		end++
	}
	page := map[string]any{"offset": offset, "next": end, "total": len(result.Segments), "segments": result.Segments[offset:end]}
	encoded, _ := json.Marshal(page)
	fmt.Println("PAGE " + string(encoded))
	next, _ := json.Marshal(end)
	return os.WriteFile(cursorPath, next, 0600)
}
