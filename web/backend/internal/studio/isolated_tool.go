package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RunIsolatedTool is an administrator profile entrypoint, NEVER a Media fallback.
// The broker must provide network-none, dedicated inputs/output tmpfs, UID,
// capabilities/seccomp/AppArmor/NNP and cgroup limits before invoking this mode.
// No DB/config/secret loader is called here. Paths are fixed in the CLI contract.
func RunIsolatedTool(ctx context.Context, args []string) error {
	return runIsolatedTool(ctx, args, "/inputs", "/outputs")
}

func runIsolatedTool(ctx context.Context, args []string, in, out string) error {
	program, argv, result, limit, timeout, e := isolatedToolCommand(args, in, out)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if args[0] == "normalize" || args[0] == "export" {
		// Inspect inside the same sandbox as FFmpeg. Never trust a filename or
		// caller-supplied codec, and never expose a general-purpose copy profile.
		probeProgram, probeArgs, _, _, probeTimeout, _ := isolatedToolCommand([]string{"probe"}, in, out)
		probeCtx, stopProbe := context.WithTimeout(ctx, probeTimeout)
		raw, probeErr := runIsolatedCommand(probeCtx, probeProgram, probeArgs, out, false)
		stopProbe()
		if probeErr != nil {
			return probeErr
		}
		if _, probeErr = parseMediaProbe(raw); probeErr != nil {
			return probeErr
		}
		width, _ := strconv.Atoi(args[1])
		height, _ := strconv.Atoi(args[2])
		if args[0] == "normalize" && canCopyMediaVideo(raw, width, height) {
			argv = remuxMediaArgs(filepath.Join(in, "media"), result, canCopyMediaAudio(raw))
		} else {
			argv = isolatedRenderArgs(args, in, out, canCopyMediaAudio(raw))
		}
	}
	stdout, e := runIsolatedCommand(ctx, program, argv, out, args[0] == "download")
	if e != nil {
		return e
	}
	if args[0] == "probe" {
		if e = os.WriteFile(result, stdout, 0600); e != nil {
			return e
		}
	}
	st, e := os.Lstat(result)
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return errors.New("Sortie isolée invalide ou hors limites")
	}
	return nil
}

func runIsolatedCommand(ctx context.Context, program string, argv []string, out string, download bool) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "prlimit", append([]string{"--fsize=1073741824", "--cpu=14400", "--nofile=128", "--", program}, argv...)...)
	cmd.Dir = out
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "LANG=C.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	stdout := &limitedBuffer{Limit: 1024 * 1024}
	stderr := &limitedBuffer{Limit: 32 * 1024}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if e := cmd.Run(); e != nil {
		// Download has only a canonical public URL as input and no app secrets.
		// Keep its bounded, redacted tail in the private broker diagnostic, not
		// application logs. Other tools may echo user file contents: do not dump them.
		if download {
			fmt.Fprintln(os.Stderr, safeDownloadDiagnostic(stdout.String()+"\n"+stderr.String()))
		}
		return nil, fmt.Errorf("Outil isolé en échec (error_category=%s)", isolatedFailureReason(stderr.String()))
	}
	if download {
		// A recovered first-stream refusal must not label the successful job as
		// failed. Keep only typed closed facts, including both audio attempts.
		st, statErr := os.Lstat(filepath.Join(out, "media"))
		if statErr == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= MaxMediaBytes {
			fmt.Fprintln(os.Stderr, safeDownloadSuccessDiagnostic(stdout.String()+"\n"+stderr.String()))
		} else {
			fmt.Fprintln(os.Stderr, safeDownloadDiagnostic(stdout.String()+"\n"+stderr.String()))
		}
	}
	return stdout.Bytes(), nil
}

func safeDownloadSuccessDiagnostic(raw string) string {
	data, _ := json.Marshal(struct {
		Version  int               `json:"diagnostic_version"`
		Category string            `json:"category"`
		HTTP     downloadHTTPTrace `json:"http"`
	}{2, "success", safeDownloadHTTPTrace(raw)})
	return string(data)
}

