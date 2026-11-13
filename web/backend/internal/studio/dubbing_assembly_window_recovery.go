package studio

// Explicit qualification-only retry of a reviewed failed extraction window.
// It neither runs models nor ACKs/rewrites the failed remote operation.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"syscall"

	"github.com/jackc/pgx/v5"
)

type assemblyWindowRecoveryRequest struct {
	Job, Token, FailedRemote, DiagnosticSHA, ProfileSHA string
	CheckpointRoot, SourceRoot, VADRoot                 string
}

func assemblyRetryKey(old, token string) string {
	sum := sha256.Sum256([]byte("reviewed-source-window-v1/" + old + "/" + token))
	return "source-retry-" + hex.EncodeToString(sum[:])
}

func sourceWindowOperationKey(base, pin, manifest string) string {
	sum := sha256.Sum256([]byte(sourceWindowProfile + "/" + base + "/" + pin + "/" + manifest))
	return "source-" + hex.EncodeToString(sum[:])
}

func (s *Store) assemblyWindowRetryKey(ctx context.Context, w DubbingWork, canonical, pin, manifest string) (string, error) {
	var retry, job, storedPin, storedManifest, sha string
	var version, generation int64
	err := s.DB.QueryRow(ctx, `SELECT retry_key,job_id,pin_id,manifest_sha256,source_sha256,source_version,generation FROM dubbing_assembly_window_recoveries WHERE failed_key=$1`, canonical).Scan(&retry, &job, &storedPin, &storedManifest, &sha, &version, &generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return canonical, nil
	}
	if err != nil {
		return "", err
	}
	if w.Phase != "assemble" || w.Ordinal != len(w.Paragraphs) || job != w.ID || storedPin != pin || storedManifest != manifest || w.Project.MediaIdentity == nil || sha != w.Project.MediaIdentity.SHA256 || version != w.Version || generation != w.Generation || !safeID.MatchString(retry) {
		return "", ErrConflict
	}
	return retry, nil
}

