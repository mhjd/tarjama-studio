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

type directDubbingPublisher interface {
	CommitDirect(context.Context, DubbingWork, time.Duration) error
}

type DubbingUnitExecutor interface {
	Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error)
}

var errDubbingLeaseLost = errors.New("Bail de doublage perdu")
var errDubbingAckPending = errors.New("Acquittement de doublage à reprendre")

// runDubbingUnit executes only one short phase. Nothing here starts a worker
// or activates a broker; callers must first provision an isolated executor.
func runDubbingUnit(ctx context.Context, store DubbingUnitStore, executor DubbingUnitExecutor, work DubbingWork, heartbeat time.Duration) error {
	if heartbeat <= 0 {
		return errors.New("Intervalle de renouvellement invalide")
	}
	if work.StartedAt != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, work.StartedAt.Add(dubbingDurationLimit))
		defer cancel()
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
	if isDirectDubbingRecipe(work.Recipe) && work.Phase == "assemble" {
		publisher, ok := unit.(directDubbingPublisher)
		if !ok {
			return errors.New("Publication longue indisponible")
		}
		if err = publisher.CommitDirect(ctx, work, time.Since(started)); err != nil {
			return err
		}
	} else if err = store.RecordDubbingUnit(ctx, work, unit.Checkpoint(), time.Since(started)); err != nil {
		return err
	}
	// A failed ACK is reconciled from the durable checkpoint; never re-run a
	// completed unit just because a broker ACK failed.
	if err = unit.Acknowledge(ctx); err != nil {
		return errDubbingAckPending
	}
	if unit.Checkpoint().RemoteID != "" {
		if isDirectDubbingRecipe(work.Recipe) && work.Phase == "assemble" {
			marker, ok := store.(interface {
				MarkDirectPublicationAcknowledged(context.Context, string) error
			})
			if !ok {
				return ErrConflict
			}
			return marker.MarkDirectPublicationAcknowledged(ctx, unit.Checkpoint().RemoteID)
		}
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

// pinnedDubbingModels acquires the same durable source pin for every model
// unit. The checkpoint records that pin, so assembly cannot accidentally use
// takes produced for a different source generation.
type pinnedDubbingModels struct {
	Pins   *SourcePinCoordinator
	Models DubbingUnitExecutor
}

func (e pinnedDubbingModels) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.Pins == nil || e.Models == nil || !isDirectDubbingRecipe(w.Recipe) || (w.Phase != "synthesize" && w.Phase != "align") {
		return nil, ErrConflict
	}
	key, err := e.Pins.BeginDubbing(ctx, w)
	if err != nil {
		return nil, err
	}
	state, err := e.Pins.Advance(ctx, key)
	if err != nil {
		return nil, err
	}
	if state != "committed" || !e.Pins.Store.HeartbeatDubbing(ctx, w) {
		return nil, errDubbingLeaseLost
	}
	unit, err := e.Models.Prepare(ctx, w)
	if err != nil || unit == nil {
		return unit, err
	}
	return pinnedDubbingUnit{PreparedDubbingUnit: unit, key: key}, nil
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
	Store            *Store
	Executor         DubbingUnitExecutor
	Heartbeat        time.Duration
	Broker           *IsolatedClient
	Pins             *SourcePinCoordinator
	CancelByKey      bool
	VADRoot          string
	DirectQuarantine string
	SourceAudio      *brokerSourceAudio
	ComposeAudio     *brokerComposeAudio
}

