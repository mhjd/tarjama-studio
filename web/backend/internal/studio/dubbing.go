package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const legacyDubbingRecipe = "qwen-base17-q4-fr03-whisper-base-s1-v1"
const dubbingRecipe = "qwen-base17-q4-fr03-whisper-base-s1-window-v2"
const legacyDirectDubbingRecipe = "qwen-base17-q4-fr03-whisper-base-s1-direct-v1"
const directDubbingRecipe = "qwen-base17-q4-fr03-whisper-base-s1-direct-v2"

func isDirectDubbingRecipe(recipe string) bool {
	return recipe == directDubbingRecipe || recipe == legacyDirectDubbingRecipe
}

const defaultVoice = "4482"

type Voice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Reference   string `json:"reference"`
	License     string `json:"license"`
}

// Provisional shortlist from the owner's auditions; not a claim of VPS clone QA.
var voices = []Voice{
	{"4482", "Classique", "Une voix sobre et passe-partout.", "4482_3103_000063-0001_enhanced.wav", "CC-BY-4.0"},
	{"1770", "Expressive", "Une voix avec davantage de personnalité.", "1770_1028_000036-0002_enhanced.wav", "CC-BY-4.0"},
	{"6318", "Timbre marqué", "Une autre couleur de voix.", "6318_7016_000027-0002_enhanced.wav", "CC-BY-4.0"},
}

func validVoice(id string) bool {
	for _, v := range voices {
		if v.ID == id {
			return true
		}
	}
	return false
}
func (s *Store) voice(ctx context.Context, owner string) (string, error) {
	id := defaultVoice
	err := s.DB.QueryRow(ctx, "SELECT voice_id FROM voice_preferences WHERE owner_id=$1", owner).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultVoice, nil
	}
	return id, err
}
func (a *API) getVoice(w http.ResponseWriter, r *http.Request) {
	id, err := a.Store.voice(r.Context(), who(r).User)
	if err != nil {
		apiError(w, err)
		return
	}
	// Activation deliberately blocked until the isolated runtime and all three
	// cloned voices are qualified. A client flag cannot enable an unqualified model.
	available := a.Config.dubbingAvailable()
	message := ""
	if !available {
		message = "Le doublage est en cours de qualification sur le serveur."
	}
	jsonOut(w, map[string]any{"voice_id": id, "voices": voices, "available": available, "message": message})
}
func (a *API) setVoice(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID string `json:"voice_id"`
	}
	if err := decode(w, r, &b); err != nil {
		apiError(w, err)
		return
	}
	if !validVoice(b.ID) {
		apiError(w, errors.New("Choisissez une des trois voix proposées"))
		return
	}
	_, err := a.Store.DB.Exec(r.Context(), "INSERT INTO voice_preferences(owner_id,voice_id) VALUES($1,$2) ON CONFLICT(owner_id) DO UPDATE SET voice_id=excluded.voice_id", who(r).User, b.ID)
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, b)
}

type DubbingParagraph struct {
	IDs          []string `json:"ids"`
	Start        int64    `json:"start_ms"`
	End          int64    `json:"end_ms"`
	Text         string   `json:"text"`
	DisplayText  string   `json:"display_text,omitempty"`
	SpeechPolicy string   `json:"speech_policy,omitempty"`
}

var paragraphAbbreviation = regexp.MustCompile(`(?i)\b(M|Mme|Mlle|Dr|Pr|St|Ste|etc|cf|ex|av|apr|p|pp)\.$`)
var paragraphInitials = regexp.MustCompile(`(?:\b[A-Z]\.){2,}$`)
var trailingReference = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

func spokenSentenceEnd(text string) bool {
	text = trailingReference.ReplaceAllString(strings.TrimSpace(text), "")
	text = strings.TrimRight(text, " \"'»”’)]}")
	return strings.ContainsAny(lastRune(text), ".!?؟") && !strings.HasSuffix(text, "...") && !paragraphAbbreviation.MatchString(text) && !paragraphInitials.MatchString(text)
}
func lastRune(s string) string { r, _ := utf8.DecodeLastRuneInString(s); return string(r) }

