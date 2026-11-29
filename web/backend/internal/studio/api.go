package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const MaxMediaBytes int64 = 1024 * 1024 * 1024
const MaxStorageBytes int64 = 12 * 1024 * 1024 * 1024

type API struct {
	Store       *Store
	Config      Config
	Auth        *Auth
	reviewCache reviewCache
}

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024*1024))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return errors.New("Requête JSON invalide")
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("Requête JSON invalide")
	}
	return nil
}
func apiError(w http.ResponseWriter, e error) {
	var dbError *pgconn.PgError
	if errors.As(e, &dbError) || pgconn.SafeToRetry(e) || errors.Is(e, context.DeadlineExceeded) {
		http.Error(w, "Service temporairement indisponible", 503)
		return
	}
	status := 400
	if errors.Is(e, ErrMissing) {
		status = 404
	}
	if errors.Is(e, ErrConflict) {
		status = 409
	}
	http.Error(w, e.Error(), status)
}
func storagePath(root, name string) string {
	if !safeID.MatchString(strings.TrimSuffix(name, ".mp4")) || strings.Contains(name, "/") {
		panic("invalid private object")
	}
	return filepath.Join(root, name)
}
func (a *API) Routes() http.Handler {
	m := http.NewServeMux()
	protected := http.NewServeMux()
	a.Auth.Routes(m)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	m.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if a.Store.Ready(r.Context()) != nil {
			http.Error(w, "Indisponible", 503)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"development": a.Config.Mode != "production", "registration": a.Config.IdentityProvider == "keycloak"})
	})
	protected.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]string{"id": who(r).User, "csrf": who(r).CSRF})
	})
	protected.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("tarjama_session")
		_, e := a.Store.DB.Exec(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", hash(c.Value))
		if e != nil {
			http.Error(w, "Déconnexion impossible", 503)
			return
		}
		a.Auth.cookie(w, "tarjama_session", "", -1)
		if logout := a.Auth.LogoutURL(); logout != "" {
			jsonOut(w, map[string]string{"logout_url": logout})
		} else {
			w.WriteHeader(204)
		}
	})
	protected.HandleFunc("GET /api/projects", func(w http.ResponseWriter, r *http.Request) {
		p, e := a.Store.List(r.Context(), who(r).User)
		if e != nil {
			http.Error(w, "Lecture impossible", 503)
			return
		}
		jsonOut(w, p)
	})
	protected.HandleFunc("POST /api/projects", a.create)
	protected.HandleFunc("GET /api/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, e := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
		if e != nil {
			apiError(w, e)
			return
		}
		jobs, e := a.Store.Jobs(r.Context(), who(r).User, p.ID)
		if e != nil {
			http.Error(w, "Lecture impossible", 503)
			return
		}
		jsonOut(w, map[string]any{"project": p, "jobs": jobs})
	})
	protected.HandleFunc("GET /api/projects/{id}/review-groups", a.reviewGroups)
	protected.HandleFunc("PATCH /api/projects/{id}/review-groups/{segment}", a.editReviewGroup)
	protected.HandleFunc("POST /api/projects/{id}/review-structure", a.changeReviewStructure)
	protected.HandleFunc("POST /api/projects/{id}/prepare-review", a.prepareReview)
	protected.HandleFunc("PATCH /api/projects/{id}/segments/{segment}", a.edit)
	protected.HandleFunc("PATCH /api/projects/{id}", a.rename)
	protected.HandleFunc("PATCH /api/projects/{id}/archive", a.archive)
	protected.HandleFunc("POST /api/projects/{id}/advance", a.advance)
	protected.HandleFunc("POST /api/projects/{id}/exports", a.export)
	protected.HandleFunc("GET /api/projects/{id}/subtitles/{track}", a.subtitles)
	protected.HandleFunc("PUT /api/projects/{id}/media", a.upload)
	protected.HandleFunc("PUT /api/projects/{id}/media/reimport", a.upload)
	protected.HandleFunc("POST /api/projects/{id}/media/restore", a.restoreMedia)
	protected.HandleFunc("GET /api/projects/{id}/media", a.media)
	protected.HandleFunc("GET /api/projects/{id}/exports/{job}", a.downloadExport)
	protected.HandleFunc("GET /api/projects/{id}/doublages", a.listDubbing)
	protected.HandleFunc("GET /api/projects/{id}/doublages/{job}", a.downloadDubbing)
	protected.HandleFunc("POST /api/projects/{id}/doublages/{job}/cancel", a.cancelDubbing)
	protected.HandleFunc("POST /api/projects/{id}/doublages/{job}/retry", a.retryDubbing)
	protected.HandleFunc("POST /api/projects/{id}/jobs/{job}/cancel", a.cancel)
	protected.HandleFunc("POST /api/projects/{id}/jobs/{job}/retry", a.retry)
	protected.HandleFunc("DELETE /api/projects/{id}", a.delete)
	protected.HandleFunc("GET /api/voice", a.getVoice)
	protected.HandleFunc("PUT /api/voice", a.setVoice)
	protected.HandleFunc("GET /api/personalization", a.getInstructions)
	protected.HandleFunc("PUT /api/personalization", a.setInstructions)
	protected.HandleFunc("GET /api/credentials", a.keyStatus)
	protected.HandleFunc("PUT /api/credentials/{provider}", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Key string `json:"key"`
		}
		e := decode(w, r, &b)
		if e == nil {
			e = a.Store.SetKey(r.Context(), a.Config, who(r).User, r.PathValue("provider"), b.Key)
		}
		if e != nil {
			apiError(w, e)
			return
		}
		w.WriteHeader(204)
	})
	protected.HandleFunc("DELETE /api/credentials/{provider}", func(w http.ResponseWriter, r *http.Request) {
		if e := a.Store.SetKey(r.Context(), a.Config, who(r).User, r.PathValue("provider"), ""); e != nil {
			apiError(w, e)
			return
		}
		w.WriteHeader(204)
	})
	m.Handle("/api/", a.Auth.Protect(protected))
	// Only application routes receive the shell. Missing API/assets stay errors.
	appShell := func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(a.Config.Frontend, "index.html"))
	}
	for _, pattern := range []string{"GET /projets", "GET /projets/{id}", "GET /projets/{id}/{step}", "GET /compte/cles", "GET /compte/personnalisation", "GET /compte/voix"} {
		m.HandleFunc(pattern, appShell)
	}
	m.Handle("/", http.FileServer(http.Dir(a.Config.Frontend)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; media-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		m.ServeHTTP(w, r)
	})
}
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" || len(b.Title) > 300 {
		apiError(w, errors.New("Titre requis (300 caractères maximum)"))
		return
	}
	if b.URL != "" {
		var e error
		b.URL, e = VideoURL(b.URL)
		if e != nil {
			apiError(w, e)
			return
		}
	}
	p := Project{ID: id(), Title: b.Title, URL: b.URL, Stage: "upload", Version: 1, ArabicVersion: 1, Generation: 1, Segments: []Segment{}}
	owner := who(r).User
	// Serialize creation per account, including the duplicate check and job enqueue.
	tx, e := a.Store.DB.Begin(r.Context())
	if e != nil {
		http.Error(w, "Création impossible", 503)
		return
	}
	defer tx.Rollback(r.Context())
	_, e = tx.Exec(r.Context(), "SELECT id FROM users WHERE id=$1 FOR UPDATE", owner)
	if e == nil && b.URL != "" {
		var existing, existingTitle, archived string
		e = tx.QueryRow(r.Context(), `SELECT id, document->>'title', COALESCE(document->>'archived','false') FROM projects
			WHERE owner_id=$1 AND document->>'url'=$2
			ORDER BY (COALESCE(document->>'archived','false') = 'true'), (COALESCE(document->>'media','') <> '') DESC, created_at, id LIMIT 1`, owner, b.URL).Scan(&existing, &existingTitle, &archived)
		if e == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			message := fmt.Sprintf("Ce lien YouTube est déjà utilisé par le projet « %s ». Le titre peut être différent.", existingTitle)
			if archived == "true" {
				message = fmt.Sprintf("Ce lien YouTube est déjà utilisé par le projet archivé « %s ». Vous pouvez le restaurer sans retélécharger la vidéo.", existingTitle)
			}
			jsonOut(w, map[string]string{"code": "duplicate_video", "message": message, "project_id": existing, "project_title": existingTitle, "archived": archived})
			return
		}
		if errors.Is(e, pgx.ErrNoRows) {
			e = nil
		}
	}
	if e != nil {
		http.Error(w, "Création impossible", 503)
		return
	}
	var count int
	if e == nil {
		e = tx.QueryRow(r.Context(), "SELECT count(*) FROM projects WHERE owner_id=$1", owner).Scan(&count)
	}
	if e != nil || count >= 30 {
		apiError(w, errors.New("Limite de 30 projets atteinte ou service indisponible"))
		return
	}
	if b.URL != "" {
		p.Stage = "preparing"
	}
	data, _ := json.Marshal(p)
	_, e = tx.Exec(r.Context(), "INSERT INTO projects(id,owner_id,document) VALUES($1,$2,$3)", p.ID, owner, data)
	if e == nil && b.URL != "" {
		e = enqueue(r.Context(), tx, owner, p, "download")
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		http.Error(w, "Création impossible", 503)
		return
	}
	jsonOut(w, p)
}
func (a *API) edit(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Field   string `json:"field"`
		Text    string `json:"text"`
		Version int64  `json:"version"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	if (b.Field != "arabic" && b.Field != "french") || strings.TrimSpace(b.Text) == "" || len(b.Text) > 16000 {
		apiError(w, errors.New("Texte invalide"))
		return
	}
	p, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		if p.Stage != "arabic" && p.Stage != "review" && p.Stage != "ready" {
			return errors.New("Attendez la fin du traitement")
		}
		for i := range p.Segments {
			s := &p.Segments[i]
			if s.ID != r.PathValue("segment") {
				continue
			}
			if s.Version != b.Version {
				return ErrConflict
			}
			if b.Field == "french" && p.TranslationSource == 0 {
				return errors.New("Traduction absente")
			}
			updateSubtitleText(p, s, b.Field, b.Text)
			return nil
		}
		return ErrMissing
	})
	if e != nil {
		apiError(w, e)
		return
	}
	jsonOut(w, p)
}
func updateSubtitleText(p *Project, s *Segment, field, text string) {
	if (field == "arabic" && s.Arabic == text) || (field == "french" && s.French == text) {
		return
	}
	s.Version++
	p.Version++
	p.ConfirmedReview = 0
	if field == "arabic" {
		s.Arabic = text
		p.ArabicVersion++
		p.ConfirmedArabic = 0
		p.Stage = "arabic"
		if p.TranslationSource > 0 {
			p.Stage = "review"
		}
	} else {
		s.French = text
		if p.Stage == "ready" {
			p.Stage = "review"
		}
	}
}

func (a *API) rename(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title string `json:"title"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	if strings.TrimSpace(b.Title) == "" || len(b.Title) > 300 {
		apiError(w, errors.New("Titre invalide"))
		return
	}
	p, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error { p.Title = b.Title; return nil })
	if e != nil {
		apiError(w, e)
		return
	}
	jsonOut(w, p)
}
func (a *API) advance(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Version int64  `json:"version"`
		Stage   string `json:"stage"`
		Replace bool   `json:"replace_translation"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	p, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		if p.Version != b.Version {
			return ErrConflict
		}
		if e := ValidateSegments(p.Segments); e != nil {
			return e
		}
		switch b.Stage {
		case "keep_translation":
			if p.Stage != "translating" || p.TranslationSource == 0 {
				return ErrConflict
			}
			for _, segment := range p.Segments {
				if strings.TrimSpace(segment.French) == "" {
					return errors.New("Traduction précédente incomplète")
				}
			}
			if _, err := tx.Exec(r.Context(), "UPDATE jobs SET state='cancelled',lease='',lease_until=NULL,message='Traduction précédente conservée' WHERE project_id=$1 AND generation=$2 AND kind='translate' AND state IN ('queued','running','waiting_provider','failed')", p.ID, p.Generation); err != nil {
				return err
			}
			p.Version++
			p.Stage = "review"
			p.ConfirmedReview = 0
			return nil
		case "retranslate":
			if !b.Replace {
				return errors.New("Confirmez le remplacement de la traduction française")
			}
			if p.Stage == "translating" && p.ConfirmedArabic == p.ArabicVersion {
				return nil
			}
			if (p.Stage != "review" && p.Stage != "ready") || p.TranslationSource == 0 {
				return ErrConflict
			}
			p.Version++ // A deliberate new pass must not reuse a previous cancelled job.
			p.ConfirmedArabic = p.ArabicVersion
			p.ConfirmedReview = 0
			p.Stage = "translating"
			return enqueue(r.Context(), tx, who(r).User, *p, "translate")
		case "arabic":
			if p.Stage == "translating" && p.ConfirmedArabic == p.ArabicVersion {
				return nil
			}
			if p.Stage != "arabic" {
				return ErrConflict
			}
			if p.TranslationSource > 0 && !b.Replace {
				complete := true
				for _, segment := range p.Segments {
					if strings.TrimSpace(segment.French) == "" {
						complete = false
					}
				}
				if complete {
					p.ConfirmedArabic = p.ArabicVersion
					p.Stage = "review"
					return nil
				}
			}
			if p.TranslationSource > 0 && !b.Replace {
				return errors.New("La nouvelle traduction remplacera vos retouches françaises. Confirmez ce remplacement.")
			}
			p.ConfirmedArabic = p.ArabicVersion
			p.Stage = "translating"
			return enqueue(r.Context(), tx, who(r).User, *p, "translate")
		case "review":
			if p.Stage == "ready" && p.ConfirmedReview == p.Version {
				return nil
			}
			if p.Stage != "review" || p.TranslationSource == 0 {
				return ErrConflict
			}
			for _, s := range p.Segments {
				if strings.TrimSpace(s.French) == "" {
					return errors.New("Traduction incomplète")
				}
			}
			p.ConfirmedReview = p.Version
			p.Stage = "ready"
			return nil
		default:
			return errors.New("Étape invalide")
		}
	})
	if e != nil {
		apiError(w, e)
		return
	}
	jsonOut(w, p)
}
func (a *API) export(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Version int64  `json:"version"`
		Track   string `json:"track"`
		Quality string `json:"quality"`
		Dub     bool   `json:"dub"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	if b.Dub && !a.Config.dubbingAvailable() {
		apiError(w, errors.New("Le doublage n’est pas encore qualifié sur ce serveur. Vous pouvez créer la vidéo avec l’audio original."))
		return
	}
	if b.Dub && b.Track != "fr" {
		apiError(w, errors.New("Le doublage nécessite les sous-titres français"))
		return
	}
	if (b.Track != "ar" && b.Track != "fr") || (b.Quality != "low" && b.Quality != "high") {
		apiError(w, errors.New("Export invalide"))
		return
	}
	p, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		if p.Version != b.Version {
			return ErrConflict
		}
		if p.Stage != "ready" || p.ConfirmedReview != p.Version {
			return errors.New("Terminez la relecture avant l’export")
		}
		if b.Dub {
			parts, err := dubbingParagraphs(p.Segments)
			longCandidate := a.Config.directDubbingAvailable()
			if longCandidate && p.Duration > maxDubbingSourceMS {
				return errors.New("Le doublage accepte les vidéos de 2 heures maximum.")
			}
			if err != nil || (!longCandidate && !validShortDubbingPlan(parts, p.Duration)) || (longCandidate && (len(parts) == 0 || p.Duration <= 0)) {
				return errors.New("Ce projet ne correspond pas aux limites de l’essai de doublage.")
			}
			// For a recoverable YouTube source the original export restores the
			// media first; the direct queue cannot claim until that export succeeds.
			recoverable := longCandidate && p.Media == "" && p.URL != "" && !p.MediaUploaded
			if !recoverable {
				if !strings.HasSuffix(p.Media, ".mp4") || !safeID.MatchString(strings.TrimSuffix(p.Media, ".mp4")) {
					return errors.New("La vidéo doit être disponible pour l’essai de doublage.")
				}
				info, err := os.Lstat(storagePath(a.Config.Storage, p.Media))
				limit := int64(32 << 20)
				if longCandidate {
					limit = MaxMediaBytes
				}
				if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
					return errors.New("La vidéo dépasse les limites de l’essai de doublage.")
				}
			}
		}
		kind := "export_" + b.Track + "_" + b.Quality
		if err := guardMediaRecovery(r.Context(), tx, *p, kind, ""); err != nil {
			return err
		}
		if p.Media == "" && (p.URL == "" || p.MediaUploaded) {
			return errors.New("Réimportez la vidéo originale pour créer une vidéo sous-titrée. Les exports SRT restent disponibles.")
		}
		input, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `UPDATE jobs SET state='queued',progress=0,message='',attempts=0,media_attempt=media_attempt+1,input=$5,next_attempt_at=now(),updated_at=now() WHERE project_id=$1 AND kind=$2 AND source_version=$3 AND generation=$4 AND state='expired'`, p.ID, kind, p.Version, p.Generation, input); err != nil {
			return err
		}
		if err = enqueue(r.Context(), tx, who(r).User, *p, kind); err != nil {
			return err
		}
		if b.Dub {
			var original string
			if err = tx.QueryRow(r.Context(), `SELECT id FROM jobs WHERE project_id=$1 AND owner_id=$2 AND kind=$3 AND source_version=$4 AND generation=$5`, p.ID, who(r).User, kind, p.Version, p.Generation).Scan(&original); err != nil {
				return err
			}
			voice := defaultVoice
			err = tx.QueryRow(r.Context(), "SELECT voice_id FROM voice_preferences WHERE owner_id=$1", who(r).User).Scan(&voice)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			recipe := dubbingRecipe
			if a.Config.directDubbingAvailable() {
				recipe = directDubbingRecipe
			}
			return enqueueDubbingRecipe(r.Context(), tx, who(r).User, *p, original, voice, b.Quality, recipe)
		}
		return nil
	})
	if e != nil {
		apiError(w, e)
		return
	}
	jsonOut(w, p)
}
func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > MaxMediaBytes {
		http.Error(w, "La vidéo dépasse la limite de 1 Gio.", http.StatusRequestEntityTooLarge)
		return
	}
	owner, pid := who(r).User, r.PathValue("id")
	restoring := strings.HasSuffix(r.URL.Path, "/reimport")
	// Reserve disk budget across upload processes; lock is released even on interrupted uploads.
	conn, e := a.Store.DB.Acquire(r.Context())
	if e != nil {
		http.Error(w, "Import indisponible", 503)
		return
	}
	defer conn.Release()
	var locked bool
	e = conn.QueryRow(r.Context(), "SELECT pg_try_advisory_lock(91372611)").Scan(&locked)
	if e != nil || !locked {
		http.Error(w, "Un import est en cours. Réessayez dans un instant.", 429)
		return
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, "SELECT pg_advisory_unlock(91372611)"); err != nil {
			// Never return a session with an advisory lock to the pool.
			conn.Conn().Close(unlockCtx)
		}
	}()
	// Reserve the project throughout the streamed upload, before a prepare job
	// exists. Other tabs must not start a restore/export during that interval.
	e = conn.QueryRow(r.Context(), "SELECT pg_try_advisory_lock(hashtextextended($1,91372612))", pid).Scan(&locked)
	if e != nil || !locked {
		apiError(w, ErrConflict)
		return
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, "SELECT pg_advisory_unlock(hashtextextended($1,91372612))", pid); err != nil {
			conn.Conn().Close(unlockCtx)
		}
	}()
	var generation int64
	_, e = a.Store.Mutate(r.Context(), owner, pid, func(p *Project, tx pgx.Tx) error {
		if restoring {
			if !p.MediaExpired || p.Media != "" || len(p.Segments) == 0 || (p.Stage != "ready" && p.Stage != "review" && p.Stage != "arabic") {
				return ErrConflict
			}
			var active bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM jobs WHERE project_id=$1 AND state IN ('queued','running','waiting_provider'))", pid).Scan(&active); err != nil {
				return err
			}
			if active {
				return errors.New("Attendez la fin du traitement avant de réimporter la vidéo")
			}
			p.Generation++
			generation = p.Generation
			return nil
		}
		if p.Media != "" || len(p.Segments) > 0 {
			return errors.New("Ce projet possède déjà une vidéo")
		}
		// The project row lock serializes this choice with retry/cancel and publication.
		var active, fallback bool
		e := tx.QueryRow(r.Context(), `SELECT
			EXISTS(SELECT 1 FROM jobs WHERE project_id=$1 AND generation=$2 AND kind IN ('download','prepare') AND state IN ('queued','running','waiting_provider')),
			EXISTS(SELECT 1 FROM jobs WHERE project_id=$1 AND generation=$2 AND kind IN ('download','prepare') AND state IN ('failed','cancelled'))`, pid, p.Generation).Scan(&active, &fallback)
		if e != nil {
			return e
		}
		if active || (p.Stage != "upload" && !fallback) {
			return fmt.Errorf("%w : annulez le traitement en cours avant d’importer un fichier", ErrConflict)
		}
		p.Generation++
		p.Version++
		p.Stage = "upload"
		generation = p.Generation
		_, e = tx.Exec(r.Context(), "UPDATE jobs SET state='cancelled',lease='' WHERE project_id=$1 AND state IN ('queued','running','waiting_provider','failed')", pid)
		return e
	})
	if e != nil {
		apiError(w, e)
		return
	}
	if e = storageRoom(a.Config.Storage, MaxMediaBytes); e != nil {
		apiError(w, e)
		return
	}
	name := id()
	path := storagePath(a.Config.Storage, name)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		http.Error(w, "Stockage indisponible", 503)
		return
	}
	keep := false
	defer func() {
		f.Close()
		if !keep {
			os.Remove(path)
		}
	}()
	digest := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, digest), http.MaxBytesReader(w, r.Body, MaxMediaBytes))
	if e != nil || n < 16 {
		apiError(w, errors.New("Import incomplet ou supérieur à 1 Gio. Réessayez avec une vidéo plus petite."))
		return
	}
	if e = f.Sync(); e != nil {
		http.Error(w, "Stockage indisponible", 503)
		return
	}
	f.Close()
	p, e := a.Store.Mutate(r.Context(), owner, pid, func(p *Project, tx pgx.Tx) error {
		if p.Generation != generation {
			return ErrConflict
		}
		checksum := hex.EncodeToString(digest.Sum(nil))
		if restoring && p.SourceSHA256 != "" && p.SourceSHA256 != checksum {
			return errors.New("Ce fichier ne correspond pas à la vidéo importée initialement. Réimportez le fichier original ; vos textes sont conservés.")
		}
		if !restoring {
			p.SourceSHA256 = checksum
		}
		kind := "prepare"
		if restoring {
			kind = "restore_prepare"
		} else {
			p.Stage = "preparing"
		}
		input := *p
		input.Media = name
		input.SourceSHA256 = checksum
		return enqueue(r.Context(), tx, owner, input, kind)
	})
	if e != nil {
		apiError(w, e)
		return
	}
	keep = true
	jsonOut(w, p)
}
func storageRoom(root string, reserve int64) error {
	var stats syscall.Statfs_t
	if e := syscall.Statfs(root, &stats); e != nil {
		return e
	}
	if int64(stats.Bavail)*int64(stats.Bsize) < reserve+2*1024*1024*1024 {
		return errors.New("Espace disque insuffisant")
	}
	var size int64
	e := filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, e := entry.Info()
			if e != nil {
				return e
			}
			size += info.Size()
		}
		return nil
	})
	if e != nil {
		return e
	}
	if size+reserve > MaxStorageBytes {
		return errors.New("Stockage du service plein ; contactez l’administrateur")
	}
	return nil
}
func (a *API) media(w http.ResponseWriter, r *http.Request) {
	p, e := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
	if e != nil {
		apiError(w, e)
		return
	}
	if p.Media == "" {
		apiError(w, ErrMissing)
		return
	}
	servePrivate(w, r, storagePath(a.Config.Storage, p.Media), "")
}
func servePrivate(w http.ResponseWriter, r *http.Request, path, filename string) {
	f, e := os.Open(path)
	if e != nil {
		apiError(w, ErrMissing)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		apiError(w, ErrMissing)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	if filename != "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	}
	http.ServeContent(w, r, "video.mp4", st.ModTime(), f)
}
func (a *API) downloadExport(w http.ResponseWriter, r *http.Request) {
	p, e := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
	if e != nil {
		apiError(w, e)
		return
	}
	var state string
	e = a.Store.DB.QueryRow(r.Context(), "SELECT state FROM jobs WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND kind LIKE 'export_%'", r.PathValue("job"), p.ID, who(r).User).Scan(&state)
	if e != nil || state != "succeeded" {
		apiError(w, ErrMissing)
		return
	}
	servePrivate(w, r, storagePath(a.Config.Storage, r.PathValue("job")+".mp4"), exportFilename(p.Title))
}

func (a *API) listDubbing(w http.ResponseWriter, r *http.Request) {
	owner, pid := who(r).User, r.PathValue("id")
	if _, err := a.Store.Get(r.Context(), owner, pid); err != nil {
		apiError(w, err)
		return
	}
	jobs, err := a.Store.DubbingJobs(r.Context(), owner, pid)
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, jobs)
}

