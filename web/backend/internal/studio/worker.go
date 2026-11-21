package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"tarjama/web/internal/references"
	"tarjama/web/internal/research"
	"time"
)

type Worker struct {
	Store     *Store
	Config    Config
	Providers Providers
	Media     Media
}
type ASRChunk struct {
	Start    float64         `json:"start"`
	Duration float64         `json:"duration"`
	Response ASRResponse     `json:"response"`
	Raw      json.RawMessage `json:"raw"`
}

func PrepareASR(response ASRResponse) ([]ASRSegment, error) {
	out := []ASRSegment{}
	for _, s := range response.Segments {
		if math.IsNaN(s.Start) || math.IsInf(s.Start, 0) || math.IsNaN(s.End) || math.IsInf(s.End, 0) || s.Start < 0 || s.End < s.Start {
			return nil, errors.New("Segment Groq invalide")
		}
		// Recover blank segment text from word timestamps before rejecting it,
		// as desktop does. Never silently discard a possibly spoken passage.
		if s.End == s.Start {
			continue
		}
		hasText := strings.TrimSpace(s.Text) != ""
		if hasText && s.End-s.Start <= 8 {
			out = append(out, s)
			continue
		}
		words := []ASRWord{}
		for _, w := range response.Words {
			mid := (w.Start + w.End) / 2
			if mid >= s.Start && mid <= s.End && w.End > w.Start && strings.TrimSpace(w.Word) != "" {
				words = append(words, w)
			}
		}
		if len(words) == 0 {
			if !hasText {
				return nil, errors.New("Segment Groq invalide")
			}
			out = append(out, s)
			continue
		}
		for len(words) > 0 {
			n := 1
			for n < len(words) && n < 14 && words[n-1].End-words[0].Start < 6 {
				n++
			}
			texts := []string{}
			for _, w := range words[:n] {
				texts = append(texts, strings.TrimSpace(w.Word))
			}
			out = append(out, ASRSegment{Start: words[0].Start, End: words[n-1].End, Text: strings.Join(texts, " ")})
			words = words[n:]
		}
	}
	return out, nil
}
func MergeASR(chunks []ASRChunk, duration int64) ([]Segment, error) {
	var merged []ASRSegment
	for _, c := range chunks {
		s, e := prepareASRChunk(c)
		if e != nil {
			return nil, e
		}
		if c.Start > 0 {
			for i, x := range merged {
				if x.Start >= c.Start {
					merged = merged[:i]
					break
				}
			}
		}
		for _, x := range s {
			x.Start += c.Start
			x.End = math.Min(float64(duration)/1000, x.End+c.Start)
			if len(merged) > 0 {
				previous := &merged[len(merged)-1]
				if x.Start < previous.End {
					if c.Start > 0 && previous.Start < c.Start && previous.End > c.Start && x.End > previous.End {
						previous.End = x.End
						if len(x.Text) > len(previous.Text) {
							previous.Text = x.Text
						}
						continue
					}
					x.Start = previous.End
				}
			}
			if x.End > x.Start {
				merged = append(merged, x)
			}
		}
	}
	out := []Segment{}
	for _, s := range merged {
		out = append(out, Segment{ID: id(), Start: int64(math.Round(s.Start * 1000)), End: int64(math.Round(s.End * 1000)), Arabic: s.Text, Version: 1})
	}
	return out, ValidateSegments(out)
}
func RunWorker(ctx context.Context, s *Store, c Config) error {
	if e := os.MkdirAll(c.Storage, 0700); e != nil {
		return e
	}
	var media Media
	var isolated *IsolatedMedia
	switch c.MediaEngine {
	case "isolated-jobs":
		client, e := NewIsolatedClient(c.JobsURL, c.JobsToken, c.JobsCA)
		if e != nil {
			return e
		}
		isolated = &IsolatedMedia{Store: s, Client: client, Storage: c.Storage, Unit: -1}
		media = isolated
	case "", "bubblewrap":
		if c.MediaURL == "" || c.MediaToken == "" {
			return errors.New("MEDIA_URL et MEDIA_TOKEN requis")
		}
		media = &RemoteMedia{URL: c.MediaURL, Token: c.MediaToken, Client: &http.Client{Timeout: 4 * time.Hour}}
	default:
		return errors.New("Moteur média inconnu")
	}
	providers := NewProviders()
	if c.ReferenceCorpus != "" {
		corpus, err := references.Load(c.ReferenceCorpus)
		if err != nil {
			return fmt.Errorf("reference corpus: %w", err)
		}
		providers.References = corpus
		log.Printf("Local reference corpus loaded: tools=%d", len(corpus.Tools()))
	}
	log.Printf("Text worker configured: model=%s", TextModel)
	w := &Worker{Store: s, Config: c, Providers: providers, Media: media}
	if isolated != nil {
		cleanupCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for cleanupCtx.Err() == nil {
				bounded, cancel := context.WithTimeout(cleanupCtx, 15*time.Second)
				_ = isolated.Reconcile(bounded)
				cancel()
				select {
				case <-cleanupCtx.Done():
					return
				case <-time.After(5 * time.Second):
				}
			}
		}()
		defer func() { stop(); <-done }()
	}
	retentionCtx, stopRetention := context.WithCancel(ctx)
	retentionDone := make(chan struct{})
	go func() {
		defer close(retentionDone)
		for retentionCtx.Err() == nil {
			bounded, cancel := context.WithTimeout(retentionCtx, 30*time.Second)
			if err := s.ExpireVideos(bounded, c.Storage, time.Now()); err != nil && retentionCtx.Err() == nil {
				log.Printf("Video retention sweep failed; will retry")
			}
			cancel()
			select {
			case <-retentionCtx.Done():
				return
			case <-time.After(5 * time.Minute):
			}
		}
	}()
	defer func() { stopRetention(); <-retentionDone }()

	for ctx.Err() == nil {
		worked, e := w.Once(ctx)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return errors.New("File de traitement indisponible")
		}
		if !worked {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}