// Conservative port of 3a57a42:web/cli/tts_export.py:paragraphs. Sentence
// boundaries group vocal takes only; S1 continues to govern the short captions.
func dubbingParagraphs(segments []Segment) ([]DubbingParagraph, error) {
	if err := ValidateSegments(segments); err != nil {
		return nil, err
	}
	sentences := [][]Segment{}
	pending := []Segment{}
	pendingChars := 0
	for _, s := range segments {
		if strings.TrimSpace(s.French) == "" {
			return nil, errors.New("Traduction incomplète")
		}
		segmentChars := utf8.RuneCountInString(strings.Join(strings.Fields(s.French), " "))
		if s.End-s.Start > 60000 || segmentChars > 4000 {
			return nil, errors.New("Un segment dépasse la longueur sûre pour le doublage")
		}
		// Preserve sentences where possible, but a long unpunctuated passage
		// must be split at a known segment boundary before the executor limit.
		if len(pending) > 0 && (s.End-pending[0].Start > 60000 || pendingChars+1+segmentChars > 4000) {
			sentences = append(sentences, pending)
			pending = nil
			pendingChars = 0
		}
		if len(pending) > 0 {
			pendingChars++
		}
		pending = append(pending, s)
		pendingChars += segmentChars
		if spokenSentenceEnd(s.French) {
			sentences = append(sentences, pending)
			pending = nil
			pendingChars = 0
		}
	}
	if len(pending) > 0 {
		sentences = append(sentences, pending)
	}
	out := []DubbingParagraph{}
	group := []Segment{}
	emit := func() error {
		if len(group) == 0 {
			return nil
		}
		p := DubbingParagraph{Start: group[0].Start, End: group[len(group)-1].End, IDs: []string{}}
		texts := []string{}
		for _, s := range group {
			p.IDs = append(p.IDs, s.ID)
			texts = append(texts, strings.Join(strings.Fields(s.French), " "))
		}
		p.Text = strings.Join(texts, " ")
		spoken := respectSpeechText(p.Text)
		var rowTokens []string
		for _, row := range group {
			rowTokens = append(rowTokens, dubbingTokens(respectSpeechText(row.French))...)
		}
		if strings.Join(rowTokens, " ") != strings.Join(dubbingTokens(spoken), " ") {
			return errors.New("Une annotation de respect est coupée entre segments ; vérifiez les parenthèses")
		}
		if spoken == "" || len(dubbingTokens(spoken)) == 0 {
			return errors.New("Paragraphe sans parole après les marques de respect")
		}
		if spoken != p.Text {
			p.DisplayText, p.Text, p.SpeechPolicy = p.Text, spoken, respectSpeechPolicy
		}
		if utf8.RuneCountInString(p.Text) > 4000 {
			return errors.New("Une phrase dépasse la longueur sûre pour le doublage ; vérifiez sa ponctuation")
		}
		out = append(out, p)
		group = nil
		return nil
	}
	chars := func(rows []Segment) int {
		n := 0
		for _, s := range rows {
			n += utf8.RuneCountInString(s.French) + 1
		}
		return n
	}
	for _, sentence := range sentences {
		if len(group) > 0 && (sentence[0].Start-group[len(group)-1].End >= 1500 || sentence[len(sentence)-1].End-group[0].Start > 60000 || chars(group)+chars(sentence) > 700) {
			if err := emit(); err != nil {
				return nil, err
			}
		}
		group = append(group, sentence...)
		if group[len(group)-1].End-group[0].Start >= 60000 || chars(group) >= 700 {
			if err := emit(); err != nil {
				return nil, err
			}
		}
	}
	if err := emit(); err != nil {
		return nil, err
	}
	return out, nil
}

type DubbingJob struct {
	ID               string `json:"id"`
	State            string `json:"state"`
	Voice            string `json:"voice_id"`
	Version          int64  `json:"source_version"`
	Generation       int64  `json:"generation"`
	Quality          string `json:"quality"`
	Message          string `json:"message"`
	Completed        int    `json:"completed_units"`
	RecoveryPrepared bool   `json:"recovery_prepared,omitempty"`
	PreparedPassages int    `json:"prepared_passages,omitempty"`
	TotalPassages    int    `json:"total_passages,omitempty"`
	Estimate         *int64 `json:"remaining_seconds"`
	EstimateScope    string `json:"estimate_scope,omitempty"`
	RetryAvailable   bool   `json:"retry_available,omitempty"`
}

