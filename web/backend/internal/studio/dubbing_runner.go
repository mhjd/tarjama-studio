package studio

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// DubbingUnitStore is implemented by Store. It is separated from execution so
// the lease and cancellation behaviour can be exercised without a live broker.
type DubbingUnitStore interface {
	HeartbeatDubbing(context.Context, DubbingWork) bool
	RecordDubbingUnit(context.Context, DubbingWork, DubbingCheckpoint, time.Duration) error
}

// PreparedDubbingUnit must own a verified durable copy of the broker output.
// Acknowledge is called only after the database accepts its checkpoint. When
// execution fails or a lease is lost, the executor retains enough information
// to reconcile/cancel the remote operation after a restart.
type PreparedDubbingUnit interface {
	Checkpoint() DubbingCheckpoint
	Acknowledge(context.Context) error
}

type DubbingUnitExecutor interface {
	Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error)
}

var errDubbingLeaseLost = errors.New("Bail de doublage perdu")

// runDubbingUnit executes only one short phase. Nothing here starts a worker
// or activates a broker; callers must first provision an isolated executor.
func runDubbingUnit(ctx context.Context, store DubbingUnitStore, executor DubbingUnitExecutor, work DubbingWork, heartbeat time.Duration) error {
	if heartbeat <= 0 {
		return errors.New("Intervalle de renouvellement invalide")
	}
	if !store.HeartbeatDubbing(ctx, work) {
		return errDubbingLeaseLost
	}
	unitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	lost := make(chan struct{}, 1)
	go func() {
		defer close(done)
		timer := time.NewTicker(heartbeat)
		defer timer.Stop()
		for {
			select {
			case <-unitCtx.Done():
				return
			case <-timer.C:
				if !store.HeartbeatDubbing(unitCtx, work) {
					select {
					case lost <- struct{}{}:
					default:
					}
					cancel()
					return
				}
			}
		}
	}()
	started := time.Now()
	unit, err := executor.Prepare(unitCtx, work)
	cancel()
	<-done
	select {
	case <-lost:
		return errDubbingLeaseLost
	default:
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if unit == nil {
		return errors.New("Résultat de doublage absent")
	}
	if err = store.RecordDubbingUnit(ctx, work, unit.Checkpoint(), time.Since(started)); err != nil {
		return err
	}
	// A failed ACK is reconciled from the durable checkpoint; never re-run a
	// completed unit just because a broker ACK failed.
	if err = unit.Acknowledge(ctx); err != nil {
		return err
	}
	if unit.Checkpoint().RemoteID != "" {
		if marker, ok := store.(interface {
			MarkDubbingAcknowledged(context.Context, DubbingWork, string) error
		}); ok {
			return marker.MarkDubbingAcknowledged(ctx, work, unit.Checkpoint().RemoteID)
		}
	}
	return nil
}

// DubbingExecutorRouter connects the model and bounded media candidates to the
// existing unit runner. It does not start a queue or enable the feature.
type DubbingExecutorRouter struct {
	Models DubbingUnitExecutor
	Media  DubbingUnitExecutor
}

func (r DubbingExecutorRouter) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	switch w.Phase {
	case "synthesize", "align":
		if r.Models == nil {
			return nil, errors.New("Exécuteur vocal indisponible")
		}
		return r.Models.Prepare(ctx, w)
	case "extract", "render", "assemble":
		if r.Media == nil {
			return nil, errors.New("Exécuteur média indisponible")
		}
		return r.Media.Prepare(ctx, w)
	default:
		return nil, errors.New("Phase de doublage inconnue")
	}
}

// DubbingWorker is an explicit qualification runner; RunWorker does not start
// it until the complete isolated runtime and recovery policy are approved.
type DubbingWorker struct {
	Store     *Store
	Executor  DubbingUnitExecutor
	Heartbeat time.Duration
	Broker    *IsolatedClient
}

func (w *DubbingWorker) Once(ctx context.Context) (bool, error) {
	if w.Store == nil || w.Executor == nil {
		return false, errors.New("Worker de doublage indisponible")
	}
	if w.Broker != nil {
		if err := w.Store.ReconcileDubbingOperations(ctx, w.Broker); err != nil {
			return false, err
		}
		if err := w.Store.ReconcileDubbingAcknowledgements(ctx, w.Broker); err != nil {
			return false, err
		}
	}
	work, err := w.Store.ClaimDubbing(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	heartbeat := w.Heartbeat
	if heartbeat <= 0 {
		heartbeat = 20 * time.Second
	}
	err = runDubbingUnit(ctx, w.Store, w.Executor, work, heartbeat)
	if err != nil && ctx.Err() == nil && !errors.Is(err, errDubbingLeaseLost) {
		// A checkpoint already committed changes the state/lease and cannot be
		// marked failed here; ACK reconciliation will handle that case.
		if failErr := w.Store.FailDubbing(ctx, work); failErr != nil {
			return true, failErr
		}
	}
	return true, err
}

// RunDubbingWorker starts an explicitly constructed isolated qualification
// worker. It is never called by RunWorker or enabled from environment config.
func RunDubbingWorker(ctx context.Context, worker *DubbingWorker) error {
	if worker == nil {
		return errors.New("Worker de doublage indisponible")
	}
	for ctx.Err() == nil {
		worked, err := worker.Once(ctx)
		if err != nil {
			// Keep reconciling explicit cancellations and committed ACKs. Failed
			// units are not re-enqueued automatically; use a bounded backoff.
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}
		if !worked {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}