func (w *Worker) media(j Job, unit int) Media {
	if m, ok := w.Media.(interface{ ForJob(Job, int) Media }); ok {
		return m.ForJob(j, unit)
	}
	return w.Media
}
func (w *Worker) Once(ctx context.Context) (bool, error) {
	j, e := w.Store.Claim(ctx)
	if e != nil {
		return false, e
	}
	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-jobCtx.Done():
				return
			case <-tick.C:
				if !w.Store.Heartbeat(jobCtx, j) {
					cancel()
					return
				}
			}
		}
	}()
	e = w.process(jobCtx, j)
	cancel()
	<-done
	if e != nil {
		log.Printf("job failed id=%s kind=%s reason=%s", j.ID, j.Kind, jobFailureReason(e))
		if saveErr := w.Store.Fail(ctx, j, e); saveErr != nil {
			return true, saveErr
		}
	}
	return true, nil
}

// Fixed diagnostic labels only: never log provider payloads, URLs or credentials.
func jobFailureReason(err error) string {
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	var database *pgconn.PgError
	if errors.As(err, &database) {
		return "database"
	}
	var provider *ProviderError
	if errors.As(err, &provider) {
		if provider.Code != "" {
			return provider.Code
		}
		return "provider"
	}
	var protocol *research.ProtocolError
	if errors.As(err, &protocol) {
		return protocol.Code
	}
	if errors.Is(err, errTextBudget) {
		return "text_attempt_budget"
	}
	if errors.Is(err, ErrConflict) {
		return "conflict"
	}
	switch err.Error() {
	case "Réponse OpenRouter invalide":
		return "text_invalid_envelope"
	case "Réponse modèle vide":
		return "text_empty"
	case "Erreur OpenRouter sans statut":
		return "provider_unknown_status"
	case "Outil client inattendu : exécution réservée à OpenRouter":
		return "server_tools_unexpected"
	case "Réponse IA incomplète":
		return "text_incomplete"
	case "Réponse IA mal alignée":
		return "text_misaligned"
	case "Réponse IA invalide":
		return "text_invalid_json"
	case "Réponse IA tronquée":
		return "text_truncated"
	case "Réponse IA tronquée ou refusée":
		return "text_truncated_or_refused"
	case "Marqueur technique interdit", "Commentaire technique interdit":
		return "text_invalid_marker"
	case "Segment Groq invalide":
		return "asr_invalid_segment"
	case "Timestamp Groq hors morceau":
		return "asr_timestamp_outside_chunk"
	case "Réponse Groq sans segments":
		return "asr_missing_segments"
	case "Morceau audio trop grand":
		return "asr_audio_too_large"
	case "Réponse fournisseur trop grande":
		return "provider_response_too_large"
	case "Nombre de segments invalide":
		return "asr_segment_count"
	case "Segments qui se chevauchent":
		return "asr_overlapping_segments"
	}
	return "unclassified"
}

