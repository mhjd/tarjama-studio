package studio

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

type contextPCM struct{ Offset, Bytes int64 }

func inspectContextWAV(f *os.File) (contextPCM, error) {
	var zero contextPCM
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 44 || st.Size() > 16<<20 {
		return zero, ErrConflict
	}
	header := make([]byte, 12)
	if _, err = f.ReadAt(header, 0); err != nil {
		return zero, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" || int64(binary.LittleEndian.Uint32(header[4:8])) != st.Size()-8 {
		return zero, errors.New("WAV fragment incomplet")
	}
	format := false
	var data contextPCM
	for pos := int64(12); pos < st.Size(); {
		if pos+8 > st.Size() {
			return zero, ErrConflict
		}
		h := make([]byte, 8)
		if _, err = f.ReadAt(h, pos); err != nil {
			return zero, err
		}
		size := int64(binary.LittleEndian.Uint32(h[4:]))
		end := pos + 8 + size
		if end > st.Size() || end < pos {
			return zero, ErrConflict
		}
		switch string(h[:4]) {
		case "fmt ":
			if format || size < 16 || size > 1024 {
				return zero, ErrConflict
			}
			b := make([]byte, 16)
			if _, err = f.ReadAt(b, pos+8); err != nil {
				return zero, err
			}
			if binary.LittleEndian.Uint16(b[:2]) != 1 || binary.LittleEndian.Uint16(b[2:4]) != 1 || binary.LittleEndian.Uint32(b[4:8]) != 24000 || binary.LittleEndian.Uint32(b[8:12]) != 48000 || binary.LittleEndian.Uint16(b[12:14]) != 2 || binary.LittleEndian.Uint16(b[14:16]) != 16 {
				return zero, errors.New("Format PCM Qwen non qualifié")
			}
			format = true
		case "data":
			if !format || data.Bytes != 0 || size <= 0 || size%2 != 0 {
				return zero, ErrConflict
			}
			data = contextPCM{Offset: pos + 8, Bytes: size}
		}
		pos = end + size%2
		if pos > st.Size() {
			return zero, ErrConflict
		}
	}
	if !format || data.Bytes <= 0 {
		return zero, ErrConflict
	}
	return data, nil
}
func contextAudioPath(root, key string) (string, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || !strings.HasPrefix(key, "dub-") || !validSHA(strings.TrimPrefix(key, "dub-")) {
		return "", ErrConflict
	}
	return filepath.Join(root, key, "audio.wav"), nil
}
func verifyContextWAV(root, key string, n dubbingContextNode) (contextPCM, error) {
	var pcm contextPCM
	path, err := contextAudioPath(root, key)
	if err != nil {
		return pcm, err
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return pcm, err
	}
	defer file.Close()
	pcm, err = inspectContextWAV(file)
	if err != nil {
		return pcm, err
	}
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return pcm, err
	}
	duration := (pcm.Bytes/2*1000 + 12000) / 24000
	if hex.EncodeToString(h.Sum(nil)) != n.ArtifactSHA256 || duration != n.AudioMS {
		return pcm, errors.New("Empreinte ou durée du fragment modifiée")
	}
	return pcm, nil
}

type contextAssembledUnit struct {
	cp   DubbingCheckpoint
	path string
}

func (u contextAssembledUnit) Checkpoint() DubbingCheckpoint     { return u.cp }
func (u contextAssembledUnit) Acknowledge(context.Context) error { return nil }
func (u contextAssembledUnit) ArtifactPath() string              { return u.path }
func assembleContextWAV(ctx context.Context, root string, w DubbingWork, nodes []dubbingContextNode) (PreparedDubbingUnit, error) {
	if w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) || len(nodes) == 0 || len(nodes) > 64 {
		return nil, ErrConflict
	}
	parent, err := contextParentKey(w)
	if err != nil {
		return nil, err
	}
	p := w.Paragraphs[w.Ordinal]
	tree, err := newDubbingContextTree(parent, p.Text, p.Start, p.End)
	if err != nil {
		return nil, err
	}
	type input struct {
		path string
		node dubbingContextNode
		pcm  contextPCM
	}
	var inputs []input
	var size int64
	cursor := 0
	for _, n := range nodes {
		if n.Start != cursor || n.End <= n.Start || n.End > len(p.Text) || n.State != "complete" || !n.Acknowledged {
			return nil, ErrConflict
		}
		cursor = n.End
		key := "dub-" + contextHash("tarjama-context-v1:"+tree.ParentKey+":"+n.Path+":"+contextHash(p.Text[n.Start:n.End]))
		if n.ArtifactKey != "" {
			key = n.ArtifactKey
		}
		pcm, e := verifyContextWAV(root, key, n)
		if e != nil {
			return nil, e
		}
		if size > 24000*2*60-pcm.Bytes {
			return nil, errors.New("Audio du paragraphe au-delà de 60 secondes")
		}
		size += pcm.Bytes
		path, _ := contextAudioPath(root, key)
		inputs = append(inputs, input{path, n, pcm})
	}
	if cursor != len(p.Text) {
		return nil, ErrConflict
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	target, err := contextAudioPath(root, key)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(target)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	out, err := os.CreateTemp(dir, "audio-*.partial")
	if err != nil {
		return nil, err
	}
	defer os.Remove(out.Name())
	closed := false
	defer func() {
		if !closed {
			out.Close()
		}
	}()
	header := make([]byte, 44)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:], uint32(36+size))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 24000)
	binary.LittleEndian.PutUint32(header[28:], 48000)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(size))
	hash := sha256.New()
	writer := io.MultiWriter(out, hash)
	if _, err = writer.Write(header); err != nil {
		return nil, err
	}
	for _, in := range inputs {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(in.path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if e != nil {
			return nil, e
		}
		before, e := f.Stat()
		if e != nil {
			f.Close()
			return nil, e
		}
		_, e = io.CopyN(writer, io.NewSectionReader(f, in.pcm.Offset, in.pcm.Bytes), in.pcm.Bytes)
		if e == nil {
			h := sha256.New()
			_, e = io.Copy(h, f)
			if e == nil && hex.EncodeToString(h.Sum(nil)) != in.node.ArtifactSHA256 {
				e = ErrConflict
			}
		}
		after, statErr := f.Stat()
		f.Close()
		if e != nil {
			return nil, e
		}
		if statErr != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return nil, ErrConflict
		}
	}
	if err = out.Sync(); err != nil {
		return nil, err
	}
	if err = out.Close(); err != nil {
		return nil, err
	}
	closed = true
	if err = os.Rename(out.Name(), target); err != nil {
		return nil, err
	}
	if err = syncDirectory(dir); err != nil {
		return nil, err
	}
	return contextAssembledUnit{path: target, cp: DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(hash.Sum(nil)), AudioMS: (size/2*1000 + 12000) / 24000, SourceMS: p.End - p.Start, TextChars: utf8.RuneCountInString(p.Text), Acknowledged: true}}, nil
}
