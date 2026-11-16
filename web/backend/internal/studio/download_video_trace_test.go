package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDownloadVideoAttemptsClosedAndSuccessRetainsRetryEvidence(t *testing.T) {
	raw := "TARJAMA_HTTP_TRACE=" + `{"video_attempts":[{"attempt":1,"format_id":"399","codec":"av1","kind":"video_only","status":"http_403","url":"SECRET","pot":"SECRET"},{"attempt":2,"format_id":"248","codec":"vp9","kind":"video_only","status":"success"},{"attempt":3,"format_id":"137"}],"video_media_bytes":512}`
	output := safeDownloadSuccessDiagnostic(raw)
	for _, fact := range []string{`"category":"success"`, `"format_id":"399"`, `"codec":"av1"`, `"format_id":"248"`, `"codec":"vp9"`, `"status":"http_403"`, `"video_media_bytes":512`} {
		if !strings.Contains(output, fact) {
			t.Fatal("missing filtered video fact", fact, output)
		}
	}
	if strings.Contains(output, "SECRET") || strings.Contains(output, `"attempt":3`) || len(output) > 4096 {
		t.Fatal("unsafe video trace", output)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadVideoAttemptVocabAndCumulativeByteBounds(t *testing.T) {
	for _, invalid := range []string{"-1", "1073741825", "1.5", "true", `"SECRET"`} {
		got := safeDownloadSuccessDiagnostic("TARJAMA_HTTP_TRACE=" + `{"video_media_bytes":` + invalid + `}`)
		if strings.Contains(got, `"video_media_bytes"`) || strings.Contains(got, "SECRET") {
			t.Fatal("unbounded video bytes", got)
		}
	}
	raw := "TARJAMA_HTTP_TRACE=" + `{"video_attempts":[{"attempt":1,"format_id":"SECRET","codec":"SECRET","kind":"SECRET","status":"SECRET"},{"attempt":2,"format_id":"137","codec":"h264","kind":"combined","status":"failed"}],"video_media_bytes":1073741824}`
	got := safeDownloadSuccessDiagnostic(raw)
	if strings.Contains(got, "SECRET") || !strings.Contains(got, `"codec":"h264"`) || !strings.Contains(got, `"video_media_bytes":1073741824`) {
		t.Fatal("invalid video vocabulary", got)
	}
}

func TestDownloadVideoTraceAbsentDoesNotChangeLegacyAudioContract(t *testing.T) {
	raw := "TARJAMA_HTTP_TRACE=" + `{"audio_attempts":[{"attempt":1,"format_id":"251","codec":"opus","kind":"audio_only","status":"success"}],"audio_media_bytes":42}`
	got := safeDownloadSuccessDiagnostic(raw)
	if strings.Contains(got, "video_") || !strings.Contains(got, `"audio_media_bytes":42`) || !strings.Contains(got, `"codec":"opus"`) {
		t.Fatal("legacy audio changed", got)
	}
}
