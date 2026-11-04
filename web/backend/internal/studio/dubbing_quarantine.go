package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"
)

// verifyQuarantinedRender only checks a fixed-name object against a receipt.
// The receipt must come from an authenticated broker and the root must be a
// separately qualified, immutable read-only mount; neither is established by
// this function. A matching hash alone is not publication authorization.
func openQuarantinedRender(root, remoteID string) (*os.File, error) {
	if root == "" || !safeID.MatchString(remoteID) {
		return nil, errors.New("Objet de quarantaine invalide")
	}
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	fd, err := syscall.Openat(int(dir.Fd()), remoteID+".mp4", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "quarantine-object"), nil
}

func verifyQuarantinedRender(root, remoteID string, expected inputFingerprint) error {
	if !validSHA(expected.SHA256) || expected.Size <= 0 || expected.Size > 8<<30 {
		return errors.New("Reçu de quarantaine invalide")
	}
	f, err := openQuarantinedRender(root, remoteID)
	if err != nil {
		return err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() != expected.Size {
		return errors.New("Objet de quarantaine invalide")
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, expected.Size+1))
	if err != nil || n != expected.Size || hex.EncodeToString(hash.Sum(nil)) != expected.SHA256 {
		return errors.New("Empreinte de quarantaine invalide")
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return errors.New("Objet de quarantaine modifié")
	}
	return nil
}
