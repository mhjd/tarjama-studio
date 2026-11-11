package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const contextVocabProfile = "tarjama-tts-qwen-vocab-v1"

type contextCountJSON struct {
	Version int `json:"version"`
	Wrapped int `json:"wrapped_tokens"`
	Prompt  int `json:"prompt_positions_with_voice"`
	Context int `json:"context_tokens"`
	Frames  int `json:"frame_limit"`
}
type contextCountCache struct {
	Version   int    `json:"version"`
	InputSHA  string `json:"input_sha256"`
	RemoteID  string `json:"remote_id"`
	OutputSHA string `json:"output_sha256"`
	Output    []byte `json:"output"`
}
type brokerContextCounter struct {
	Client *IsolatedClient
	Root   string
	Poll   time.Duration
}

func decodeContextCount(raw []byte) (contextCountJSON, error) {
	var out contextCountJSON
	if len(raw) == 0 || len(raw) > 4096 {
		return out, ErrConflict
	}
	tokens := json.NewDecoder(bytes.NewReader(raw))
	tokens.UseNumber()
	if uniqueJSON(tokens, 0) != nil {
		return out, ErrConflict
	}
	if _, err := tokens.Token(); err != io.EOF {
		return out, ErrConflict
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || out.Version != 1 || out.Wrapped <= 0 || out.Wrapped > 1<<20 || out.Prompt != out.Wrapped+3 || out.Context != 1536 || out.Frames != 768 {
		return contextCountJSON{}, errors.New("Comptage Qwen incohérent")
	}
	return out, nil
}
func (c *brokerContextCounter) Count(ctx context.Context, payload []byte) (contextCountReceipt, error) {
	var empty contextCountReceipt
	if c.Client == nil || !filepath.IsAbs(c.Root) || len(payload) > 16000 {
		return empty, ErrConflict
	}
	if _, err := contextTextFromPayload(payload); err != nil {
		return empty, err
	}
	sum := sha256.Sum256(payload)
	inputSHA := hex.EncodeToString(sum[:])
	key := "dub-" + contextHash("tarjama-vocab-v1:"+inputSHA)
	dir := filepath.Join(c.Root, key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return empty, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return empty, err
	}
	defer lock.Close()
	cachePath := filepath.Join(dir, "count.json")
	finish := func(cache contextCountCache) (contextCountReceipt, error) {
		if cache.Version != 1 || cache.InputSHA != inputSHA || !safeID.MatchString(cache.RemoteID) || contextHash(string(cache.Output)) != cache.OutputSHA {
			return empty, ErrConflict
		}
		data, err := decodeContextCount(cache.Output)
		if err != nil {
			return empty, err
		}
		// Cache is durable before ACK. Replays never recompute because ACK was lost.
		if err = c.Client.action(ctx, cache.RemoteID, "ack"); err != nil {
			return empty, err
		}
		return contextCountReceipt{RemoteID: cache.RemoteID, WrappedTokens: data.Wrapped, PromptPositions: data.Prompt, ContextTokens: data.Context, FrameLimit: data.Frames}, nil
	}
	if st, x := os.Lstat(cachePath); x == nil {
		if !st.Mode().IsRegular() || st.Size() > 8192 {
			return empty, ErrConflict
		}
		file, x := os.OpenFile(cachePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if x != nil {
			return empty, x
		}
		raw, x := io.ReadAll(io.LimitReader(file, 8193))
		file.Close()
		if x != nil {
			return empty, x
		}
		if len(raw) > 8192 {
			return empty, ErrConflict
		}
		var cache contextCountCache
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&cache) != nil || decoder.Decode(new(any)) != io.EOF {
			return empty, ErrConflict
		}
		return finish(cache)
	} else if !errors.Is(x, os.ErrNotExist) {
		return empty, x
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	op, err := c.Client.create(bounded, operationRequest{Key: key, Profile: contextVocabProfile, Params: map[string]string{}})
	if err != nil {
		return empty, err
	}
	base, err := operationPath(op.ID)
	if err != nil {
		return empty, err
	}
	expected := inputFingerprint{Size: int64(len(payload)), SHA256: inputSHA}
	var current dubbingRemote
	status := func() error {
		if e := c.Client.json(bounded, "GET", base, nil, &current); e != nil {
			return e
		}
		if current.ID != op.ID {
			return ErrConflict
		}
		return nil
	}
	if err = status(); err != nil {
		return empty, err
	}
	if current.State == "staging" {
		if prior, ok := current.Inputs["text.txt"]; ok {
			if prior != expected {
				return empty, ErrConflict
			}
		} else {
			res, e := c.Client.do(bounded, "PUT", base+"/inputs/text.txt", bytes.NewReader(payload), int64(len(payload)), map[string]string{"Content-Type": "application/octet-stream", "X-Content-SHA256": inputSHA})
			if e != nil {
				return empty, e
			}
			res.Body.Close()
		}
		if err = c.Client.action(bounded, op.ID, "start"); err != nil {
			return empty, err
		}
	}
	interval := c.Poll
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	for {
		if err = status(); err != nil {
			return empty, err
		}
		if current.Inputs["text.txt"] != expected {
			return empty, ErrConflict
		}
		if current.State == "succeeded" {
			break
		}
		if !dubbingRemotePending(current.State) {
			return empty, errors.New("Comptage vocal non terminé ; conserver le reçu")
		}
		select {
		case <-bounded.Done():
			return empty, bounded.Err()
		case <-time.After(interval):
		}
	}
	output, ok := current.Outputs["token-count.json"]
	if !ok || output.Size <= 0 || output.Size > 4096 || !validSHA(output.SHA256) {
		return empty, ErrConflict
	}
	res, err := c.Client.do(bounded, "GET", base+"/outputs/token-count.json", nil, 0, nil)
	if err != nil {
		return empty, err
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	res.Body.Close()
	if err != nil {
		return empty, err
	}
	if int64(len(raw)) != output.Size || contextHash(string(raw)) != output.SHA256 {
		return empty, ErrConflict
	}
	if _, err = decodeContextCount(raw); err != nil {
		return empty, err
	}
	cache := contextCountCache{Version: 1, InputSHA: inputSHA, RemoteID: op.ID, OutputSHA: output.SHA256, Output: raw}
	data, err := json.Marshal(cache)
	if err != nil {
		return empty, err
	}
	file, err := os.CreateTemp(dir, "count-*.partial")
	if err != nil {
		return empty, err
	}
	partial := file.Name()
	defer os.Remove(partial)
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return empty, err
	}
	if closeErr != nil {
		return empty, closeErr
	}
	if err = os.Rename(partial, cachePath); err != nil {
		return empty, err
	}
	if err = syncDirectory(dir); err != nil {
		return empty, err
	}
	return finish(cache)
}