func (w *Worker) provider(ctx context.Context, j Job, provider string) (string, string, error) {
	key, scope, e := w.Store.Key(ctx, w.Config, j.Owner, provider)
	if e != nil {
		return "", "", &ProviderError{Public: e.Error()}
	}
	delay, e := w.Store.Cooldown(ctx, scope)
	if e != nil {
		return "", "", e
	}
	if delay > 0 {
		return "", "", &ProviderError{Public: "Le service est temporairement à sa limite. Votre progression est conservée ; reprise automatique.", Temporary: true, After: delay, Passive: true, Code: "quota_wait"}
	}
	return key, scope, nil
}
func (w *Worker) providerFailure(ctx context.Context, j Job, scope string, e error) error {
	var p *ProviderError
	if errors.As(e, &p) && p.Temporary {
		delay := p.After
		if delay <= 0 {
			delay = time.Duration(10*(1<<min(j.Attempts, 8)))*time.Second + time.Duration(time.Now().UnixNano()%5000)*time.Millisecond
		}
		if p.SharedCooldown {
			if ce := w.Store.SetCooldown(ctx, scope, delay); ce != nil {
				return ce
			}
		}
		p.After = delay
	}
	return e
}
func (w *Worker) process(ctx context.Context, j Job) error {
	p, e := w.Store.Get(ctx, j.Owner, j.ProjectID)
	if e != nil {
		return e
	}
	if p.Generation != j.Generation || (!independentMediaJob(j.Kind) && p.Version != j.SourceVersion) {
		return ErrConflict
	}
	switch j.Kind {
	case "prepare", "download", "restore_prepare", "restore_download":
		if e = storageRoom(w.Config.Storage, MaxMediaBytes); e != nil {
			return e
		}
		name := id() + ".mp4"
		output := storagePath(w.Config.Storage, name)
		input := ""
		if j.Kind == "prepare" || j.Kind == "restore_prepare" {
			input = storagePath(w.Config.Storage, j.Input.Media)
		}
		info, e := w.media(j, -1).Process(ctx, MediaRequest{Operation: strings.TrimPrefix(j.Kind, "restore_"), URL: j.Input.URL}, input, output)
		if e != nil {
			return e
		}
		if (j.Kind == "download" || j.Kind == "restore_download") && producedMediaIdentity(name, j.Generation, info) == nil {
			os.Remove(output)
			return errors.New("Empreinte de la vidéo téléchargée indisponible")
		}
		restoring := strings.HasPrefix(j.Kind, "restore_")
		if restoring && (math.Abs(float64(info.Duration-p.Duration)) > 1000 || (len(p.Segments) > 0 && info.Duration < p.Segments[len(p.Segments)-1].End)) {
			os.Remove(output)
			return &ProviderError{Public: "La durée de cette vidéo ne correspond pas aux sous-titres. Réimportez la vidéo originale."}
		}
		next := "transcribe"
		if restoring {
			next = ""
		}
		e = w.Store.Finish(ctx, j, func(p *Project) error {
			p.Media = name
			p.MediaIdentity = producedMediaIdentity(name, p.Generation, info)
			p.MediaExpired = false
			if !restoring {
				p.MediaUploaded = j.Kind == "prepare"
			}
			// Reimporting an expired YouTube source is a fallback, not a permanent
			// switch to file-only recovery. Keep the original source mode.
			if p.MediaUploaded && (j.Kind == "prepare" || j.Kind == "restore_prepare") {
				p.SourceSHA256 = j.Input.SourceSHA256
			}
			renewMediaExpiry(p, time.Now())
			p.Duration = info.Duration
			p.Width = info.Width
			p.Height = info.Height
			if !restoring {
				p.Stage = "transcribing"
				p.Version++
			}
			return nil
		}, next)
		if e != nil {
			os.Remove(output)
		}
		return e
	case "transcribe":
		return w.transcribe(ctx, j)
	case "cleanup", "translate":
		return w.text(ctx, j)
	default:
		if !strings.HasPrefix(j.Kind, "export_") {
			return errors.New("Job inconnu")
		}
		parts := strings.Split(j.Kind, "_")
		if len(parts) != 3 {
			return errors.New("Export invalide")
		}
		if e = storageRoom(w.Config.Storage, MaxMediaBytes); e != nil {
			return e
		}
		source, err := w.exportSource(ctx, j, p)
		if err != nil {
			return err
		}
		temp := storagePath(w.Config.Storage, id())
		defer os.Remove(temp)
		_, e = w.media(j, -1).Process(ctx, MediaRequest{Operation: "export", Track: parts[1], Quality: parts[2], Segments: j.Input.Segments}, source, temp)
		if e != nil {
			return e
		}
		// The job ID owns this immutable export; lease validation and rename share the project transaction.
		return w.Store.Finish(ctx, j, func(p *Project) error {
			if e := os.Rename(temp, storagePath(w.Config.Storage, j.ID+".mp4")); e != nil {
				return e
			}
			if p.Media != "" {
				renewMediaExpiry(p, time.Now())
			}
			return syncDirectory(w.Config.Storage)
		}, "")
	}
}
func (w *Worker) transcribe(ctx context.Context, j Job) error {
	raw, e := w.Store.Chunks(ctx, j)
	if e != nil {
		return e
	}
	chunks := []ASRChunk{}
	start := 0.
	for _, b := range raw {
		var c ASRChunk
		if e = json.Unmarshal(b, &c); e != nil {
			return e
		}
		chunks = append(chunks, c)
		start = c.Start + math.Max(30, c.Duration-20)
	}
	duration := float64(j.Input.Duration) / 1000
	if len(chunks) > 0 && chunks[len(chunks)-1].Start+chunks[len(chunks)-1].Duration >= duration-.01 {
		segments, e := MergeASR(chunks, j.Input.Duration)
		if e != nil {
			return e
		}
		return w.Store.Finish(ctx, j, func(p *Project) error {
			p.Segments = segments
			p.Stage = "cleaning"
			p.Version++
			p.ArabicVersion++
			return nil
		}, "cleanup")
	}
	key, scope, e := w.provider(ctx, j, "groq")
	if e != nil {
		return e
	}
	temp := storagePath(w.Config.Storage, id())
	defer os.Remove(temp)
	info, e := w.media(j, len(chunks)).Process(ctx, MediaRequest{Operation: "audio", Start: start, Duration: math.Min(600, duration-start)}, storagePath(w.Config.Storage, j.Input.Media), temp)
	if e != nil {
		return e
	}
	response, audit, e := w.Providers.Audio(ctx, key, temp)
	if e != nil {
		return w.providerFailure(ctx, j, scope, e)
	}
	if _, e = prepareASRChunk(ASRChunk{Start: start, Duration: info.ChunkDuration, Response: response}); e != nil {
		for i, segment := range response.Segments {
			if math.IsNaN(segment.Start) || math.IsInf(segment.Start, 0) || math.IsNaN(segment.End) || math.IsInf(segment.End, 0) || segment.Start < 0 || segment.End < segment.Start {
				log.Printf("ASR invalid timestamp job=%s segment=%d start=%g end=%g blank=%t", j.ID, i, segment.Start, segment.End, strings.TrimSpace(segment.Text) == "")
				break
			}
		}
		return e
	}
	return w.Store.Chunk(ctx, j, len(chunks), ASRChunk{Start: start, Duration: info.ChunkDuration, Response: response, Raw: audit}, GroqModel, "asr-desktop-v1", min(99, int(100*(start+info.ChunkDuration)/duration)))
}