func isolatedToolCommand(args []string, in, out string) (program string, argv []string, result string, limit int64, timeout time.Duration, err error) {
	bad := errors.New("Paramètres du profil isolé invalides")
	err = bad
	if len(args) == 0 {
		return
	}
	media := filepath.Join(in, "media")
	program = "ffmpeg"
	limit = MaxMediaBytes
	timeout = 4 * time.Hour
	base := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "file,pipe"}
	integer := func(s string, low, high int64) (int64, bool) {
		n, e := strconv.ParseInt(s, 10, 64)
		return n, e == nil && n >= low && n <= high && strconv.FormatInt(n, 10) == s
	}
	switch args[0] {
	case "probe":
		if len(args) != 1 {
			return
		}
		program = "ffprobe"
		timeout = 30 * time.Second
		limit = 1024 * 1024
		result = filepath.Join(out, "stdout")
		argv = []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-show_streams", "-show_format", "-of", "json", media}
	case "audio":
		if len(args) != 3 {
			return
		}
		start, ok := integer(args[1], 0, 10800000)
		if !ok {
			return
		}
		duration, ok := integer(args[2], 1, 600000)
		if !ok {
			return
		}
		limit = 23 * 1024 * 1024
		result = filepath.Join(out, "audio.flac")
		argv = append(base, "-ss", fmt.Sprintf("%.3f", float64(start)/1000), "-t", fmt.Sprintf("%.3f", float64(duration)/1000), "-i", media, "-vn", "-map", "0:a:0", "-ar", "16000", "-ac", "1", "-sample_fmt", "s16", "-c:a", "flac", result)
	case "normalize", "export":
		// Optional fixed administrator argument, not a user-controlled parameter.
		// Existing profiles retain two threads until their CPU limit is reviewed.
		if len(args) != 4 && (len(args) != 5 || args[4] != "4") {
			return
		}
		w, ok := integer(args[1], 2, 8192)
		if !ok || w%2 != 0 {
			return
		}
		h, ok := integer(args[2], 2, 8192)
		if !ok || h%2 != 0 {
			return
		}
		quality := args[3]
		if quality != "low" && quality != "high" {
			return
		}
		if args[0] == "normalize" && quality != "high" {
			return
		}
		result = filepath.Join(out, "result.mp4")
		argv = isolatedRenderArgs(args, in, out, false)
	case "mux":
		if len(args) != 1 {
			return
		}
		result = filepath.Join(out, "result.mkv")
		argv = append(base, "-i", media, "-protocol_whitelist", "file,pipe", "-i", filepath.Join(in, "audio"), "-map", "0:v:0", "-map", "1:a:0", "-c", "copy", "-map_metadata", "-1", result)
	case "download":
		if len(args) != 3 {
			return
		}
		u, e := VideoURL(args[1])
		if e != nil || u != args[1] {
			return
		}
		format := "bv*[height<=1080][protocol=https]/b[height<=1080][protocol=https]"
		if args[2] == "audio" {
			format = "ba[protocol=https]/b[height<=1080][protocol=https]"
		} else if args[2] != "video" {
			return
		}
		program = "/usr/local/yt-dlp/bin/python3"
		timeout = 30 * time.Minute
		result = filepath.Join(out, "media")
		// Fixed loopback relay endpoint, administered per profile. No environment
		// proxy, external downloader, FFmpeg fixup/merge or direct fallback.
		argv = []string{"/app/download-diagnostic/main.py", "--ignore-config", "--no-playlist", "--no-cache-dir", "--no-progress", "--no-warnings", "--no-exec", "--socket-timeout", "20", "--retries", "2", "--fragment-retries", "2", "--max-filesize", "1G", "--match-filters", "duration <= 10800 & !is_live", "--proxy", "http://127.0.0.1:18080", "--js-runtimes", "node", "--downloader", "native", "--fixup", "never", "--ffmpeg-location", "/nonexistent", "--format", format, "--output", result, "--", u}
	default:
		return
	}
	err = nil
	return
}