// downloadDubbing is private and version-fenced. It does not enqueue or
// activate dubbing; the export API still rejects unqualified requests.
func (a *API) downloadDubbing(w http.ResponseWriter, r *http.Request) {
	p, err := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	var recipe string
	err = a.Store.DB.QueryRow(r.Context(), `SELECT recipe FROM dubbing_jobs WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND state='succeeded' AND source_version=$4 AND generation=$5`, r.PathValue("job"), p.ID, who(r).User, p.Version, p.Generation).Scan(&recipe)
	if err != nil {
		apiError(w, ErrMissing)
		return
	}
	if isDirectDubbingRecipe(recipe) {
		if !a.Config.dubbingAvailable() || a.Config.DubbingQuarantine == "" {
			apiError(w, ErrMissing)
			return
		}
		var remote string
		err = a.Store.DB.QueryRow(r.Context(), `SELECT u.remote_job_id FROM dubbing_publications u JOIN dubbing_jobs d ON d.id=u.dubbing_job_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 AND d.project_id=$2 AND d.owner_id=$3 AND d.state='succeeded' AND u.state='committed' AND u.owner_id=d.owner_id AND u.project_id=d.project_id AND u.source_version=d.source_version AND u.generation=d.generation AND (p.document->>'version')::bigint=d.source_version AND (p.document->>'generation')::bigint=d.generation AND p.document->'media_identity'->>'sha256'=u.source_sha256`, r.PathValue("job"), p.ID, who(r).User).Scan(&remote)
		if err != nil || !safeID.MatchString(remote) {
			apiError(w, ErrMissing)
			return
		}
		f, err := openQuarantinedRender(a.Config.DubbingQuarantine, remote)
		if err != nil {
			apiError(w, ErrMissing)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			apiError(w, ErrMissing)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": exportFilename(p.Title + " - doublage français")}))
		http.ServeContent(w, r, "video.mp4", st.ModTime(), f)
		return
	}
	servePrivate(w, r, storagePath(a.Config.Storage, r.PathValue("job")+".mp4"), exportFilename(p.Title+" - doublage français"))
}

func (a *API) retryDubbing(w http.ResponseWriter, r *http.Request) {
	if !a.Config.dubbingAvailable() {
		apiError(w, errors.New("Service de doublage indisponible"))
		return
	}
	jobID, err := a.Store.RetryDubbing(r.Context(), who(r).User, r.PathValue("id"), r.PathValue("job"))
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, map[string]string{"job_id": jobID})
}

