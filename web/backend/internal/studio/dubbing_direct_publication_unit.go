package studio

import (
	"context"
	"errors"
	"time"
)

// Candidate for an authenticated, durable handoff returned by a future broker
// adapter. Construction is intentionally not wired to any live broker.
type directPublicationUnit struct {
	Store      *Store
	Intent     directPublicationIntent
	Quarantine string
	Broker     *IsolatedClient
	Ack        func(context.Context) error
}

func (u directPublicationUnit) Checkpoint() DubbingCheckpoint {
	return DubbingCheckpoint{ArtifactSHA256: u.Intent.Output.SHA256, SourcePinID: u.Intent.PinID, RemoteID: u.Intent.RemoteJobID}
}

func (u directPublicationUnit) CommitDirect(ctx context.Context, w DubbingWork, elapsed time.Duration) error {
	if err := u.Store.prepareDirectPublication(ctx, w, u.Intent); err != nil && !errors.Is(err, ErrConflict) {
		return err
	}
	if u.Broker == nil {
		return ErrConflict
	}
	var state string
	err := u.Store.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1 AND dubbing_job_id=$2 AND owner_id=$3 AND project_id=$4 AND remote_job_id=$5 AND output_size=$6 AND output_sha256=$7 AND state IN ('prepared','committed')`, u.Intent.ID, w.ID, w.Owner, w.ProjectID, u.Intent.RemoteJobID, u.Intent.Output.Size, u.Intent.Output.SHA256).Scan(&state)
	if err != nil {
		return ErrConflict
	}
	receipt, err := u.Broker.directHandoff(ctx, u.Intent.RemoteJobID, state == "prepared")
	if err != nil {
		return err
	}
	if receipt.Size != u.Intent.Output.Size || receipt.SHA256 != u.Intent.Output.SHA256 {
		return ErrConflict
	}
	return u.Store.commitDirectPublication(ctx, w, u.Intent, u.Quarantine, elapsed)
}

func (u directPublicationUnit) Acknowledge(ctx context.Context) error {
	if u.Ack == nil {
		return ErrConflict
	}
	return u.Ack(ctx)
}
