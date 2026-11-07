package main

import (
	"bytes"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/nupdate"
)

// The release flow of origin's publish-platform.yml, for a native release
// folder: verify every advertised file is staged, hold back a feed the
// host already serves a newer version in, upload artifacts before the
// feeds that advertise them, then check the host serves each file with
// the staged bytes. Uploading is whatever -upload-cmd does: almapack has
// no credentials of its own and never picks a host.

// k2Backoff is the wait between retries of an upload or a check.
var k2Backoff = 2 * time.Second

type k2Feed struct {
	name string // native-mac.yml, ...
	feed *nupdate.Feed
}

// k2VerifyRelease checks a release folder: every feed parses, is a native
// feed, and every file it lists is there with its size and sha512, with a
// blockmap (when there is one) that covers the file.
func k2VerifyRelease(dir string) ([]k2Feed, error) {
	ymls, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
	var feeds []k2Feed
	var problems []string
	for _, y := range ymls {
		b, err := os.ReadFile(y)
		if err != nil {
			return nil, err
		}
		f, err := nupdate.ParseFeed(string(b))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(y), err))
			continue
		}
		if f.Product != nupdate.Product {
			problems = append(problems, fmt.Sprintf("%s: product %q, not %q", filepath.Base(y), f.Product, nupdate.Product))
			continue
		}
		if len(f.Files) == 0 {
			problems = append(problems, filepath.Base(y)+" lists no files")
		}
		for _, file := range f.Files {
			if err := k2VerifyFile(dir, file); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(y), err))
			}
		}
		if f.Path != "" && !k2Lists(f, f.Path) {
			problems = append(problems, fmt.Sprintf("%s: path %s is not among its files", filepath.Base(y), f.Path))
		}
		feeds = append(feeds, k2Feed{filepath.Base(y), f})
		logf("%s: v%s, %d file(s) verified", filepath.Base(y), f.Version, len(f.Files))
	}
	if len(feeds) == 0 && len(problems) == 0 {
		problems = append(problems, "no feeds in "+dir)
	}
	if len(problems) > 0 {
		return nil, errors.New("release " + dir + ":\n  " + strings.Join(problems, "\n  "))
	}
	return feeds, nil
}

func k2Lists(f *nupdate.Feed, url string) bool {
	for _, file := range f.Files {
		if file.URL == url {
			return true
		}
	}
	return false
}

func k2VerifyFile(dir string, file nupdate.File) error {
	if file.URL != filepath.Base(file.URL) || file.URL == "" {
		return fmt.Errorf("%q is not a file of the release folder", file.URL)
	}
	path := filepath.Join(dir, file.URL)
	sum, size, err := sha512File(path)
	if err != nil {
		return fmt.Errorf("%s is advertised but not staged: %v", file.URL, err)
	}
	if size != file.Size {
		return fmt.Errorf("%s is %d bytes, the feed says %d", file.URL, size, file.Size)
	}
	if sum != file.SHA512 {
		return fmt.Errorf("%s: sha512 differs from the feed's", file.URL)
	}
	if b, err := os.ReadFile(path + ".blockmap"); err == nil {
		bm, err := nupdate.ParseBlockmap(b)
		if err != nil {
			return fmt.Errorf("%s.blockmap: %v", file.URL, err)
		}
		var covered int64
		for _, n := range bm.Files[0].Sizes {
			covered += n
		}
		if covered != size {
			return fmt.Errorf("%s.blockmap covers %d bytes of %d", file.URL, covered, size)
		}
	}
	return nil
}

