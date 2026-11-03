package studio

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// DubbingPublishingExecutor writes only an unadvertised private artifact. The
// queue transaction still checks lease/version before marking the job ready.
// Failed or interrupted transactions may leave an inaccessible orphan, which
// must be reclaimed by a future lease-aware retention sweep.
type DubbingPublishingExecutor struct {
	Next    DubbingUnitExecutor
	Storage string
}

func (e DubbingPublishingExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.Next == nil || e.Storage == "" {
		return nil, errors.New("Publication indisponible")
	}
	unit, err := e.Next.Prepare(ctx, w)
	if err != nil {
		return nil, err
	}
	if w.Phase != "assemble" {
		return unit, nil
	}
	artifact, ok := unit.(interface{ ArtifactPath() string })
	if !ok || !safeID.MatchString(w.ID) {
		return nil, errors.New("Résultat de doublage invalide")
	}
	source := artifact.ArtifactPath()
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("Résultat de doublage invalide")
	}
	fp, err := fingerprint(source, 8<<20)
	if err != nil || fp.SHA256 != unit.Checkpoint().ArtifactSHA256 {
		return nil, errors.New("Empreinte de doublage invalide")
	}
	if err = os.MkdirAll(e.Storage, 0700); err != nil {
		return nil, err
	}
	target := storagePath(e.Storage, w.ID+".mp4")
	lock, err := lockOperation(ctx, filepath.Join(e.Storage, ".dubbing-locks", w.ID), true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if existing, err := fingerprint(target, 8<<20); err == nil {
		if existing != fp {
			return nil, errors.New("Export existant incohérent")
		}
		return unit, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	sourceFile, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer sourceFile.Close()
	temp, err := os.CreateTemp(e.Storage, ".dubbing-partial-*")
	if err != nil {
		return nil, err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err = temp.Chmod(0600); err != nil {
		temp.Close()
		return nil, err
	}
	n, copyErr := io.Copy(temp, io.LimitReader(sourceFile, fp.Size+1))
	syncErr := temp.Sync()
	closeErr := temp.Close()
	if copyErr != nil {
		return nil, copyErr
	}
	if syncErr != nil {
		return nil, syncErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if n != fp.Size {
		return nil, errors.New("Résultat modifié")
	}
	copied, err := fingerprint(name, 8<<20)
	if err != nil || copied != fp {
		return nil, errors.New("Copie de doublage invalide")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = os.Link(name, target); err != nil {
		return nil, err
	}
	if err = syncDirectory(e.Storage); err != nil {
		return nil, err
	}
	return unit, nil
}