// Bounded retries keep malformed model output out of the project, while preserving
// completed chunks. Refusals and unclassified failures keep their original policy.
func textResponseFailure(j Job, err error) error {
	switch jobFailureReason(err) {
	case "text_incomplete", "text_misaligned", "text_invalid_json", "text_invalid_marker", "text_truncated", "text_invalid_envelope", "text_empty", "tool_protocol", "tool_call", "tool_round_limit":
		log.Printf("invalid text response job=%s kind=%s attempt=%d reason=%s", j.ID, j.Kind, j.TextFailures, jobFailureReason(err))
		// Automatic recovery is ordinary processing in the UI. Keep its reason
		// in the diagnostic log above, and only ask for action when retries end.
		message := ""
		if j.TextFailures >= 2 {
			message = "Le traitement n’a pas pu se terminer. Votre progression est conservée. Vous pouvez réessayer."
		}
		return &ProviderError{
			Public:    message,
			Temporary: j.TextFailures < 2,
			Malformed: true, Code: jobFailureReason(err),
			After: 10 * time.Second,
		}
	}
	return err
}

func (w *Worker) text(ctx context.Context, j Job) error {
	raw, e := w.Store.Chunks(ctx, j)
	if e != nil {
		return e
	}
	chunks, e := resumeTextChunks(j.Input.Segments, raw, j.Kind)
	if e != nil {
		return e
	}
	if len(raw) == len(chunks) {
		segments := append([]Segment{}, j.Input.Segments...)
		n := 0
		for i, b := range raw {
			var result TextResult
			if e = json.Unmarshal(b, &result); e != nil {
				return e
			}
			if e = ValidateText(result, chunks[i]); e != nil {
				return e
			}
			for _, x := range result.Segments {
				if j.Kind == "cleanup" {
					segments[n].Arabic = x.Text
				} else {
					segments[n].French = x.Text
				}
				segments[n].Version++
				n++
			}
		}
		return w.Store.Finish(ctx, j, func(p *Project) error {
			p.Segments = segments
			p.Version++
			if j.Kind == "cleanup" {
				p.ArabicVersion++
				p.Stage = "arabic"
			} else {
				p.TranslationSource = p.ArabicVersion
				p.Stage = "review"
				p.ConfirmedReview = 0
			}
			if p.Media != "" {
				renewMediaExpiry(p, time.Now())
			}
			return nil
		}, "")
	}
	if len(raw) > len(chunks) {
		return errors.New("Morceaux incohérents")
	}
	key, scope, e := w.provider(ctx, j, "openrouter")
	if e != nil {
		return e
	}
	i := len(raw)
	chunks = smallerTextRetry(chunks, i, j.TextFailures)
	contextSegments := TextChunkContext(chunks, i)
	attempt, e := w.Store.beginTextAttempt(ctx, j, i)
	if errors.Is(e, errTextBudget) {
		return &ProviderError{Code: "text_attempt_budget", Public: "Le traitement n’a pas pu se terminer. Votre progression est conservée. Vous pouvez réessayer."}
	}
	if e != nil {
		return e
	}
	started := time.Now()
	var result TextResult
	if j.Instructions == "" {
		result, e = w.Providers.Text(ctx, key, j.Kind, chunks[i], contextSegments)
	} else if custom, ok := w.Providers.(interface {
		TextWithInstructions(context.Context, string, string, []Segment, []Segment, string) (TextResult, error)
	}); ok {
		result, e = custom.TextWithInstructions(ctx, key, j.Kind, chunks[i], contextSegments, j.Instructions)
	} else {
		e = errors.New("Personnalisation indisponible pour ce service")
	}
	if e == nil {
		e = ValidateText(result, chunks[i])
	}
	if saveErr := w.Store.finishTextAttempt(ctx, attempt, time.Since(started), result, e); saveErr != nil {
		return saveErr
	}
	if e != nil {
		retry := textResponseFailure(j, e)
		if retry != e {
			return retry
		}
		return w.providerFailure(ctx, j, scope, e)
	}
	completed := 0
	for _, chunk := range chunks[:i+1] {
		completed += len(chunk)
	}
	version := PromptVersion(j.Kind)
	if j.Instructions != "" {
		version += "+personalized-v1"
	}
	return w.Store.Chunk(ctx, j, i, result, TextModel, version, completed*99/len(j.Input.Segments))
}