// k2Publish verifies dir, then uploads it with uploadCmd and checks base
// serves it.
func k2Publish(dir, base, uploadCmd string) error {
	if base == "" || uploadCmd == "" {
		return errors.New("-publish needs -publish-url and -upload-cmd")
	}
	base = strings.TrimRight(base, "/") + "/"
	feeds, err := k2VerifyRelease(dir)
	if err != nil {
		return err
	}
	var artifacts, publish []string
	seen := map[string]bool{}
	for _, f := range feeds {
		for _, file := range f.feed.Files {
			for _, name := range []string{file.URL, file.URL + ".blockmap"} {
				if !seen[name] && exists(filepath.Join(dir, name)) {
					seen[name] = true
					artifacts = append(artifacts, name)
				}
			}
		}
		live, err := k2LiveVersion(base + f.name)
		switch {
		case err != nil:
			return fmt.Errorf("%s%s: %w", base, f.name, err)
		case live != "" && nupdate.Compare(live, f.feed.Version) > 0:
			logf("warning: %s already serves v%s, newer than v%s: not replacing it", f.name, live, f.feed.Version)
		default:
			if live == "" {
				live = "none"
			}
			logf("%s: live %s -> v%s", f.name, live, f.feed.Version)
			publish = append(publish, f.name)
		}
	}
	sort.Strings(artifacts)
	logf("Uploading %d artifact(s), then %d feed(s)", len(artifacts), len(publish))
	if err := k2UploadAll(dir, uploadCmd, artifacts, 4); err != nil {
		return err
	}
	if err := k2UploadAll(dir, uploadCmd, publish, 1); err != nil {
		return err
	}
	var problems []string
	for _, name := range append(artifacts, publish...) {
		if err := k2CheckServed(base, dir, name); err != nil {
			problems = append(problems, err.Error())
		} else {
			logf("ok %s%s", base, name)
		}
	}
	if len(problems) > 0 {
		return errors.New("the host does not serve what was uploaded:\n  " + strings.Join(problems, "\n  "))
	}
	logf("Published %s to %s", dir, base)
	return nil
}

// k2LiveVersion is the version a served feed has ("" when there is none
// yet).
func k2LiveVersion(url string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", errors.New(resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	f, err := nupdate.ParseFeed(string(b))
	if err != nil {
		return "", nil // not a feed (yet): replace it
	}
	return f.Version, nil
}

// k2UploadAll runs uploadCmd for each name, n at a time, retrying each up
// to four times.
func k2UploadAll(dir, uploadCmd string, names []string, n int) error {
	sem := make(chan struct{}, n)
	var mu sync.Mutex
	var errs []string
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		sem <- struct{}{}
		go func(name string) {
			defer wg.Done()
			defer func() { <-sem }()
			var err error
			for attempt := 1; attempt <= 4; attempt++ {
				if attempt > 1 {
					time.Sleep(time.Duration(attempt) * k2Backoff)
				}
				cmd := exec.Command("sh", "-c", uploadCmd)
				cmd.Env = append(os.Environ(), "FILE="+filepath.Join(dir, name), "NAME="+name)
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				if err = cmd.Run(); err == nil {
					logf("Uploaded %s", name)
					return
				}
				logf("upload of %s (attempt %d): %v %s", name, attempt, err, strings.TrimSpace(out.String()))
			}
			mu.Lock()
			errs = append(errs, fmt.Sprintf("%s: %v", name, err))
			mu.Unlock()
		}(name)
	}
	wg.Wait()
	if len(errs) > 0 {
		return errors.New("upload failed:\n  " + strings.Join(errs, "\n  "))
	}
	return nil
}

// k2CheckServed fetches name from base and compares it with the staged
// file: byte count and sha512.
func k2CheckServed(base, dir, name string) error {
	want, size, err := sha512File(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			time.Sleep(k2Backoff)
		}
		last = func() error {
			req, _ := http.NewRequest(http.MethodGet, base+name, nil)
			req.Header.Set("Cache-Control", "no-cache")
			resp, err := (&http.Client{Timeout: 30 * time.Minute}).Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("%s%s answered %s", base, name, resp.Status)
			}
			h := sha512.New()
			n, err := io.Copy(h, resp.Body)
			if err != nil {
				return err
			}
			if n != size {
				return fmt.Errorf("%s%s serves %d bytes, the staged file is %d", base, name, n, size)
			}
			if base64.StdEncoding.EncodeToString(h.Sum(nil)) != want {
				return fmt.Errorf("%s%s serves other bytes than the staged file", base, name)
			}
			return nil
		}()
		if last == nil {
			return nil
		}
	}
	return last
}
