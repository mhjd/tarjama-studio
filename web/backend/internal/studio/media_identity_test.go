package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestProducedMediaIdentityBindsNameAndGeneration(t *testing.T) {
	sum := sha256.Sum256([]byte("video"))
	info := MediaInfo{ProducedSHA256: hex.EncodeToString(sum[:]), ProducedSize: 5}
	p := Project{Media: "new.mp4", Generation: 7, SourceSHA256: "original upload"}
	p.MediaIdentity = producedMediaIdentity(p.Media, p.Generation, info)
	if !currentMediaIdentity(p) {
		t.Fatal("valid identity refused")
	}
	if p.SourceSHA256 != "original upload" {
		t.Fatal("upload identity changed")
	}
	p.Generation++
	if currentMediaIdentity(p) {
		t.Fatal("old generation accepted")
	}
	p.Generation--
	p.Media = "replacement.mp4"
	if currentMediaIdentity(p) {
		t.Fatal("different file accepted")
	}
	info.ProducedSHA256 = "bad"
	if producedMediaIdentity("new.mp4", 7, info) != nil {
		t.Fatal("bad digest accepted")
	}
}

func TestCopyDurableReportsActualOutputDigest(t *testing.T) {
	root := t.TempDir()
	source, dest := filepath.Join(root, "source"), filepath.Join(root, "destination")
	content := []byte("a produced private fixture")
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	fp, err := copyDurable(source, dest)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	if fp.Size != int64(len(content)) || fp.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("bad fingerprint: %+v", fp)
	}
	if _, err := copyDurable(source, dest); err == nil {
		t.Fatal("existing destination overwritten")
	}
}

type identityFixtureMedia struct{}

func (identityFixtureMedia) Process(_ context.Context, _ MediaRequest, _, output string) (MediaInfo, error) {
	content := []byte("normalized mp4 fixture")
	if err := os.WriteFile(output, content, 0600); err != nil {
		return MediaInfo{}, err
	}
	sum := sha256.Sum256(content)
	return MediaInfo{Duration: 4000, Width: 640, Height: 360, ProducedSize: int64(len(content)), ProducedSHA256: hex.EncodeToString(sum[:])}, nil
}

func TestDownloadPublicationBindsProducedMediaIdentity(t *testing.T) {
	for _, kind := range []string{"download", "restore_download"} {
		t.Run(kind, func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			owner, p := fixture(t, s)
			_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
				q.URL = "https://www.youtube.com/watch?v=b1MKJ5gHig0"
				q.Media = ""
				q.Duration = 4000
				if kind == "download" {
					q.Segments = nil
					q.Stage = "preparing"
				}
				return enqueue(ctx, tx, owner, *q, kind)
			})
			if err != nil {
				t.Fatal(err)
			}
			worker := Worker{Store: s, Config: Config{Storage: t.TempDir()}, Media: identityFixtureMedia{}}
			if _, err = worker.Once(ctx); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, owner, p.ID)
			if err != nil || !currentMediaIdentity(got) {
				t.Fatalf("missing bound identity: %+v %v", got.MediaIdentity, err)
			}
			sum := sha256.Sum256([]byte("normalized mp4 fixture"))
			if got.MediaIdentity.SHA256 != hex.EncodeToString(sum[:]) {
				t.Fatal("wrong final digest")
			}
		})
	}
}

type missingIdentityFixtureMedia struct{}

func (missingIdentityFixtureMedia) Process(_ context.Context, _ MediaRequest, _, output string) (MediaInfo, error) {
	if err := os.WriteFile(output, []byte("unverified video"), 0600); err != nil {
		return MediaInfo{}, err
	}
	return MediaInfo{Duration: 4000, Width: 640, Height: 360}, nil
}

func TestDownloadWithoutProducerDigestDoesNotPublish(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.URL = "https://www.youtube.com/watch?v=b1MKJ5gHig0"
		q.Media = ""
		q.Duration = 4000
		q.Stage = "preparing"
		q.Segments = nil
		return enqueue(ctx, tx, owner, *q, "download")
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	worker := Worker{Store: s, Config: Config{Storage: root}, Media: missingIdentityFixtureMedia{}}
	if _, err = worker.Once(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.Media != "" || got.MediaIdentity != nil {
		t.Fatalf("unverified media published: %+v %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unverified file left behind: %v %v", entries, err)
	}
}

func TestIsolatedFinalCopyMatchesBrokerDigest(t *testing.T) {
	for _, tamper := range []bool{false, true} {
		t.Run(map[bool]string{false: "verified", true: "tampered"}[tamper], func(t *testing.T) {
			b := newTestBroker(t)
			m := isolatedFixture(t, b)
			b.execute = func(op *testOperation) []byte {
				if op.request.Profile == "media-probe" {
					return []byte(`{"streams":[{"codec_type":"video","width":640,"height":360},{"codec_type":"audio"}],"format":{"duration":"4"}}`)
				}
				return []byte("normalized media")
			}
			count := 0
			b.beforeAck = func(op *testOperation) {
				if op.request.Profile != "media-probe" {
					return
				}
				count++
				if tamper && count == 2 {
					key := hash(fmt.Sprintf("%s/%d/%d/%s", m.Job.ID, m.Job.MediaAttempt, m.Unit, "render"))
					if err := os.WriteFile(filepath.Join(m.operationDir(key), "result"), []byte("modified content"), 0600); err != nil {
						t.Error(err)
					}
				}
			}
			output := filepath.Join(m.Storage, "published.mp4")
			info, err := m.Process(context.Background(), MediaRequest{Operation: "prepare"}, testInput(t, m), output)
			if tamper {
				if err == nil {
					t.Fatal("modified broker output accepted")
				}
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatal("unverified copy left behind", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if info.ProducedSHA256 != digest([]byte("normalized media")) || info.ProducedSize != int64(len("normalized media")) {
				t.Fatalf("unexpected digest: %+v", info)
			}
		})
	}
}
