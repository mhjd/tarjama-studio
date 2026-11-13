package studio

// Operator-reviewed, pre-render APPLICATION recovery on a singleton test copy.
// This never retries a broker failure, changes a synthesis key, POSTs a job,
// ACKs a diagnostic, renews a pin, or starts a worker.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jackc/pgx/v5"
)

type privateAssemblyRecoveryRequest struct {
	Job, Token, Reason, ReviewSHA                                  string
	CheckpointRoot, SourceRoot, VADRoot, ComposeRoot, DeliveryRoot string
}

var privateAssemblyReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,79}$`)

func (s *Store) preparePrivateAssemblyRecovery(ctx context.Context, client *IsolatedClient, r privateAssemblyRecoveryRequest) error {
	if s == nil || client == nil || !pinIDPattern.MatchString(r.Job) || !pinIDPattern.MatchString(r.Token) || !privateAssemblyReason.MatchString(r.Reason) || !validSHA(r.ReviewSHA) {
		return ErrConflict
	}
	for _, root := range []string{r.CheckpointRoot, r.SourceRoot, r.VADRoot, r.ComposeRoot, r.DeliveryRoot} {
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
	base, err := dubbingOperationKey(w)
	if err != nil {
		return err
	}
	var quiet bool
	err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1 AND (SELECT count(*) FROM jobs)=1 AND (SELECT count(*) FROM dubbing_jobs)=1 AND NOT EXISTS(SELECT 1 FROM media_operations o JOIN dubbing_jobs d ON d.original_job=o.job_id WHERE d.id=$1 AND NOT o.retired) AND NOT EXISTS(SELECT 1 FROM dubbing_publications WHERE dubbing_job_id=$1) AND NOT EXISTS(SELECT 1 FROM dubbing_direct_submissions WHERE operation_key=$2) AND NOT EXISTS(SELECT 1 FROM dubbing_memory_waits WHERE job_id=$1)`, w.ID, base).Scan(&quiet)
	if err != nil || !quiet {
		return errors.New("Reprise limitée à une copie isolée avant toute soumission de rendu")
	}
	var pin string
	err = tx.QueryRow(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND sha256=$7 AND size=$8 AND state='committed' FOR SHARE`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, w.Project.Media, w.Project.MediaIdentity.SHA256, w.Project.MediaIdentity.Size).Scan(&pin)
	if err != nil {
		return ErrConflict
	}
	var receipt struct {
		ID, Owner, Project, Media, SHA256, Stage string
		Generation, Size                         int64
	}
	if err = client.json(ctx, "GET", "/v1/pins/"+pin, nil, &receipt); err != nil {
		return err
	}
	if receipt.ID != pin || receipt.Owner != w.Owner || receipt.Project != w.ProjectID || receipt.Media != w.Project.Media || receipt.Generation != w.Generation || receipt.Size != w.Project.MediaIdentity.Size || receipt.SHA256 != w.Project.MediaIdentity.SHA256 || receipt.Stage != "committed" {
		return ErrConflict
	}
	// Preserve historical pin identities used by acquired takes.
	pins := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND sha256=$7 AND size=$8 AND state IN ('committed','retired') FOR SHARE`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, w.Project.Media, w.Project.MediaIdentity.SHA256, w.Project.MediaIdentity.Size)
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
	rows, err = tx.Query(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 ELSE 1 END FOR SHARE`, w.ID)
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
	if err != nil || len(takes) != 2*len(w.Paragraphs) {
		return ErrConflict
	}
	audit, err := auditRecoveryTakes(w, pins, r.CheckpointRoot, takes)
	if err != nil || audit.NextPhase != "assemble" || audit.Synthesized != len(w.Paragraphs) || audit.Aligned != len(w.Paragraphs) {
		return ErrConflict
	}
	// An unknown/new failed media operation must receive its own review. Only
	// historical failed windows already covered by 027 may remain unresolved.
	var unresolved bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_operations o WHERE o.job_id=$1 AND o.phase='assemble' AND (o.cancel_requested OR (NOT o.retired AND NOT EXISTS(SELECT 1 FROM dubbing_assembly_window_recoveries a WHERE a.job_id=o.job_id AND a.failed_key=o.key AND a.failed_remote=o.remote_id) AND NOT EXISTS(SELECT 1 FROM dubbing_source_audio_checkpoints c WHERE c.operation_key=o.key AND c.remote_id=o.remote_id AND c.acknowledged) AND NOT EXISTS(SELECT 1 FROM dubbing_vad_checkpoints c WHERE c.operation_key=o.key AND c.remote_id=o.remote_id AND c.acknowledged) AND NOT EXISTS(SELECT 1 FROM dubbing_composed_audio_checkpoints c WHERE c.operation_key=o.key AND c.remote_id=o.remote_id AND c.acknowledged) AND NOT EXISTS(SELECT 1 FROM dubbing_audio_handoffs c WHERE c.operation_key=o.key AND c.remote_id=o.remote_id AND c.state='committed' AND c.acknowledged) AND NOT EXISTS(SELECT 1 FROM dubbing_source_geometry c WHERE c.proof_key=o.key AND c.remote_id=o.remote_id AND c.acknowledged))))`, w.ID).Scan(&unresolved)
	if err != nil || unresolved {
		return errors.New("Opération média non résolue : conserver diagnostic et ne pas réessayer")
	}
	cacheSHA, err := auditPrivateAssemblyCaches(ctx, tx, w, pin, r, client)
	if err != nil {
		return err
	}
	var input, original []byte
	if err = tx.QueryRow(ctx, `SELECT input FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&input); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT to_jsonb(o)::text FROM jobs o JOIN dubbing_jobs d ON d.original_job=o.id WHERE d.id=$1 AND o.state='succeeded' FOR SHARE OF o`, w.ID).Scan(&original); err != nil {
		return err
	}
	rawTakes, _ := json.Marshal(takes)
	var attempt int
	var oldReview, oldReason, oldCache, oldTakes, oldInput, oldOriginal, oldPin, oldBase string
	err = tx.QueryRow(ctx, `SELECT attempt,review_sha256,reason,caches_sha256,takes_sha256,input_sha256,original_sha256,pin_id,assembly_key FROM dubbing_private_assembly_recoveries WHERE job_id=$1 AND retry_token=$2`, w.ID, r.Token).Scan(&attempt, &oldReview, &oldReason, &oldCache, &oldTakes, &oldInput, &oldOriginal, &oldPin, &oldBase)
	if err == nil {
		if state != "queued" || oldReview != r.ReviewSHA || oldReason != r.Reason || oldCache != cacheSHA || oldTakes != shaHex(rawTakes) || oldInput != shaHex(input) || oldOriginal != shaHex(original) || oldPin != pin || oldBase != base {
			return ErrConflict
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if state != "failed" {
		return ErrConflict
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(attempt),0)+1 FROM dubbing_private_assembly_recoveries WHERE job_id=$1`, w.ID).Scan(&attempt); err != nil || attempt > 3 {
		return errors.New("Budget de trois reprises privées épuisé")
	}
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_private_assembly_recoveries(job_id,attempt,retry_token,review_sha256,reason,owner_id,project_id,source_version,generation,pin_id,source_sha256,assembly_key,input_sha256,takes_sha256,caches_sha256,original_sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`, w.ID, attempt, r.Token, r.ReviewSHA, r.Reason, w.Owner, w.ProjectID, w.Version, w.Generation, pin, w.Project.MediaIdentity.SHA256, base, shaHex(input), shaHex(rawTakes), cacheSHA, shaHex(original))
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',message='',next_attempt_at=now(),updated_at=clock_timestamp() WHERE id=$1 AND state='failed' AND lease='' AND lease_until IS NULL`, w.ID)
	if err != nil || tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

// All names and SQL identifiers below are compile-time constants. Read every
// acquired cache and stream large FLAC hashes, never load a full track in RAM.
func auditPrivateAssemblyCaches(ctx context.Context, tx pgx.Tx, w DubbingWork, pin string, r privateAssemblyRecoveryRequest, client *IsolatedClient) (string, error) {
	type cacheSpec struct {
		table, root, name, sha, size string
		limit                        int64
	}
	specs := []cacheSpec{
		{"dubbing_source_audio_checkpoints", r.SourceRoot, "source.flac", "flac_sha256", "flac_size", 16 << 20},
		{"dubbing_source_audio_checkpoints", r.SourceRoot, "source-info.json", "info_sha256", "info_size", 2048},
		{"dubbing_vad_checkpoints", r.VADRoot, "regions.json", "output_sha256", "output_size", vadOutputLimit},
		{"dubbing_composed_audio_checkpoints", r.ComposeRoot, "voice.flac", "output_sha256", "output_size", 16 << 20},
	}
	var inventory []json.RawMessage
	for _, spec := range specs {
		rows, err := tx.Query(ctx, `SELECT to_jsonb(c)::text FROM `+spec.table+` c WHERE job_id=$1 ORDER BY operation_key FOR SHARE`, w.ID)
		if err != nil {
			return "", err
		}
		var all []json.RawMessage
		for rows.Next() {
			var raw []byte
			if err = rows.Scan(&raw); err != nil {
				break
			}
			all = append(all, raw)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return "", err
		}
		for _, raw := range all {
			var c struct {
				Key        string `json:"operation_key"`
				Owner      string `json:"owner_id"`
				Project    string `json:"project_id"`
				Pin        string `json:"pin_id"`
				Version    int64  `json:"source_version"`
				Generation int64  `json:"generation"`
				Ack        bool   `json:"acknowledged"`
			}
			if json.Unmarshal(raw, &c) != nil || !c.Ack || c.Owner != w.Owner || c.Project != w.ProjectID || !safeID.MatchString(c.Key) {
				return "", ErrConflict
			}
			if spec.table != "dubbing_vad_checkpoints" && (c.Pin != pin || c.Version != w.Version || c.Generation != w.Generation) {
				return "", ErrConflict
			}
			var fields map[string]json.RawMessage
			json.Unmarshal(raw, &fields)
			if spec.table == "dubbing_source_audio_checkpoints" {
				var source string
				if json.Unmarshal(fields["source_sha256"], &source) != nil || source != w.Project.MediaIdentity.SHA256 {
					return "", ErrConflict
				}
			}

			var fp inputFingerprint
			if json.Unmarshal(fields[spec.sha], &fp.SHA256) != nil || json.Unmarshal(fields[spec.size], &fp.Size) != nil || !validSHA(fp.SHA256) || fp.Size <= 0 || fp.Size > spec.limit {
				return "", ErrConflict
			}
			// The fixed-name reader rejects symlinks and verifies stability during read.
			file, e := readAssemblyCacheFile(spec.root, c.Key, spec.name, spec.limit)
			if e != nil || int64(len(file)) != fp.Size || shaHex(file) != fp.SHA256 {
				return "", errors.New("Cache acquis absent ou modifié")
			}
			if spec.table == "dubbing_vad_checkpoints" {
				var source string
				var duration int64
				if json.Unmarshal(fields["input_sha256"], &source) != nil || json.Unmarshal(fields["duration_ms"], &duration) != nil {
					return "", ErrConflict
				}
				if _, e := validateVAD(file, source, duration); e != nil {
					return "", e
				}
			}
			inventory = append(inventory, raw)
		}
	}
	// Preserve batch order and link every batch to the verified compose cache.
	var batchJSON []byte
	var batchesOK bool
	err := tx.QueryRow(ctx, `SELECT (count(*)=0 OR bool_and(b.owner_id=$2 AND b.project_id=$3 AND b.source_version=$4 AND b.generation=$5 AND b.pin_id=$6 AND EXISTS(SELECT 1 FROM dubbing_composed_audio_checkpoints c WHERE c.job_id=b.job_id AND c.remote_id=b.remote_id AND c.output_sha256=b.output_sha256 AND c.output_size=b.output_size AND c.pin_id=b.pin_id AND c.acknowledged))),COALESCE(jsonb_agg(to_jsonb(b) ORDER BY ordinal),'[]'::jsonb)::text FROM dubbing_audio_batch_checkpoints b WHERE job_id=$1`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pin).Scan(&batchesOK, &batchJSON)
	if err != nil || !batchesOK {
		return "", ErrConflict
	}
	inventory = append(inventory, batchJSON)
	var contiguous bool
	err = tx.QueryRow(ctx, `SELECT COALESCE(bool_and(ordinal=rn-1 AND start_ms=previous_end AND end_ms>start_ms AND end_ms-start_ms<=60000),true) FROM (SELECT ordinal,start_ms,end_ms,row_number() OVER(ORDER BY ordinal) rn,COALESCE(lag(end_ms) OVER(ORDER BY ordinal),0) previous_end FROM dubbing_audio_batch_checkpoints WHERE job_id=$1) b`, w.ID).Scan(&contiguous)
	if err != nil || !contiguous {
		return "", ErrConflict
	}
	rows, err := tx.Query(ctx, `SELECT operation_key,remote_id,manifest_sha256,samples,output_size,output_sha256,to_jsonb(h)::text FROM dubbing_audio_handoffs h WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND pin_id=$6 AND state='committed' AND acknowledged ORDER BY operation_key FOR SHARE`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pin)
	if err != nil {
		return "", err
	}
	type handoff struct {
		key, remote, manifest string
		samples               int64
		fp                    inputFingerprint
		raw                   []byte
	}
	var hs []handoff
	for rows.Next() {
		var h handoff
		if err = rows.Scan(&h.key, &h.remote, &h.manifest, &h.samples, &h.fp.Size, &h.fp.SHA256, &h.raw); err != nil {
			break
		}
		hs = append(hs, h)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil || len(hs) != 1 {
		return "", ErrConflict
	}
	for _, h := range hs {
		var definition []byte
		if err = tx.QueryRow(ctx, `SELECT definition FROM dubbing_direct_submissions WHERE operation_key=$1 AND job_id=$2`, h.key, w.ID).Scan(&definition); err != nil {
			return "", err
		}
		var stored struct {
			Request  operationRequest `json:"request"`
			Manifest []byte           `json:"manifest"`
			Tar      inputFingerprint `json:"tar"`
		}
		if json.Unmarshal(definition, &stored) != nil || stored.Request.Key != h.key || stored.Request.Profile != tarAudioProfile || len(stored.Request.Params) != 0 || shaHex(stored.Manifest) != h.manifest {
			return "", ErrConflict
		}
		var manifest variableAudioManifest
		if json.Unmarshal(stored.Manifest, &manifest) != nil || manifest.OutputSamples != h.samples {
			return "", ErrConflict
		}
		files := map[string]string{}
		for _, part := range manifest.Parts {
			if part.Kind != "audio" {
				continue
			}
			var composeKey string
			if err = tx.QueryRow(ctx, `SELECT operation_key FROM dubbing_composed_audio_checkpoints WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND pin_id=$6 AND output_size=$7 AND output_sha256=$8 AND acknowledged ORDER BY operation_key LIMIT 1`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pin, part.Size, part.SHA256).Scan(&composeKey); err != nil {
				return "", err
			}
			if !safeID.MatchString(composeKey) {
				return "", ErrConflict
			}
			files[part.Name] = filepath.Join(r.ComposeRoot, composeKey, "voice.flac")
		}
		tarFP, e := streamDubbingPartsTar(ctx, io.Discard, manifest, files)
		if e != nil || tarFP != stored.Tar {
			return "", ErrConflict
		}
		base, e := dubbingOperationKey(w)
		if e != nil || h.key != "onepass-tar-"+shaHex([]byte("onepass-tar-v1/"+base+"/"+pin+"/"+h.manifest+"/"+tarFP.SHA256)) {
			return "", ErrConflict
		}
		inventory = append(inventory, definition)
		if _, err = verifyAudioHandoff(r.DeliveryRoot, h.remote, h.fp); err != nil {
			return "", err
		}
		if _, err = client.audioHandoff(ctx, h.remote, false, h.fp, h.manifest, h.samples); err != nil {
			return "", err
		}
		inventory = append(inventory, h.raw)
	}
	raw, _ := json.Marshal(inventory)
	return shaHex(raw), nil
}

func (s *Store) privateAssemblyArtifactDirectory(ctx context.Context, w DubbingWork, key string) (string, error) {
	var token, base string
	var version, generation int64
	err := s.DB.QueryRow(ctx, `SELECT retry_token,assembly_key,source_version,generation FROM dubbing_private_assembly_recoveries WHERE job_id=$1 ORDER BY attempt DESC LIMIT 1`, w.ID).Scan(&token, &base, &version, &generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return key, nil
	}
	if err != nil {
		return "", err
	}
	if !pinIDPattern.MatchString(token) || base != key || version != w.Version || generation != w.Generation {
		return "", ErrConflict
	}
	return key + "-review-" + token, nil
}

func DubbingPrivateAssemblyRecoveryQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || os.Getenv("QUALIFICATION_NAMESPACE") != "tts-long-13806e73" || len(args) != 7 || args[6] != "--preserve-all-checkpoints" || args[0] != "--confirmed-private-copy" || args[1] != "--operator-reviewed-pre-render-failure" || args[2] != "955d0ec1fa2ba59703cd6d166046e6af" || !secondQualificationStore(ctx, s, args[2]) {
		return errors.New("Reprise réservée à la copie privée contrôlée")
	}
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		return err
	}
	if !cfg.SafePinRetirement {
		return errors.New("Retrait sûr du pin requis")
	}
	client, err := (qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}).client()
	if err != nil {
		return err
	}
	defer client.HTTP.CloseIdleConnections()
	err = s.preparePrivateAssemblyRecovery(ctx, client, privateAssemblyRecoveryRequest{Job: args[2], Token: args[3], Reason: args[4], ReviewSHA: args[5], CheckpointRoot: cfg.CheckpointRoot, SourceRoot: cfg.SourceRoot, VADRoot: cfg.VADRoot, ComposeRoot: cfg.ComposeRoot, DeliveryRoot: cfg.AudioDeliveryRoot})
	if err != nil {
		return err
	}
	fmt.Println("Reprise privée préparée ; aucun worker, POST, ACK ni changement des caches.")
	return nil
}
