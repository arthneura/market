package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/arthneura/arthneura-market/internal/deliver"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

// limits caps what a remote provider can make us download.
type limits struct {
	MaxChunks     int // max total_chunks we accept
	MaxChunkBytes int // max decoded bytes for one chunk
	MaxTotalBytes int // max decoded bytes for the whole payload
	NoEmpty       bool
}

// maxResp is the max HTTP body size for one /chunks/{i} response
// (base64 adds ~33%, plus room for the proof JSON).
func (l limits) maxResp() int64 {
	return int64(l.MaxChunkBytes)*2 + 64*1024
}

// verifyFailError means the provider delivered something that does not match
// the committed Merkle root. Hash is blake2b-256 of the bytes we received.
type verifyFailError struct {
	Index int
	Hash  [32]byte
	Msg   string
}

func (e *verifyFailError) Error() string {
	return fmt.Sprintf("chunk %d %s", e.Index, e.Msg)
}

// newClient returns an HTTP client with a timeout that never follows redirects.
func newClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// getJSON fetches target and decodes JSON, refusing bodies larger than maxBytes.
func getJSON(c *http.Client, target string, dest any, maxBytes int64) error {
	res, err := c.Get(target)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s -> %s", target, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > maxBytes {
		return fmt.Errorf("%s: response larger than %d bytes", target, maxBytes)
	}
	return json.Unmarshal(body, dest)
}

// fetchChunk downloads chunk i from base and verifies it against root.
// The provider must answer with exactly the index we asked for.
func fetchChunk(c *http.Client, base string, i, total int, root [32]byte, lim limits) ([]byte, error) {
	var box deliver.ChunkBox
	if err := getJSON(c, fmt.Sprintf("%s/chunks/%d", base, i), &box, lim.maxResp()); err != nil {
		return nil, err
	}
	raw, _, err := deliver.DecodeBox(box)
	if err != nil {
		return nil, fmt.Errorf("chunk %d: %w", i, err)
	}
	if len(raw) > lim.MaxChunkBytes {
		return nil, fmt.Errorf("chunk %d: %d bytes exceeds limit %d", i, len(raw), lim.MaxChunkBytes)
	}
	if lim.NoEmpty && len(raw) == 0 {
		return nil, fmt.Errorf("chunk %d is empty", i)
	}
	if box.Index != i {
		return nil, &verifyFailError{
			Index: i,
			Hash:  merkle.HashBytes(raw),
			Msg:   fmt.Sprintf("VERIFY FAIL: provider answered with index %d", box.Index),
		}
	}
	if !deliver.VerifyBox(box, total, root) {
		return nil, &verifyFailError{
			Index: i,
			Hash:  merkle.HashBytes(raw),
			Msg:   "VERIFY FAIL against board root",
		}
	}
	return raw, nil
}
