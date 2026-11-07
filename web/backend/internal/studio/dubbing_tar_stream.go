package studio

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"syscall"
)

const maxDubbingPartsTar = int64(1 << 30)

type tarContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *tarContextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(b)
}

// streamDubbingPartsTar emits deterministic USTAR directly to dst. The caller
// must supply server-owned paths and guarantee they remain immutable across the
// hash and upload passes; rehashing alone cannot protect against ABA changes.
// A partially written stream must never be committed by the caller.
func streamDubbingPartsTar(ctx context.Context, dst io.Writer, plan variableAudioManifest, files map[string]string) (inputFingerprint, error) {
	var empty inputFingerprint
	if dst == nil || plan.Version != 2 || plan.SampleRate != 48000 || plan.OutputSamples <= 0 || plan.OutputSamples > maxDubbingOutputSamples || len(plan.Parts) == 0 || len(plan.Parts) > 1000 {
		return empty, ErrConflict
	}
	var total, samples int64 = 1024, 0
	fileCount := 0
	for i, part := range plan.Parts {
		if part.Samples <= 0 || part.Samples > 60*48000 {
			return empty, ErrConflict
		}
		samples += part.Samples
		switch part.Kind {
		case "silence":
			if part.Name != "" || part.Size != 0 || part.SHA256 != "" {
				return empty, ErrConflict
			}
		case "audio":
			if part.Name != fmt.Sprintf("part-%04d.flac", i) || part.Size <= 0 || part.Size > 16<<20 || !validSHA(part.SHA256) || files[part.Name] == "" {
				return empty, ErrConflict
			}
			total += 512 + ((part.Size+511)/512)*512
			fileCount++
		default:
			return empty, ErrConflict
		}
	}
	if samples != plan.OutputSamples || total > maxDubbingPartsTar || len(files) != fileCount {
		return empty, ErrConflict
	}
	hash := sha256.New()
	tw := tar.NewWriter(io.MultiWriter(dst, hash))
	for _, part := range plan.Parts {
		if part.Kind == "silence" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		fd, err := syscall.Open(files[part.Name], syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return empty, err
		}
		file := os.NewFile(uintptr(fd), "part")
		st, err := file.Stat()
		if err != nil || !st.Mode().IsRegular() || st.Size() != part.Size {
			file.Close()
			return empty, ErrConflict
		}
		if err = tw.WriteHeader(&tar.Header{Name: part.Name, Mode: 0600, Size: part.Size, Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
			file.Close()
			return empty, err
		}
		ph := sha256.New()
		_, err = io.CopyN(io.MultiWriter(tw, ph), &tarContextReader{ctx: ctx, reader: file}, part.Size)
		closeErr := file.Close()
		if err != nil {
			return empty, err
		}
		if closeErr != nil {
			return empty, closeErr
		}
		if hex.EncodeToString(ph.Sum(nil)) != part.SHA256 {
			return empty, ErrConflict
		}
	}
	if err := tw.Close(); err != nil {
		return empty, err
	}
	return inputFingerprint{Size: total, SHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}

// uploadDubbingPartsTar performs the second pass directly into the request
// body. No archive file is created in the application. An early HTTP failure
// closes the pipe, so the writer cannot remain blocked after cancellation.
func (c *IsolatedClient) uploadDubbingPartsTar(ctx context.Context, id string, plan variableAudioManifest, files map[string]string, want inputFingerprint) error {
	base, err := operationPath(id)
	if err != nil || want.Size <= 0 || want.Size > maxDubbingPartsTar || !validSHA(want.SHA256) {
		return ErrConflict
	}
	reader, writer := io.Pipe()
	type result struct {
		fp  inputFingerprint
		err error
	}
	done := make(chan result, 1)
	go func() {
		fp, e := streamDubbingPartsTar(ctx, writer, plan, files)
		if e == nil && fp != want {
			e = ErrConflict
		}
		_ = writer.CloseWithError(e)
		done <- result{fp: fp, err: e}
	}()
	resp, requestErr := c.do(ctx, "PUT", base+"/inputs/parts.tar", reader, want.Size, map[string]string{"X-Content-SHA256": want.SHA256, "Content-Type": "application/octet-stream"})
	if resp != nil {
		resp.Body.Close()
	}
	_ = reader.CloseWithError(io.ErrClosedPipe)
	produced := <-done
	if requestErr != nil {
		return requestErr
	}
	if produced.err != nil || produced.fp != want {
		return ErrConflict
	}
	return nil
}