// cancelDubbing records intent; the isolated worker waits for remote terminal
// state and reconciles the operation before acknowledging its cleanup.
func (a *API) cancelDubbing(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.CancelDubbing(r.Context(), who(r).User, r.PathValue("id"), r.PathValue("job")); err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	_, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		tag, e := tx.Exec(r.Context(), "UPDATE jobs SET state='cancelled',lease='',message='Traitement annulé' WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND state IN ('queued','running','waiting_provider')", r.PathValue("job"), p.ID, who(r).User)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return ErrMissing
		}
		return nil
	})
	if e != nil {
		apiError(w, e)
		return
	}
	w.WriteHeader(204)
}
func (a *API) retry(w http.ResponseWriter, r *http.Request) {
	_, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		var kind string
		if err := tx.QueryRow(r.Context(), "SELECT kind FROM jobs WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND generation=$4", r.PathValue("job"), p.ID, who(r).User, p.Generation).Scan(&kind); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrConflict
			}
			return err
		}
		if err := guardMediaRecovery(r.Context(), tx, *p, kind, r.PathValue("job")); err != nil {
			return err
		}
		tag, e := tx.Exec(r.Context(), "UPDATE jobs SET progress=CASE WHEN state IN ('failed','cancelled') AND (kind IN ('prepare','download') OR kind LIKE 'export_%' OR kind LIKE 'restore_%') THEN 0 ELSE progress END,media_attempt=media_attempt+CASE WHEN state IN ('failed','cancelled') THEN 1 ELSE 0 END,state='queued',next_attempt_at=now(),attempts=0,text_failures=0,text_epoch=text_epoch+1,message='' WHERE id=$1 AND project_id=$2 AND owner_id=$3 AND state IN ('failed','cancelled','waiting_provider') AND generation=$4 AND (kind LIKE 'export_%' OR kind LIKE 'restore_%' OR source_version=$5)", r.PathValue("job"), p.ID, who(r).User, p.Generation, p.Version)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
		return nil
	})
	if e != nil {
		apiError(w, e)
		return
	}
	w.WriteHeader(204)
}
func (a *API) archive(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Archived *bool `json:"archived"`
	}
	if e := decode(w, r, &b); e != nil {
		apiError(w, e)
		return
	}
	if b.Archived == nil {
		apiError(w, errors.New("Choix d’archivage requis"))
		return
	}
	p, e := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		// Organization only: preserve versions, in-flight jobs, media and edits.
		p.Archived = *b.Archived
		return nil
	})
	if e != nil {
		apiError(w, e)
		return
	}
	jsonOut(w, p)
}
func (a *API) delete(w http.ResponseWriter, r *http.Request) {
	tag, e := a.Store.DB.Exec(r.Context(), "DELETE FROM projects WHERE id=$1 AND owner_id=$2", r.PathValue("id"), who(r).User)
	if e != nil {
		http.Error(w, "Suppression impossible", 503)
		return
	}
	if tag.RowsAffected() == 0 {
		apiError(w, ErrMissing)
		return
	}
	w.WriteHeader(204)
}
func (a *API) keyStatus(w http.ResponseWriter, r *http.Request) {
	rows, e := a.Store.DB.Query(r.Context(), "SELECT provider FROM credentials WHERE owner_id=$1", who(r).User)
	if e != nil {
		http.Error(w, "Lecture impossible", 503)
		return
	}
	defer rows.Close()
	out := map[string]bool{"openrouter": false, "groq": false}
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil && (p == "openrouter" || p == "groq") {
			out[p] = true
		}
	}
	jsonOut(w, out)
}

