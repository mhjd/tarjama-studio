package studio

import (
	"context"
	"encoding/binary"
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
