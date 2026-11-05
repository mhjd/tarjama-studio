package studio

import (
	"context"
	"errors"
)

// Candidate only. The test broker currently offers a different synthetic
// transport profile; this profile name must be administratively installed and
// qualified before any caller can submit it.
const legacyDirectDubbingProfile = "tarjama-direct-stream-large-test-v1"
const directDubbingProfile = "tarjama-direct-stream-sync-v2"

func directProfileForRecipe(recipe string) string {
	if recipe == directDubbingRecipe {
		return directDubbingProfile
	}
	if recipe == legacyDirectDubbingRecipe {
		return legacyDirectDubbingProfile
	}
	return ""
}

type pinnedDirectRequest struct {
	Key       string            `json:"key"`
	Profile   string            `json:"profile"`
	Params    map[string]string `json:"params"`
	PinID     string            `json:"pin_id"`
	PinSHA256 string            `json:"pin_sha256"`
}

// preparePinnedDirectRequest is a preflight, not a durable broker submission.
// The future executor must persist the full request before POST, reconstruct it
// on recovery, stage immutable inputs and repeat all fences before publication.
func (s *Store) preparePinnedDirectRequest(ctx context.Context, w DubbingWork, pinID string) (pinnedDirectRequest, error) {
	var result pinnedDirectRequest
	if s == nil || s.DB == nil || !pinIDPattern.MatchString(pinID) || !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" || len(w.Paragraphs) < 1 || w.Ordinal != len(w.Paragraphs) {
		return result, ErrConflict
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return result, err
	}
	var sha, media string
	var size int64
	var ready bool
	err = s.DB.QueryRow(ctx, `SELECT o.sha256,o.media,o.size,
      (SELECT count(*) FROM dubbing_units u WHERE u.job_id=d.id AND u.phase='synthesize' AND u.ordinal>=0 AND u.ordinal<$8)=$8 AND
      (SELECT count(*) FROM dubbing_units u WHERE u.job_id=d.id AND u.phase='align' AND u.ordinal>=0 AND u.ordinal<$8)=$8
      FROM source_pin_operations o
      JOIN dubbing_jobs d ON d.id=o.job_id AND d.owner_id=o.owner_id AND d.project_id=o.project_id
      JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id
      WHERE o.key=$1 AND o.state='committed' AND o.job_id=$2 AND o.owner_id=$3 AND o.project_id=$4
      AND o.source_version=$5 AND o.generation=$6 AND d.state='running' AND d.lease=$7 AND d.lease_until>now()
      AND d.source_version=$5 AND d.generation=$6 AND d.recipe=$9 AND (p.document->>'version')::bigint=$5
      AND (p.document->>'generation')::bigint=$6 AND p.document->>'media'=o.media
      AND p.document->'media_identity'->>'name'=o.media
      AND p.document->'media_identity'->>'sha256'=o.sha256
      AND (p.document->'media_identity'->>'size')::bigint=o.size
      AND (p.document->'media_identity'->>'generation')::bigint=o.generation`, pinID, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, w.Lease, len(w.Paragraphs), w.Recipe).Scan(&sha, &media, &size, &ready)
	if err != nil || !ready || !validSHA(sha) || !pinMediaPattern.MatchString(media) || size <= 0 || size > MaxMediaBytes {
		return result, ErrConflict
	}
	if w.Project.Media != "" && w.Project.Media != media {
		return result, errors.New("Source différente du travail de doublage")
	}
	return pinnedDirectRequest{Key: key, Profile: directProfileForRecipe(w.Recipe), Params: map[string]string{}, PinID: pinID, PinSHA256: sha}, nil
}