// Server timeouts also bound slow uploads; provider jobs run outside HTTP requests.
func HTTPServer(addr string, h http.Handler) *http.Server {
	// Bound headers while allowing SSO session/CSRF cookies forwarded by the gateway.
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, WriteTimeout: 10 * time.Minute, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 * 1024}
}

func (a *API) restoreMedia(w http.ResponseWriter, r *http.Request) {
	p, err := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		if p.Media != "" {
			return nil
		}
		if !p.MediaExpired || p.URL == "" || p.MediaUploaded || len(p.Segments) == 0 {
			return ErrConflict
		}
		var active bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM jobs WHERE project_id=$1 AND state IN ('queued','running','waiting_provider'))", p.ID).Scan(&active); err != nil {
			return err
		}
		if active {
			return errors.New("La récupération de la vidéo attend la fin du traitement en cours")
		}
		if err := guardMediaRecovery(r.Context(), tx, *p, "restore_download", ""); err != nil {
			return err
		}
		p.Generation++
		return enqueue(r.Context(), tx, who(r).User, *p, "restore_download")
	})
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, p)
}

// Called with the project row locked by Store.Mutate: competing tabs cannot
// enqueue/retry an export and a separate recovery at the same time.
// An export may still restore its own expired source when no recovery is active.
func guardMediaRecovery(ctx context.Context, tx pgx.Tx, p Project, kind, jobID string) error {
	restoring := strings.HasPrefix(kind, "restore_")
	if !restoring && !strings.HasPrefix(kind, "export_") {
		return nil
	}
	var available bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,91372612))", p.ID).Scan(&available); err != nil {
		return err
	}
	if !available {
		return fmt.Errorf("%w : attendez la fin de l’import de la vidéo", ErrConflict)
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM jobs
      WHERE project_id=$1 AND generation=$2 AND id<>$3
      AND state IN ('queued','running','waiting_provider')
      AND (kind IN ('restore_download','restore_prepare') OR
        (kind LIKE 'export_%' AND ($4 OR kind<>$5 OR source_version<>$6))))`, p.ID, p.Generation, jobID, restoring, kind, p.Version).Scan(&active)
	if err != nil {
		return err
	}
	if active {
		return fmt.Errorf("%w : attendez la fin de la récupération ou de la création vidéo en cours", ErrConflict)
	}
	return nil
}
