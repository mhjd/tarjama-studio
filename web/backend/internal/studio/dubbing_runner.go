package studio

import (
	"context"
	"errors"
	"time"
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
	return unit.Acknowledge(ctx)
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
