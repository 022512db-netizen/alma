package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// downloadStall is how long a download may go without a byte before its
// connection is given up and the rest asked for again.
var downloadStall = 45 * time.Second

// downloadTries is how many connections in a row may bring nothing.
const downloadTries = 4

// DownloadFile saves what u answers as the file out, of any size: straight
// to the disk, a broken connection resumed where it stopped (Range). out
// appears only once it is whole; a file that ends short is an error, never
// a shorter file (Discord: GuanM — a 64 MB file came as exactly 50 MB).
func (c *Client) DownloadFile(ctx context.Context, u, out string) error {
	f, err := os.CreateTemp(filepath.Dir(out), ".alma-download-*")
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	size, got := int64(-1), int64(0) // size -1: not told
	for idle := 0; ; {
		n, total, err := c.downloadPart(ctx, u, f, got, size)
		if size < 0 {
			size = total
		}
		got += n
		if err == nil && (size < 0 || got == size) {
			break
		}
		if err == nil {
			err = fmt.Errorf("got %d of %d bytes", got, size)
		}
		var he *Error
		if ctx.Err() != nil || errors.As(err, &he) || size < 0 || got > size {
			return err
		}
		if n > 0 {
			idle = 0
		} else if idle++; idle >= downloadTries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(idle) * time.Second):
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), out); err != nil {
		return err
	}
	done = true
	return nil
}

// downloadPart is one connection: appends what comes from byte from on to
// f, and answers how much that was and the file's size (-1: not told).
func (c *Client) downloadPart(ctx context.Context, u string, f *os.File, from, size int64) (n, total int64, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(downloadStall, cancel)
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Own(u), nil)
	if err != nil {
		return 0, size, err
	}
	req.Header.Set("Accept-Encoding", "identity") // the length is the file's
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, size-1))
	}
	hc := *c.HTTP
	hc.Timeout = 0 // the client's covers the whole body; the stall is the limit here
	resp, err := hc.Do(req)
	if err != nil {
		return 0, size, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := resp.Status
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return 0, size, &Error{Status: resp.StatusCode, Message: msg}
	}
	if from == 0 {
		size = resp.ContentLength
	} else if resp.StatusCode != http.StatusPartialContent {
		// The whole file again: skip what is here already.
		if _, err := io.CopyN(io.Discard, resp.Body, from); err != nil {
			return 0, size, err
		}
	}
	buf := make([]byte, 256<<10)
	for {
		m, rerr := resp.Body.Read(buf)
		if m > 0 {
			stall.Reset(downloadStall)
			if _, werr := f.Write(buf[:m]); werr != nil {
				return n, size, &Error{Message: werr.Error()} // a full disk: no use trying again
			}
			n += int64(m)
		}
		if rerr == io.EOF {
			return n, size, nil
		}
		if rerr != nil {
			return n, size, rerr
		}
	}
}