// Saved results define immutable completed boundaries, including those written by
// an older chunk policy. Repartition only the unprocessed suffix after an upgrade.
func resumeTextChunks(segments []Segment, saved []json.RawMessage, kind string) ([][]Segment, error) {
	chunks := [][]Segment{}
	offset := 0
	for _, raw := range saved {
		var result TextResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, err
		}
		n := len(result.Segments)
		if n == 0 || n > len(segments)-offset {
			return nil, errors.New("Morceaux incohérents")
		}
		source := segments[offset : offset+n]
		if err := ValidateText(result, source); err != nil {
			return nil, err
		}
		chunks = append(chunks, source)
		offset += n
	}
	return append(chunks, textChunksForKind(segments[offset:], kind)...), nil
}

// Completed boundaries are immutable; only split the next unfinished chunk.
func smallerTextRetry(chunks [][]Segment, next, attempts int) [][]Segment {
	if attempts <= 0 || next >= len(chunks) || len(chunks[next]) < 2 {
		return chunks
	}
	source := chunks[next]
	size := max(1, len(source)/(1<<min(attempts, 2)))
	out := append([][]Segment{}, chunks[:next]...)
	for len(source) > 0 {
		n := min(size, len(source))
		out = append(out, source[:n])
		source = source[n:]
	}
	return append(out, chunks[next+1:]...)
}