func loadAssemblyRecoveryWork(ctx context.Context, tx pgx.Tx, job string) (DubbingWork, string, error) {
	var w DubbingWork
	var state, lease string
	var idle, original bool
	var raw, currentRaw []byte
	err := tx.QueryRow(ctx, `SELECT d.id,d.owner_id,d.project_id,d.source_version,d.generation,d.voice_id,d.quality,d.recipe,d.state,d.lease,d.lease_until IS NULL,d.input,p.document,EXISTS(SELECT 1 FROM jobs o WHERE o.id=d.original_job AND o.owner_id=d.owner_id AND o.project_id=d.project_id AND o.source_version=d.source_version AND o.generation=d.generation AND o.state='succeeded') FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 FOR UPDATE OF d,p`, job).Scan(&w.ID, &w.Owner, &w.ProjectID, &w.Version, &w.Generation, &w.Voice, &w.Quality, &w.Recipe, &state, &lease, &idle, &raw, &currentRaw, &original)
	if err != nil {
		return w, state, err
	}
	var snapshot struct {
		Project    Project            `json:"project"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}
	if json.Unmarshal(raw, &snapshot) != nil || json.Unmarshal(currentRaw, &w.Project) != nil || !original || lease != "" || !idle || !isDirectDubbingRecipe(w.Recipe) || !currentMediaIdentity(w.Project) || w.Project.ID != w.ProjectID || w.Project.Version != w.Version || w.Project.Generation != w.Generation {
		return w, state, ErrConflict
	}
	paragraphs, e := dubbingParagraphs(w.Project.Segments)
	if e != nil || !reflect.DeepEqual(paragraphs, snapshot.Paragraphs) || len(paragraphs) != 91 || snapshot.Project.ID != w.Project.ID || snapshot.Project.Version != w.Version || snapshot.Project.Generation != w.Generation || snapshot.Project.Media != w.Project.Media || !reflect.DeepEqual(snapshot.Project.MediaIdentity, w.Project.MediaIdentity) {
		return w, state, ErrConflict
	}
	w.Paragraphs, w.Ordinal, w.Phase = paragraphs, 91, "assemble"
	err = tx.QueryRow(ctx, `SELECT retry_ordinal,retry_phase,retry_token FROM dubbing_recoveries WHERE job_id=$1`, job).Scan(&w.RecoveryOrdinal, &w.RecoveryPhase, &w.RecoveryToken)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return w, state, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (ordinal,phase) ordinal,phase,retry_token FROM (
 SELECT ordinal,phase,retry_token,created_at,1 priority FROM dubbing_memory_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,0 priority FROM dubbing_exit1_private_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,2 priority FROM dubbing_second_private_retries WHERE job_id=$1
 ) r ORDER BY ordinal,phase,priority DESC,created_at DESC`, job)
	if err != nil {
		return w, state, err
	}
	w.MemoryRetryTokens = make(map[recoveryUnit]string)
	for rows.Next() {
		var unit recoveryUnit
		var token string
		if err = rows.Scan(&unit.Ordinal, &unit.Phase, &token); err != nil {
			break
		}
		if unit.Ordinal < 0 || unit.Ordinal >= 91 || (unit.Phase != "synthesize" && unit.Phase != "align") || !pinIDPattern.MatchString(token) {
			err = ErrConflict
			break
		}
		w.MemoryRetryTokens[unit] = token
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	return w, state, err
}

func (s *Store) prepareAssemblyWindowRecovery(ctx context.Context, client *IsolatedClient, r assemblyWindowRecoveryRequest) error {
	if s == nil || s.DB == nil || client == nil || !pinIDPattern.MatchString(r.Job) || !pinIDPattern.MatchString(r.Token) || !safeID.MatchString(r.FailedRemote) || !validSHA(r.DiagnosticSHA) || !validSHA(r.ProfileSHA) {
		return ErrConflict
	}
	for _, root := range []string{r.CheckpointRoot, r.SourceRoot, r.VADRoot} {
		if candidateDirectory(root) != nil {
			return ErrConflict
		}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var database, schema string
	if err = tx.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&database, &schema); err != nil || database != "qualification" || !recoverySchemaPattern.MatchString(schema) {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(91372619)`); err != nil {
		return err
	}
	w, state, err := loadAssemblyRecoveryWork(ctx, tx, r.Job)
	if err != nil {
		return err
	}
	if r.Token == w.RecoveryToken {
		return ErrConflict
	}
	for _, prior := range w.MemoryRetryTokens {
		if r.Token == prior {
			return ErrConflict
		}
	}
	var existingToken string
	err = tx.QueryRow(ctx, `SELECT retry_token FROM dubbing_assembly_window_recoveries WHERE job_id=$1`, r.Job).Scan(&existingToken)
	replay := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if (!replay && state != "failed") || (replay && (state != "queued" || existingToken != r.Token)) {
		return ErrConflict
	}
	var quiet bool
	if err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1 AND (SELECT count(*) FROM jobs)=1 AND (SELECT count(*) FROM dubbing_jobs)=1 AND NOT EXISTS(SELECT 1 FROM media_operations o JOIN dubbing_jobs d ON d.original_job=o.job_id WHERE d.id=$1 AND NOT o.retired) AND NOT EXISTS(SELECT 1 FROM dubbing_publications WHERE dubbing_job_id=$1) AND NOT EXISTS(SELECT 1 FROM dubbing_memory_waits WHERE job_id=$1)`, r.Job).Scan(&quiet); err != nil || !quiet {
		return ErrConflict
	}
	var pin string
	err = tx.QueryRow(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND sha256=$7 AND size=$8 AND state='committed' FOR SHARE`, r.Job, w.Owner, w.ProjectID, w.Version, w.Generation, w.Project.Media, w.Project.MediaIdentity.SHA256, w.Project.MediaIdentity.Size).Scan(&pin)
	if err != nil {
		return errors.New("Pin engagé requis : ne pas renouveler le pin des caches acquis")
	}
	var receipt struct {
		ID         string `json:"id"`
		Owner      string `json:"owner"`
		Project    string `json:"project"`
		Media      string `json:"media"`
		Generation int64  `json:"generation"`
		Size       int64  `json:"size"`
		SHA256     string `json:"sha256"`
		Stage      string `json:"stage"`
	}
	if err = client.json(ctx, "GET", "/v1/pins/"+pin, nil, &receipt); err != nil {
		return err
	}
	if receipt.ID != pin || receipt.Owner != w.Owner || receipt.Project != w.ProjectID || receipt.Media != w.Project.Media || receipt.Generation != w.Generation || receipt.Size != w.Project.MediaIdentity.Size || receipt.SHA256 != w.Project.MediaIdentity.SHA256 || receipt.Stage != "committed" {
		return ErrConflict
	}
	rows, err := tx.Query(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 ELSE 1 END FOR SHARE`, r.Job)
	if err != nil {
		return err
	}
	var takes []recoveryCheckpoint
	for rows.Next() {
		var take recoveryCheckpoint
		var raw []byte
		if err = rows.Scan(&take.Ordinal, &take.Phase, &raw); err != nil {
			break
		}
		if json.Unmarshal(raw, &take.Checkpoint) != nil || !take.Checkpoint.Acknowledged {
			err = ErrConflict
			break
		}
		takes = append(takes, take)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil || len(takes) != 182 {
		return ErrConflict
	}
	pins := map[string]bool{}
	rows, err = tx.Query(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND sha256=$7 AND size=$8 AND state IN ('committed','retired') FOR SHARE`, r.Job, w.Owner, w.ProjectID, w.Version, w.Generation, w.Project.Media, w.Project.MediaIdentity.SHA256, w.Project.MediaIdentity.Size)
	if err != nil {
		return err
	}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			break
		}
		pins[key] = true
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	audit, err := auditRecoveryTakes(w, pins, r.CheckpointRoot, takes)
	if err != nil || audit.NextPhase != "assemble" || audit.Synthesized != 91 || audit.Aligned != 91 {
		return ErrConflict
	}
	base, err := dubbingOperationKey(w)
	if err != nil {
		return err
	}
	windows, err := planLongVADWindows(w.Project.Duration)
	if err != nil {
		return err
	}
	last := windows[len(windows)-1]
	window, err := buildSourceWindowManifest(w.Project, last.StartMS*48, (last.EndMS-last.StartMS)*48)
	if err != nil {
		return err
	}
	rawManifest, _ := json.Marshal(window)
	manifestSHA := shaHex(rawManifest)
	failedKey := sourceWindowOperationKey(base, pin, manifestSHA)
	var definition []byte
	var remote, profile string
	var retired, cancelled bool
	err = tx.QueryRow(ctx, `SELECT d.definition,o.remote_id,o.profile,o.retired,o.cancel_requested FROM dubbing_direct_submissions d JOIN dubbing_operations o ON o.key=d.operation_key WHERE d.operation_key=$1 AND d.job_id=$2 AND o.job_id=$2 AND o.owner_id=$3 AND o.project_id=$4 AND o.ordinal=91 AND o.phase='assemble' FOR UPDATE OF o`, failedKey, r.Job, w.Owner, w.ProjectID).Scan(&definition, &remote, &profile, &retired, &cancelled)
	if err != nil || remote != r.FailedRemote || profile != sourceWindowProfile || retired || cancelled {
		return ErrConflict
	}
	var stored struct {
		Request  pinnedDirectRequest `json:"request"`
		Manifest []byte              `json:"manifest"`
	}
	want := pinnedDirectRequest{Key: failedKey, Profile: sourceWindowProfile, Params: map[string]string{}, PinID: pin, PinSHA256: w.Project.MediaIdentity.SHA256}
	if json.Unmarshal(definition, &stored) != nil || !reflect.DeepEqual(stored.Request, want) || !reflect.DeepEqual(stored.Manifest, rawManifest) {
		return ErrConflict
	}
	var absent bool
	if err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM dubbing_source_audio_checkpoints WHERE operation_key=$1)`, failedKey).Scan(&absent); err != nil || !absent {
		return ErrConflict
	}
	operation, err := client.status(ctx, remote)
	if err != nil || operation.ID != remote || operation.State != "failed" || len(operation.Outputs) != 0 {
		return errors.New("Échec source non acquitté requis")
	}
	api, _ := operationPath(remote)
	response, err := client.do(ctx, "GET", api+"/diagnostics", nil, 0, nil)
	if err != nil {
		return err
	}
	diagnostic, readErr := io.ReadAll(io.LimitReader(response.Body, 8193))
	response.Body.Close()
	if readErr != nil || len(diagnostic) == 0 || len(diagnostic) > 8192 || shaHex(diagnostic) != r.DiagnosticSHA {
		return errors.New("Empreinte du diagnostic revu différente")
	}
	sourceSHA, vadSHA, err := auditAssemblySourceCaches(ctx, tx, w, pin, base, windows, r.SourceRoot, r.VADRoot)
	if err != nil {
		return err
	}
	takesRaw, _ := json.Marshal(takes)
	takesSHA := shaHex(takesRaw)
	retryKey := assemblyRetryKey(failedKey, r.Token)
	if replay {
		var same bool
		err = tx.QueryRow(ctx, `SELECT failed_key=$2 AND failed_remote=$3 AND retry_key=$4 AND pin_id=$5 AND source_version=$6 AND generation=$7 AND source_sha256=$8 AND manifest_sha256=$9 AND diagnostic_sha256=$10 AND qualified_profile_sha256=$11 AND takes_sha256=$12 AND source_cache_sha256=$13 AND vad_cache_sha256=$14 FROM dubbing_assembly_window_recoveries WHERE job_id=$1`, r.Job, failedKey, remote, retryKey, pin, w.Version, w.Generation, w.Project.MediaIdentity.SHA256, manifestSHA, r.DiagnosticSHA, r.ProfileSHA, takesSHA, sourceSHA, vadSHA).Scan(&same)
		if err != nil || !same {
			return ErrConflict
		}
		return tx.Commit(ctx)
	}
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_assembly_window_recoveries(job_id,retry_token,failed_key,failed_remote,retry_key,pin_id,source_version,generation,source_sha256,manifest_sha256,diagnostic_sha256,qualified_profile_sha256,takes_sha256,source_cache_sha256,vad_cache_sha256,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'source_window_sample_count_operator_review')`, r.Job, r.Token, failedKey, remote, retryKey, pin, w.Version, w.Generation, w.Project.MediaIdentity.SHA256, manifestSHA, r.DiagnosticSHA, r.ProfileSHA, takesSHA, sourceSHA, vadSHA)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',message='',next_attempt_at=now(),updated_at=clock_timestamp() WHERE id=$1 AND state='failed' AND lease='' AND lease_until IS NULL`, r.Job)
	if err != nil || tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

func shaHex(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func readAssemblyCacheFile(root, key, name string, limit int64) ([]byte, error) {
	if !safeID.MatchString(key) || (name != "source.flac" && name != "source-info.json" && name != "regions.json" && name != "voice.flac") {
		return nil, ErrConflict
	}
	dir := filepath.Join(root, key)
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, ErrConflict
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > limit {
		return nil, ErrConflict
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	after, statErr := f.Stat()
	if err != nil || statErr != nil || int64(len(raw)) != before.Size() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, ErrConflict
	}
	return raw, nil
}

func sourceActivityKey(base string, fp inputFingerprint, duration int64) string {
	raw, _ := json.Marshal(struct {
		Domain, Base, Role, SHA string
		Size, Duration          int64
	}{"direct-vad-v1", base, "source", fp.SHA256, fp.Size, duration})
	return "vad-" + shaHex(raw)
}

func auditAssemblySourceCaches(ctx context.Context, tx pgx.Tx, w DubbingWork, pin, base string, windows []vadWindow, sourceRoot, vadRoot string) (string, string, error) {
	// One FPS probe plus each completed VAD window; the last failed window
	// must be absent. No cache key or file is rewritten/adopted under a new pin.
	expected := make(map[string]sourceWindowManifest)
	probe, err := buildSourceWindowManifest(w.Project, 0, min(w.Project.Duration, int64(2000))*48)
	if err != nil {
		return "", "", err
	}
	add := func(m sourceWindowManifest) string {
		raw, _ := json.Marshal(m)
		key := sourceWindowOperationKey(base, pin, shaHex(raw))
		expected[key] = m
		return key
	}
	add(probe)
	activity := make(map[string]sourceWindowManifest)
	for _, window := range windows[:len(windows)-1] {
		m, err := buildSourceWindowManifest(w.Project, window.StartMS*48, (window.EndMS-window.StartMS)*48)
		if err != nil {
			return "", "", err
		}
		activity[add(m)] = m
	}
	type sourceRow struct {
		key, owner, project, pin, source, manifest, remote, flacSHA, infoSHA string
		version, generation, flacSize, infoSize                              int64
		ack                                                                  bool
	}
	rows, err := tx.Query(ctx, `SELECT operation_key,owner_id,project_id,pin_id,source_sha256,source_version,generation,manifest_sha256,remote_id,flac_sha256,flac_size,info_sha256,info_size,acknowledged FROM dubbing_source_audio_checkpoints WHERE job_id=$1 ORDER BY operation_key FOR SHARE`, w.ID)
	if err != nil {
		return "", "", err
	}
	var cached []sourceRow
	for rows.Next() {
		var r sourceRow
		if err = rows.Scan(&r.key, &r.owner, &r.project, &r.pin, &r.source, &r.version, &r.generation, &r.manifest, &r.remote, &r.flacSHA, &r.flacSize, &r.infoSHA, &r.infoSize, &r.ack); err != nil {
			break
		}
		cached = append(cached, r)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil || len(cached) != len(expected) {
		return "", "", errors.New("Inventaire des fenêtres source acquises différent")
	}
	type vadWant struct {
		fp       inputFingerprint
		duration int64
	}
	needVAD := map[string]vadWant{}
	for _, row := range cached {
		m, ok := expected[row.key]
		rawManifest, _ := json.Marshal(m)
		if !ok || !row.ack || row.owner != w.Owner || row.project != w.ProjectID || row.pin != pin || row.source != w.Project.MediaIdentity.SHA256 || row.version != w.Version || row.generation != w.Generation || row.manifest != shaHex(rawManifest) || !safeID.MatchString(row.remote) {
			return "", "", ErrConflict
		}
		var definition []byte
		var usable bool
		if err = tx.QueryRow(ctx, `SELECT d.definition,NOT o.retired AND NOT o.cancel_requested AND o.remote_id=$3 AND o.profile=$4 AND o.ordinal=91 AND o.phase='assemble' AND o.owner_id=$5 AND o.project_id=$6 FROM dubbing_direct_submissions d JOIN dubbing_operations o ON o.key=d.operation_key WHERE d.operation_key=$1 AND d.job_id=$2 AND o.job_id=$2`, row.key, w.ID, row.remote, sourceWindowProfile, w.Owner, w.ProjectID).Scan(&definition, &usable); err != nil || !usable {
			return "", "", ErrConflict
		}
		wantDefinition, _ := json.Marshal(struct {
			Request  pinnedDirectRequest `json:"request"`
			Manifest []byte              `json:"manifest"`
		}{pinnedDirectRequest{Key: row.key, Profile: sourceWindowProfile, Params: map[string]string{}, PinID: pin, PinSHA256: w.Project.MediaIdentity.SHA256}, rawManifest})
		if !reflect.DeepEqual(definition, wantDefinition) {
			return "", "", ErrConflict
		}
		flac, e := readAssemblyCacheFile(sourceRoot, row.key, "source.flac", 16<<20)
		if e != nil || shaHex(flac) != row.flacSHA || int64(len(flac)) != row.flacSize {
			return "", "", errors.New("Fichier source acquis modifié")
		}
		info, e := readAssemblyCacheFile(sourceRoot, row.key, "source-info.json", 2048)
		if e != nil || shaHex(info) != row.infoSHA || int64(len(info)) != row.infoSize {
			return "", "", ErrConflict
		}
		if _, e = validateDirectWindowInfo(info, w.Project, m); e != nil {
			return "", "", e
		}
		if _, ok = activity[row.key]; ok {
			fp := inputFingerprint{Size: row.flacSize, SHA256: row.flacSHA}
			duration := m.WindowSamples / 48
			needVAD[sourceActivityKey(base, fp, duration)] = vadWant{fp: fp, duration: duration}
		}
	}
	rows, err = tx.Query(ctx, `SELECT operation_key,owner_id,project_id,ordinal,role,input_sha256,input_size,duration_ms,output_sha256,output_size,remote_id,acknowledged FROM dubbing_vad_checkpoints WHERE job_id=$1 ORDER BY operation_key FOR SHARE`, w.ID)
	if err != nil {
		return "", "", err
	}
	type vadRow struct {
		key, owner, project, role, inputSHA, outputSHA, remote string
		ordinal                                                int
		inputSize, duration, outputSize                        int64
		ack                                                    bool
	}
	var vads []vadRow
	for rows.Next() {
		var r vadRow
		if err = rows.Scan(&r.key, &r.owner, &r.project, &r.ordinal, &r.role, &r.inputSHA, &r.inputSize, &r.duration, &r.outputSHA, &r.outputSize, &r.remote, &r.ack); err != nil {
			break
		}
		vads = append(vads, r)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil || len(vads) != len(needVAD) {
		return "", "", errors.New("Inventaire VAD acquis différent")
	}
	for _, row := range vads {
		want, ok := needVAD[row.key]
		if !ok || !row.ack || row.owner != w.Owner || row.project != w.ProjectID || row.ordinal != 91 || row.role != "source" || row.inputSHA != want.fp.SHA256 || row.inputSize != want.fp.Size || row.duration != want.duration || !safeID.MatchString(row.remote) {
			return "", "", ErrConflict
		}
		var usable bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND ordinal=91 AND phase='assemble' AND profile=$5 AND remote_id=$6 AND NOT retired AND NOT cancel_requested)`, row.key, w.ID, w.Owner, w.ProjectID, dubbingVADProfile, row.remote).Scan(&usable); err != nil || !usable {
			return "", "", ErrConflict
		}
		raw, e := readAssemblyCacheFile(vadRoot, row.key, "regions.json", vadOutputLimit)
		if e != nil || shaHex(raw) != row.outputSHA || int64(len(raw)) != row.outputSize {
			return "", "", errors.New("Checkpoint VAD acquis modifié")
		}
		if _, e = validateVAD(raw, row.inputSHA, row.duration); e != nil {
			return "", "", e
		}
	}
	var sourceJSON, vadJSON []byte
	if err = tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY operation_key),'[]'::jsonb)::text FROM dubbing_source_audio_checkpoints c WHERE job_id=$1`, w.ID).Scan(&sourceJSON); err != nil {
		return "", "", err
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY operation_key),'[]'::jsonb)::text FROM dubbing_vad_checkpoints c WHERE job_id=$1`, w.ID).Scan(&vadJSON); err != nil {
		return "", "", err
	}
	return shaHex(sourceJSON), shaHex(vadJSON), nil
}

func DubbingAssemblyWindowRecoveryQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || os.Getenv("QUALIFICATION_NAMESPACE") != "tts-long-13806e73" || len(args) != 9 || args[0] != "--confirmed-private-copy" || args[1] != "--reviewed-window-sample-count" || args[2] != "955d0ec1fa2ba59703cd6d166046e6af" || !secondQualificationStore(ctx, s, args[2]) {
		return errors.New("Reprise assemblage réservée à la copie privée")
	}
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		return err
	}
	if cfg.CheckpointRoot != args[4] || cfg.SourceRoot != args[5] || cfg.VADRoot != args[6] {
		return ErrConflict
	}
	client, err := (qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}).client()
	if err != nil {
		return err
	}
	defer client.HTTP.CloseIdleConnections()
	err = s.prepareAssemblyWindowRecovery(ctx, client, assemblyWindowRecoveryRequest{Job: args[2], Token: args[3], CheckpointRoot: args[4], SourceRoot: args[5], VADRoot: args[6], DiagnosticSHA: args[7], ProfileSHA: args[8], FailedRemote: "9d3e47e52956575ddca385348cb92767"})
	if err != nil {
		return err
	}
	fmt.Println("Reprise assemblage privée préparée ; 182 unités et caches préservés, aucun worker ni ACK.")
	return nil
}