func (w *DubbingWorker) Once(ctx context.Context) (bool, error) {
	if w.Store == nil || w.Executor == nil {
		return false, errors.New("Worker de doublage indisponible")
	}
	if err := w.Store.expireDubbing(ctx); err != nil {
		return false, err
	}
	if w.Pins != nil {
		if err := w.Pins.ReconcilePending(ctx); err != nil {
			return false, err
		}
	}
	if w.Broker != nil {
		if w.ComposeAudio != nil {
			if w.ComposeAudio.AudioDeliveryRoot != "" {
				if err := w.Store.scheduleObsoleteAudioHandoffs(ctx); err != nil {
					return false, err
				}
				if err := w.ComposeAudio.reconcileAudioHandoffAborts(ctx); err != nil {
					return false, err
				}
				if err := w.ComposeAudio.reconcileAudioHandoffAcks(ctx); err != nil {
					return false, err
				}
				if err := w.ComposeAudio.reconcileAudioHandoffDeletes(ctx); err != nil {
					return false, err
				}
			}
			if err := w.ComposeAudio.ReconcileAcks(ctx); err != nil {
				return false, err
			}
		}
		if w.SourceAudio != nil {
			if err := w.SourceAudio.ReconcileAcks(ctx); err != nil {
				return false, err
			}
		}
		if w.DirectQuarantine != "" {
			if err := w.Store.ReconcileDirectPublicationAcks(ctx, w.Broker, w.DirectQuarantine); err != nil {
				return false, err
			}
		}
		if err := w.Store.scheduleExpiredDirectPublications(ctx); err != nil {
			return false, err
		}
		if err := w.Store.reconcileDirectHandoffDeletes(ctx, w.Broker); err != nil {
			return false, err
		}
		if err := w.Store.reconcileDirectHandoffAborts(ctx, w.Broker); err != nil {
			return false, err
		}
		if err := w.Store.ReconcileDubbingVADAcks(ctx, w.Broker, w.VADRoot); err != nil {
			return false, err
		}
		if err := w.Store.reconcileDubbingOperations(ctx, w.Broker, w.CancelByKey); err != nil {
			return false, err
		}
		if err := w.Store.ReconcileDubbingAcknowledgements(ctx, w.Broker); err != nil {
			return false, err
		}
		if err := w.Store.reconcileDubbingMemory(ctx, w.Broker); err != nil {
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
	if ctx.Err() == nil && work.StartedAt != nil && !time.Now().Before(work.StartedAt.Add(dubbingDurationLimit)) && err != nil {
		return true, w.Store.expireDubbing(ctx)
	}
	var memoryStop *dubbingMemoryStop
	if ctx.Err() == nil && errors.As(err, &memoryStop) {
		return true, w.Store.waitForDubbingMemory(ctx, work, memoryStop)
	}
	if ctx.Err() == nil && errors.Is(err, errIsolatedAdmissionWait) {
		return true, w.Store.deferDubbingAdmission(ctx, work)
	}
	var provider *ProviderError
	accessDenied := errors.Is(err, errIsolatedAccessDenied)
	transient := (errors.As(err, &provider) && provider.Temporary) || accessDenied
	if accessDenied && ctx.Err() == nil {
		// Rotation can revoke an in-flight client. Preserve its lease and
		// checkpoint; a later turn reloads the identity. A persistent policy
		// denial remains visible to operators and is never treated as success.
		if _, updateErr := w.Store.DB.Exec(ctx, `UPDATE dubbing_jobs SET message='Service de doublage indisponible ; reprise automatique.',updated_at=clock_timestamp() WHERE id=$1 AND lease=$2 AND state='running'`, work.ID, work.Lease); updateErr != nil {
			return true, updateErr
		}
	}
	if err != nil && ctx.Err() == nil && !errors.Is(err, errDubbingLeaseLost) && !errors.Is(err, errDubbingAckPending) && !transient {
		// A checkpoint already committed changes the state/lease and cannot be
		// marked failed here; ACK reconciliation will handle that case.
		message := "Le doublage a été interrompu."
		if errors.Is(err, errDubbingExcessiveSlowdown) {
			message = errDubbingExcessiveSlowdown.Error()
		}
		if failErr := w.Store.failDubbing(ctx, work, message); failErr != nil {
			return true, failErr
		}
	}
	return true, err
}

// RunDubbingWorkerRefreshing is an opt-in qualification supervisor. The
// factory must reload identity files and construct every broker adapter with
// the same freshly constructed client. The previous client is never mutated
// while a unit is running. It is not called by the public worker.
func RunDubbingWorkerRefreshing(ctx context.Context, factory func() (*DubbingWorker, error)) error {
	if factory == nil {
		return errors.New("Fabrique de worker indisponible")
	}
	for ctx.Err() == nil {
		worker, err := factory()
		worked := false
		if err == nil {
			if worker == nil {
				return errors.New("Worker de doublage indisponible")
			}
			worked, err = worker.Once(ctx)
			if worker.Broker != nil && worker.Broker.HTTP != nil {
				worker.Broker.HTTP.CloseIdleConnections()
			}
		}
		delay := time.Second
		if err != nil {
			delay = 5 * time.Second
		} else if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
	return nil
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
