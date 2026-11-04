package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateOnepassResultFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	manifest, audio := strings.Repeat("a", 64), strings.Repeat("b", 64)
	want := inputFingerprint{Size: 100, SHA256: audio}
	write := func(v string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(fmt.Sprintf(`{"version":1,"manifest_sha256":%q,"size":100,"sha256":%q,"samples":96000}`, manifest, audio))
	if err := validateOnepassResultFile(path, manifest, 96000, want); err != nil {
		t.Fatal(err)
	}
	if err := validateOnepassResultFile(path, manifest, 96001, want); err == nil {
		t.Fatal("wrong samples accepted")
	}
	write(fmt.Sprintf(`{"version":1,"manifest_sha256":%q,"size":100,"size":100,"sha256":%q,"samples":96000}`, manifest, audio))
	if err := validateOnepassResultFile(path, manifest, 96000, want); err == nil {
		t.Fatal("duplicate field accepted")
	}
}