// Restoring a source never calls transcription/translation or replaces text.
func (w *Worker) exportSource(ctx context.Context, j Job, p Project) (string, error) {
	if p.Media != "" {
		path := storagePath(w.Config.Storage, p.Media)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if p.URL == "" || p.MediaUploaded {
		return "", &ProviderError{Public: "Réimportez la vidéo originale avant de créer une vidéo sous-titrée. Vos textes sont conservés."}
	}
	name := id() + ".mp4"
	path := storagePath(w.Config.Storage, name)
	info, err := w.media(j, -2).Process(ctx, MediaRequest{Operation: "download", URL: p.URL}, "", path)
	if err != nil {
		return "", err
	}
	if producedMediaIdentity(name, j.Generation, info) == nil {
		os.Remove(path)
		return "", errors.New("Empreinte de la vidéo téléchargée indisponible")
	}
	if math.Abs(float64(info.Duration-p.Duration)) > 1000 || (len(p.Segments) > 0 && info.Duration < p.Segments[len(p.Segments)-1].End) {
		os.Remove(path)
		return "", &ProviderError{Public: "La vidéo disponible ne correspond plus à la durée des sous-titres. Vos textes sont conservés."}
	}
	_, err = w.Store.Mutate(ctx, j.Owner, j.ProjectID, func(q *Project, tx pgx.Tx) error {
		if err := mediaLease(ctx, tx, q, j); err != nil {
			return err
		}
		q.Media = name
		q.MediaIdentity = producedMediaIdentity(name, q.Generation, info)
		q.MediaExpired = false
		renewMediaExpiry(q, time.Now())
		return nil
	})
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
