package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyQuarantinedRender(t *testing.T) {
	root := t.TempDir()
	data := []byte("synthetic render")
	sum := sha256.Sum256(data)
	fp := inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	path := filepath.Join(root, "remote-1.mp4")
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	if err := verifyQuarantinedRender(root, "remote-1", fp); err != nil {
		t.Fatal(err)
	}
	if err := verifyQuarantinedRender(root, "../remote-1", fp); err == nil {
		t.Fatal("accepted traversal")
	}
	bad := fp
	bad.SHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := verifyQuarantinedRender(root, "remote-1", bad); err == nil {
		t.Fatal("accepted incorrect hash")
	}
	bad = fp
	bad.Size++
	if err := verifyQuarantinedRender(root, "remote-1", bad); err == nil {
		t.Fatal("accepted incorrect size")
	}
	if err := os.Symlink(path, filepath.Join(root, "link.mp4")); err != nil {
		t.Fatal(err)
	}
	if err := verifyQuarantinedRender(root, "link", fp); err == nil {
		t.Fatal("accepted symlink")
	}
	if err := os.Mkdir(filepath.Join(root, "dir.mp4"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := verifyQuarantinedRender(root, "dir", fp); err == nil {
		t.Fatal("accepted directory")
	}
}