// Called only after the fixed profile arguments have been validated above.
func isolatedRenderArgs(args []string, in, out string, copyAudio bool) []string {
	threads := "2"
	if len(args) == 5 {
		threads = args[4]
	}
	filter := "scale=" + args[1] + ":" + args[2] + ",setsar=1"
	crf := "23"
	if args[0] == "export" {
		filter += ",ass=" + filepath.Join(in, "subtitles.ass")
		if args[3] == "low" {
			crf = "28"
		}
	}
	argv := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-threads", "2", "-filter_threads", "1", "-protocol_whitelist", "file,pipe", "-i", filepath.Join(in, "media"),
		"-map", "0:v:0", "-map", "0:a:0", "-vf", filter, "-c:v", "libx264", "-threads", threads, "-preset", "veryfast", "-crf", crf, "-pix_fmt", "yuv420p"}
	if copyAudio {
		argv = append(argv, "-c:a", "copy")
	} else {
		argv = append(argv, "-c:a", "aac", "-b:a", "128k")
	}
	return append(argv, "-movflags", "+faststart", "-map_metadata", "-1", "-map_metadata:s", "-1", "-map_chapters", "-1", filepath.Join(out, "result.mp4"))
}

var diagnosticURL = regexp.MustCompile(`(?i)https?://[^\s"<>]+`)

func safeDownloadDiagnostic(raw string) string {
	// Never return arbitrary text. Even an innocuous error line can contain a
	// signed URL, token, video ID or query without a recognizable credential marker.
	// Extract fixed facts before redaction, including from cookie-bearing errors.
	type event struct {
		Stage    string `json:"stage,omitempty"`
		Host     string `json:"host,omitempty"`
		Refusal  string `json:"refusal,omitempty"`
		Category string `json:"category,omitempty"`
	}
	var events []event
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "TARJAMA_HTTP_TRACE=") || strings.HasPrefix(line, "TARJAMA_BGUTIL_TRACE=") {
			continue
		}
		lower := strings.ToLower(line)
		e := event{}
		for _, stage := range []struct{ text, name string }{
			{"downloading webpage", "webpage"}, {"player api json", "player_api"},
			{"downloading player", "player_javascript"}, {"javascript", "javascript"},
			{"[download]", "media_transfer"}, {"redirect", "redirect"},
		} {
			if strings.Contains(lower, stage.text) {
				e.Stage = stage.name
				break
			}
		}
		for _, match := range diagnosticURL.FindAllString(line, -1) {
			u, err := url.Parse(match)
			if err != nil {
				continue
			}
			host := strings.ToLower(u.Hostname())
			// Exact public service names only; arbitrary subdomains may themselves
			// encode tokens. CDN subdomains are represented by their service family.
			switch host {
			case "www.google.com", "google.com", "www.youtube.com", "youtube.com", "youtubei.googleapis.com":
				e.Host = host
			default:
				for _, family := range []string{"googlevideo.com", "ytimg.com", "youtube.com", "google.com"} {
					if host == family || strings.HasSuffix(host, "."+family) {
						e.Host = family
						break
					}
				}
				if e.Host == "" {
					e.Host = "other_host"
				}
			}
		}
		if strings.Contains(lower, "403") {
			// Ordinary "HTTP Error 403" does NOT identify the rejecting hop.
			if strings.Contains(lower, "tunnel connection failed") || strings.Contains(lower, "connect refused") {
				e.Refusal = "connect_refused"
			} else if strings.Contains(lower, "http error 403") {
				e.Refusal = "http_403_origin_unknown"
			}
		}
		if category := isolatedFailureReason(line); category != "unclassified" {
			e.Category = category
		}
		if e != (event{}) {
			if len(events) == 0 || events[len(events)-1] != e {
				events = append(events, e)
			}
			if len(events) > 8 {
				events = events[1:]
			}
		}
	}
	b, _ := json.Marshal(struct {
		Version  int               `json:"diagnostic_version"`
		Category string            `json:"category"`
		Events   []event           `json:"events"`
		HTTP     downloadHTTPTrace `json:"http"`
	}{2, isolatedFailureReason(raw), events, safeDownloadHTTPTrace(raw)})
	return string(b)
}