func (s *Store) DubbingJobs(ctx context.Context, owner, pid string) ([]DubbingJob, error) {
	rows, err := s.DB.Query(ctx, `SELECT d.id,d.state,d.voice_id,d.source_version,d.generation,d.quality,d.message,(SELECT count(*) FROM dubbing_units u WHERE u.job_id=d.id),(EXISTS(SELECT 1 FROM dubbing_recoveries r WHERE r.job_id=d.id AND r.owner_id=d.owner_id AND r.project_id=d.project_id) OR EXISTS(SELECT 1 FROM dubbing_memory_retries r WHERE r.job_id=d.id))  ,
CASE WHEN d.state IN ('queued','running') THEN d.recipe END,
CASE WHEN d.state IN ('queued','running') THEN d.input->'paragraphs' END,
CASE WHEN d.state IN ('queued','running') THEN d.input#>>'{project,duration_ms}' END,
d.state='failed' AND EXISTS(SELECT 1 FROM jobs j WHERE j.id=d.original_job AND j.owner_id=d.owner_id AND j.project_id=d.project_id AND j.state='succeeded')
FROM dubbing_jobs d WHERE d.owner_id=$1 AND d.project_id=$2 ORDER BY d.created_at,d.id`, owner, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DubbingJob{}
	type activeJob struct {
		index            int
		recipe, duration *string
		paragraphs       []byte
	}
	var active []activeJob
	for rows.Next() {
		var j DubbingJob
		item := activeJob{index: len(out)}
		if err = rows.Scan(&j.ID, &j.State, &j.Voice, &j.Version, &j.Generation, &j.Quality, &j.Message, &j.Completed, &j.RecoveryPrepared, &item.recipe, &item.paragraphs, &item.duration, &j.RetryAvailable); err != nil {
			return nil, err
		}
		out = append(out, j)
		if item.recipe != nil && len(item.paragraphs) > 0 {
			active = append(active, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, item := range active {
		var paragraphs []DubbingParagraph
		if json.Unmarshal(item.paragraphs, &paragraphs) != nil {
			continue
		}
		var duration int64
		if item.duration != nil {
			duration, _ = strconv.ParseInt(*item.duration, 10, 64)
		}
		if err := s.populateDubbingProgress(ctx, owner, &out[item.index], *item.recipe, duration, paragraphs); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Internal preparation only until the isolated executor is qualified; no API
// can currently request this queue or cause a model download/generation.
func enqueueDubbing(ctx context.Context, tx pgx.Tx, owner string, p Project, original, voice, quality string) error {
	return enqueueDubbingRecipe(ctx, tx, owner, p, original, voice, quality, dubbingRecipe)
}

func enqueueDubbingRecipe(ctx context.Context, tx pgx.Tx, owner string, p Project, original, voice, quality, recipe string) error {
	if !validVoice(voice) || (quality != "low" && quality != "high") {
		return errors.New("Doublage invalide")
	}
	if recipe != dubbingRecipe && recipe != directDubbingRecipe {
		return errors.New("Recette de doublage invalide")
	}
	var parentOK bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM jobs WHERE id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND kind=$6)", original, owner, p.ID, p.Version, p.Generation, "export_fr_"+quality).Scan(&parentOK); err != nil {
		return err
	}
	if !parentOK {
		return ErrMissing
	}
	paragraphs, err := dubbingParagraphs(p.Segments)
	if err != nil {
		return err
	}
	input, err := json.Marshal(struct {
		Project    Project            `json:"project"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}{p, paragraphs})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_jobs(id,project_id,owner_id,original_job,source_version,generation,voice_id,quality,recipe,input)
	SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10 WHERE NOT EXISTS(
		SELECT 1 FROM dubbing_jobs WHERE project_id=$2 AND source_version=$5 AND generation=$6 AND voice_id=$7 AND quality=$8
	) ON CONFLICT DO NOTHING`, id(), p.ID, owner, original, p.Version, p.Generation, voice, quality, recipe, input)
	if err != nil {
		return err
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT owner_id=$2 AND original_job=$3 AND recipe=$7 FROM dubbing_jobs WHERE project_id=$1 AND source_version=$4 AND generation=$5 AND voice_id=$6 AND quality=$8 ORDER BY created_at DESC,id DESC LIMIT 1`, p.ID, owner, original, p.Version, p.Generation, voice, recipe, quality).Scan(&same)
	if err != nil || !same {
		return ErrConflict
	}
	return nil
}
