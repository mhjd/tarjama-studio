package studio

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func contextTestWAV(pcm []byte) []byte {
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1)
	binary.LittleEndian.PutUint16(h[22:], 1)
	binary.LittleEndian.PutUint32(h[24:], 24000)
	binary.LittleEndian.PutUint32(h[28:], 48000)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
	return append(h, pcm...)
}
func TestContextWAVAssemblyPreservesPCM(t *testing.T) {
	root := t.TempDir()
	w, _, _ := contextExecutionFixture()
	parent, _ := contextParentKey(w)
	p := w.Paragraphs[0]
	tree, _ := newDubbingContextTree(parent, p.Text, p.Start, p.End)
	if err := tree.split(p.Text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	nodes, _ := tree.leaves(p.Text)
	var expected []byte
	for i := range nodes {
		pcm := make([]byte, 4800)
		for j := range pcm {
			pcm[j] = byte(i + 1)
		}
		raw := contextTestWAV(pcm)
		key, _ := tree.fragmentKey(p.Text, nodes[i].Path)
		path, _ := contextAudioPath(root, key)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		nodes[i].State = "complete"
		nodes[i].Acknowledged = true
		nodes[i].ArtifactSHA256 = contextHash(string(raw))
		nodes[i].AudioMS = 100
		expected = append(expected, pcm...)
	}
	unit, err := assembleContextWAV(context.Background(), root, w, nodes)
	if err != nil {
		t.Fatal(err)
	}
	path := unit.(contextAssembledUnit).path
	raw, err := os.ReadFile(path)
	if err != nil || string(raw[44:]) != string(expected) {
		t.Fatal("PCM changed", err)
	}
	if unit.Checkpoint().AudioMS != 200 || unit.Checkpoint().ArtifactSHA256 != contextHash(string(raw)) || !unit.Checkpoint().Acknowledged {
		t.Fatal("invalid parent checkpoint")
	}
	if _, err = assembleContextWAV(context.Background(), root, w, nodes); err != nil {
		t.Fatal("replay", err)
	}
	childKey, _ := tree.fragmentKey(p.Text, nodes[0].Path)
	child, _ := contextAudioPath(root, childKey)
	if err = os.WriteFile(child, raw[:30], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = assembleContextWAV(context.Background(), root, w, nodes); err == nil {
		t.Fatal("truncated child accepted")
	}
}
func TestContextWAVRejectsFormatsAndTruncation(t *testing.T) {
	for _, mode := range []string{"header", "format", "data"} {
		raw := contextTestWAV(make([]byte, 48))
		switch mode {
		case "header":
			raw[0] = 'X'
		case "format":
			binary.LittleEndian.PutUint32(raw[24:], 48000)
		case "data":
			raw = raw[:len(raw)-2]
		}
		path := filepath.Join(t.TempDir(), "audio.wav")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = inspectContextWAV(f)
		f.Close()
		if err == nil {
			t.Fatal("bad WAV accepted", mode)
		}
	}
}

func TestContextWAVMixedLegacyAndRetryKeysSurviveReload(t *testing.T) {
	root := t.TempDir()
	w, _, _ := contextExecutionFixture()
	p := w.Paragraphs[0]
	parent, _ := contextParentKey(w)
	tree, err := newDubbingContextTree(parent, p.Text, p.Start, p.End)
	if err != nil {
		t.Fatal(err)
	}
	if err = tree.split(p.Text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	leaves, err := tree.leaves(p.Text)
	if err != nil || len(leaves) != 2 {
		t.Fatal(err)
	}
	var expected []byte
	for i, n := range leaves {
		base, err := tree.fragmentKey(p.Text, n.Path)
		if err != nil {
			t.Fatal(err)
		}
		key := base
		if i == 1 {
			key = "dub-" + contextHash("synthetic-retry:"+base)
		}
		pcm := make([]byte, 4800)
		for j := range pcm {
			pcm[j] = byte(i + 1)
		}
		raw := contextTestWAV(pcm)
		file, _ := contextAudioPath(root, key)
		if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		before := tree
		before.Nodes = append([]dubbingContextNode(nil), tree.Nodes...)
		remote := strings.Repeat(string(rune('a'+i)), 32)
		if i == 0 {
			err = tree.completeGuarded(p.Text, n.Path, remote, contextHash(string(raw)), 100, qualifiedContextRunnerSHA)
		} else {
			err = tree.completeGuarded(p.Text, n.Path, remote, contextHash(string(raw)), 100, qualifiedContextRunnerSHA, key)
		}
		if err != nil || validateContextAdvance(before, tree, p.Text) != nil {
			t.Fatal("completion not durable", err)
		}
		// Leave the retried leaf complete but unacknowledged to simulate a
		// crash after durable output and before the broker ACK.
		if i == 0 {
			if err = tree.acknowledge(p.Text, n.Path, remote); err != nil {
				t.Fatal(err)
			}
		}
		expected = append(expected, pcm...)
	}
	encoded, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	var restored dubbingContextTree
	if err = json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	nodes, err := restored.leaves(p.Text)
	if err != nil {
		t.Fatal(err)
	}
	if nodes[0].ArtifactKey != "" || nodes[1].ArtifactKey == "" {
		t.Fatal("mixed provenance lost")
	}
	if key, err := contextFragmentKeyForWork(w, restored, p.Text, nodes[1]); err != nil || key != nodes[1].ArtifactKey {
		t.Fatal("retry key not reused after reload", key, err)
	}
	if nodes[1].Acknowledged {
		t.Fatal("crash fixture already acknowledged")
	}
	if err = restored.acknowledge(p.Text, nodes[1].Path, nodes[1].RemoteID); err != nil {
		t.Fatal("ACK after reload", err)
	}
	nodes, err = restored.leaves(p.Text)
	if err != nil || !nodes[1].Acknowledged {
		t.Fatal("durable ACK after reload", err)
	}
	unit, err := assembleContextWAV(context.Background(), root, w, nodes)
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(unit.(contextAssembledUnit).path)
	if err != nil || string(output[44:]) != string(expected) {
		t.Fatal("mixed audio mismatch", err)
	}
}
