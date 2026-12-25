package nupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Updater checks a Config's feed and installs what it offers.
type Updater struct {
	Config *Config
	// Client fetches feeds and artifacts (default: a client with a timeout
	// on the feed and none on the download, which the context bounds).
	Client *http.Client
	// Pid is the process the swap helper waits for (default: this one).
	Pid int

	// CacheDir keeps the base zip of differential downloads
	// (c3_differential.go); empty turns them off.
	CacheDir string

	// NotesURL lists the releases' notes (ReleasesURL), so an update
	// several versions ahead shows every version's changes; empty keeps
	// the feed's own notes.
	NotesURL string
	// NotesFeedURL (ReleasesAtomURL) stands in when NotesURL fails.
	NotesFeedURL string
	// NotesBesideFeed reads the notes from NotesListFile next to the feed
	// first, and from NotesURL when that fails or lags the feed.
	NotesBesideFeed bool
	// Language is the UI language ("zh", "ja", "en"; i18n.Language): the
	// notes show its translation where a release carries one, English
	// otherwise. Nil reads English.
	Language func() string

	mu     sync.Mutex
	staged string // work dir of the update the helper will swap in
	// stagedVersion and helper go with staged (hd1_supersede.go).
	stagedVersion string
	helper        *os.Process
	c3InFlight    atomic.Int32 // downloads in flight (the pre-warm waits)
	// marked: MarkRelaunch or MarkQuit told the staged update's helper
	// to install it, so a newer download is discarded (hd1_supersede.go).
	marked bool
}

// Update is a newer version the feed offers.
type Update struct {
	Version string
	Notes   string
	File    File
	// URL is File.URL resolved against the feed.
	URL string

	u           *Updater
	incremental atomic.Bool // the download in flight is differential
	k2Kind      string      // the installer or AppImage File is (k2_kinds.go)
}

// ErrNoUpdate is returned by Check when the feed offers nothing newer.
var ErrNoUpdate = errors.New("nupdate: up to date")

func (u *Updater) client() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return http.DefaultClient
}

// checkURL refuses anything but https, except http to a loopback address
// (a local test feed).
func checkURL(raw string) (*url.URL, error) {
	p, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	switch p.Scheme {
	case "https":
		return p, nil
	case "http":
		host := p.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
			return p, nil
		}
	}
	return nil, fmt.Errorf("nupdate: refusing %q (https only)", raw)
}

// Check fetches the feed and returns the update it offers, or ErrNoUpdate.
func (u *Updater) Check(ctx context.Context) (*Update, error) {
	c := u.Config
	if c == nil {
		return nil, ErrNotPackaged
	}
	if c.OfficialDisabled() {
		return nil, errors.New("nupdate: official updates are disabled on this custom build")
	}
	feedURL, err := checkURL(c.FeedURL())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := u.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nupdate: %s: %s", feedURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	feed, err := ParseFeed(string(body))
	if err != nil {
		return nil, fmt.Errorf("nupdate: %s: %w", feedURL, err)
	}
	if feed.Product != c.Product {
		return nil, fmt.Errorf("nupdate: %s is not a %s feed (product %q)", feedURL, c.Product, feed.Product)
	}
	if Compare(feed.Version, c.Version) <= 0 {
		return nil, ErrNoUpdate
	}
	file, kind, ok := k2PickFile(feed, c) // k2_kinds.go: the installer or AppImage, else PickFile
	if !ok {
		return nil, fmt.Errorf("nupdate: %s has no %s-%s zip", feedURL, OSName(c.GOOS), ArchName(c.GOARCH))
	}
	ref, err := url.Parse(file.URL)
	if err != nil {
		return nil, err
	}
	abs := feedURL.ResolveReference(ref)
	if _, err := checkURL(abs.String()); err != nil {
		return nil, err
	}
	notes := feed.ReleaseNotes // English: the workflow keeps translations out of the feeds
	if notesSection.MatchString(notes) {
		notes = localizeNotes(notes, u.language())
	}
	if all, err := u.notesSince(ctx, feedURL, c.Version, feed.Version); err != nil {
		log.Printf("nupdate: release notes since %s: %v", c.Version, err)
	} else if all != "" {
		// The releases list can lag the feed by a moment: keep the
		// offered version's own notes on top.
		if first, _, _ := strings.Cut(all, "\n"); strings.TrimSpace(first) != "## "+feed.Version && strings.TrimSpace(notes) != "" {
			all = strings.TrimSpace(notes) + "\n\n" + all
		}
		notes = all
	}
	return &Update{Version: feed.Version, Notes: notes, File: file, URL: abs.String(), u: u, k2Kind: kind}, nil
}

// PickFile chooses the feed's zip for a platform: one named
// …-<os>-<arch>.zip, else a universal …-<os>.zip.
func PickFile(f *Feed, goos, goarch string) (File, bool) {
	osn, arch := OSName(goos), ArchName(goarch)
	var fallback *File
	for i, file := range f.Files {
		name := strings.ToLower(file.URL)
		if i := strings.LastIndexAny(name, "/?"); i >= 0 && name[i] == '/' {
			name = name[i+1:]
		}
		if file.SHA512 == "" || !strings.HasSuffix(name, ".zip") {
			continue
		}
		if strings.HasSuffix(name, "-"+osn+"-"+arch+".zip") {
			return file, true
		}
		if fallback == nil && (strings.HasSuffix(name, "-"+osn+".zip") || strings.HasSuffix(name, "-"+osn+"-universal.zip")) {
			fallback = &f.Files[i]
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return File{}, false
}

// Staged reports whether an update waits to be swapped in at exit.
func (u *Updater) Staged() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.staged != ""
}

// MarkRelaunch asks the swap helper to open the app again after it has
// swapped the update in. The caller then quits the app.
func (u *Updater) MarkRelaunch() error {
	return u.hd1Mark("relaunch")
}

// Install downloads the update, verifies it, unpacks and checks it next to
// the installed app, and starts the helper that swaps it in once this
// process exits. progress, if not nil, is told the bytes downloaded.
func (up *Update) Install(ctx context.Context, progress func(done, total int64)) error {
	u := up.u
	c := u.Config
	if u.hd1AlreadyStaged(up.Version) {
		return nil // hd1_supersede.go: downloaded once already
	}
	if up.k2Kind != "" {
		return up.k2Install(ctx, progress) // k2_kinds.go
	}
	parent := filepath.Dir(c.Target)
	admin := c.ad1NeedsAdmin() // ad1_admin.go: stage under the caches, swap as root
	if admin {
		root, err := ad1WorkRoot()
		if err == nil {
			err = os.MkdirAll(root, 0o755)
		}
		if err != nil {
			return fmt.Errorf("nupdate: %w", err)
		}
		parent = root
	}
	cleanStale(parent, filepath.Base(c.Target), u.hd1StagedDir())
	work, err := os.MkdirTemp(parent, "."+filepath.Base(c.Target)+".update-")
	if err != nil {
		return fmt.Errorf("nupdate: %w", err)
	}
	hideDir(work)
	if admin {
		if err := ad1Stage(work); err != nil {
			os.RemoveAll(work)
			return fmt.Errorf("nupdate: %w", err)
		}
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(work)
		}
	}()
	zipPath := filepath.Join(work, "update.zip")
	if err := u.download(ctx, up, zipPath, progress); err != nil {
		return err
	}
	unpacked := filepath.Join(work, "new")
	if err := unpack(c.GOOS, zipPath, unpacked); err != nil {
		return fmt.Errorf("nupdate: unpack: %w", err)
	}
	u.c3KeepBase(zipPath) // the next differential download's base
	newApp, err := soleEntry(unpacked)
	if err != nil {
		return err
	}
	if err := verifyApp(c, newApp, up.Version); err != nil {
		return err
	}
	pid := u.Pid
	if pid == 0 {
		pid = os.Getpid()
	}
	cmd, err := startHelper(c, work, newApp, pid)
	if err != nil {
		return fmt.Errorf("nupdate: helper: %w", err)
	}
	if err := u.hd1Stage(work, up.Version, cmd); err != nil {
		return err // the app is going with the update staged before
	}
	ok = true
	return nil
}

// StallTimeout is how long a download may go without a byte before it
// gives up, so a dead connection ends in an error the user can retry
// instead of "Downloading…" forever (T3Code #26244).
var StallTimeout = 60 * time.Second

// ErrStalled is a download that received nothing for StallTimeout.
var ErrStalled = errors.New("nupdate: the download stalled (no data for a while); try again")

func (u *Updater) download(ctx context.Context, up *Update, dst string, progress func(done, total int64)) (err error) {
	u.c3InFlight.Add(1)
	defer u.c3InFlight.Add(-1)
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	idle := time.AfterFunc(StallTimeout, func() { stop(ErrStalled) })
	defer idle.Stop()
	defer func() {
		if err != nil && errors.Is(context.Cause(ctx), ErrStalled) {
			err = ErrStalled
		}
	}()
	inner := progress
	progress = func(done, total int64) {
		idle.Reset(StallTimeout)
		if inner != nil {
			inner(done, total)
		}
	}
	if err := u.c3Download(ctx, up, dst, progress); err == nil {
		return nil
	} else if ctx.Err() != nil {
		return ctx.Err()
	} else if up.incremental.Swap(false) {
		log.Printf("updater: differential download fell back to a full download: %v", err)
	}
	if up.File.Size >= pdMinSize && up.File.SHA512 != "" {
		// fd1_parallel.go
		err := u.pdDownload(ctx, up, dst, progress)
		if !errors.Is(err, errPDNoRanges) {
			return err
		}
		log.Printf("updater: %s ignores Range; downloading it in one stream", up.URL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, up.URL, nil)
	if err != nil {
		return err
	}
	resp, err := u.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("nupdate: %s: %s", up.URL, resp.Status)
	}
	total := up.File.Size
	if total <= 0 {
		total = resp.ContentLength
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha512.New()
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			h.Write(buf[:n])
			done += int64(n)
			if up.File.Size > 0 && done > up.File.Size {
				return fmt.Errorf("nupdate: %s is larger than the feed's %d bytes", up.URL, up.File.Size)
			}
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if up.File.Size > 0 && done != up.File.Size {
		return fmt.Errorf("nupdate: downloaded %d bytes, the feed says %d", done, up.File.Size)
	}
	if got := base64.StdEncoding.EncodeToString(h.Sum(nil)); got != up.File.SHA512 {
		return fmt.Errorf("nupdate: sha512 mismatch: got %s, the feed says %s", got, up.File.SHA512)
	}
	return f.Close()
}

// cleanStale removes work dirs of updates that never got swapped in,
// except keep: the update staged now. A newer download runs beside it
// (the app checks on while one waits), and until that one is staged
// the older one must stay installable, however long it has waited.
func cleanStale(parent, base, keep string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "."+base+".update-") || filepath.Join(parent, e.Name()) == keep {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

func unpack(goos, zipPath, dst string) error {
	if goos == "darwin" {
		// ditto keeps what a signed bundle needs (symlinks in frameworks,
		// extended attributes) and drops the __MACOSX sidecar of
		// `ditto -c -k --sequesterRsrc`.
		if out, err := exec.Command("/usr/bin/ditto", "-x", "-k", zipPath, dst).CombinedOutput(); err != nil {
			return fmt.Errorf("%v: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}
	return unzip(zipPath, dst)
}

// unzip extracts a zip, refusing entries that leave dst.
func unzip(zipPath, dst string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	root, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	for _, zf := range r.File {
		name := filepath.FromSlash(zf.Name)
		if strings.HasPrefix(zf.Name, "__MACOSX/") {
			continue
		}
		p := filepath.Join(root, name)
		if p != root && !strings.HasPrefix(p, root+string(filepath.Separator)) {
			return fmt.Errorf("entry %q leaves the archive", zf.Name)
		}
		mode := zf.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		case mode&os.ModeSymlink != 0:
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			target, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			t := filepath.FromSlash(string(target))
			if filepath.IsAbs(t) {
				return fmt.Errorf("entry %q links outside the archive", zf.Name)
			}
			if res := filepath.Join(filepath.Dir(p), t); res != root && !strings.HasPrefix(res, root+string(filepath.Separator)) {
				return fmt.Errorf("entry %q links outside the archive", zf.Name)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(t, p); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		perm := mode.Perm() | 0o600
		out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err == nil {
			_, err = io.Copy(out, rc)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// soleEntry is the one top-level directory an update zip must hold.
func soleEntry(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.Name() == "__MACOSX" || e.Name() == ".DS_Store" {
			continue
		}
		if !e.IsDir() {
			return "", fmt.Errorf("nupdate: the update holds a file %q at its top level", e.Name())
		}
		dirs = append(dirs, e.Name())
	}
	if len(dirs) != 1 {
		return "", fmt.Errorf("nupdate: the update must hold exactly one top-level directory, has %d", len(dirs))
	}
	return filepath.Join(dir, dirs[0]), nil
}

// verifyApp checks that the unpacked update is the same app, at the
// feed's version.
func verifyApp(c *Config, newApp, version string) error {
	if c.GOOS != "darwin" {
		exe := filepath.Base(c.Exe)
		if st, err := os.Stat(filepath.Join(newApp, exe)); err != nil || st.IsDir() {
			return fmt.Errorf("nupdate: the update has no %s", exe)
		}
		return nil
	}
	if !strings.HasSuffix(newApp, ".app") {
		return fmt.Errorf("nupdate: the update holds %s, not an app bundle", filepath.Base(newApp))
	}
	plist := func(app, key string) string {
		out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if cur, next := plist(c.Target, "CFBundleIdentifier"), plist(newApp, "CFBundleIdentifier"); cur == "" || cur != next {
		return fmt.Errorf("nupdate: the update is %q, this app is %q", next, cur)
	}
	if v := plist(newApp, "CFBundleShortVersionString"); v != version {
		return fmt.Errorf("nupdate: the update is version %q, the feed says %q", v, version)
	}
	// A signed app only takes an update signed by the same team; an
	// unsigned (development) one takes any app with its identifier.
	if codesignValid(c.Target) {
		if !codesignValid(newApp) {
			return errors.New("nupdate: the update's code signature is not valid")
		}
		if cur, next := teamID(c.Target), teamID(newApp); cur != next {
			return fmt.Errorf("nupdate: the update is signed by team %q, this app by %q", next, cur)
		}
	}
	return nil
}

func codesignValid(app string) bool {
	return exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run() == nil
}

func teamID(app string) string {
	out, _ := exec.Command("/usr/bin/codesign", "-dv", app).CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "TeamIdentifier="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// relaunchCommand is what the helper runs to open the swapped-in app.
func relaunchCommand(c *Config) []string {
	if c.GOOS == "darwin" {
		return []string{"/usr/bin/open", c.Target}
	}
	return []string{filepath.Join(c.Target, filepath.Base(c.Exe))}
}

// The unix helper: wait for pid, move the installed app aside, move the
// update in (moving the old one back if that fails), open it again when
// the relaunch marker exists, then remove the work dir.
//
// On macOS, open can run before LaunchServices has let go of the app that
// just quit: it sends that gone process a reopen event, fails with -600
// (procNotFound), and Alma stayed closed until opened by hand
// (yetone/alma-releases#950). So open is tried again until the new app's
// process is there, for up to about half a minute.
const unixHelper = `#!/bin/sh
pid="$1"; target="$2"; new="$3"; work="$4"; shift 4
cd / || exit 1
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
if [ -f "$work/on-quit-only" ] && [ ! -f "$work/quit" ] && [ ! -f "$work/relaunch" ]; then rm -rf "$work"; exit 0; fi
if [ -f "$work/elevate.sh" ]; then
  if ! /bin/sh "$work/elevate.sh" "$target" "$new" "$work"; then echo "swap failed" >"$work/failed"; exit 1; fi
else
  if ! mv "$target" "$work/old"; then echo "move aside failed" >"$work/failed"; exit 1; fi
  if ! mv "$new" "$target"; then
    mv "$work/old" "$target"
    echo "swap failed" >"$work/failed"
    exit 1
  fi
fi
reopen() {
  case "$1" in
  */open) ;;
  *) "$@" >/dev/null 2>&1; return ;;
  esac
  i=0
  while [ $i -lt 10 ]; do
    if "$@" >/dev/null 2>&1; then
      j=0
      while [ $j -lt 10 ]; do
        if pgrep -f "$target/Contents/MacOS/" >/dev/null 2>&1; then return 0; fi
        sleep 0.3; j=$((j+1))
      done
    fi
    sleep 0.5; i=$((i+1))
  done
}
if [ -f "$work/relaunch" ]; then reopen "$@" & fi
rm -rf "$work"
`

// The Windows helper: the same in PowerShell, retrying the moves while
// the exiting app still holds its files.
const windowsHelper = `param([int]$procId, [string]$target, [string]$new, [string]$work, [string]$exe)
try { Wait-Process -Id $procId -ErrorAction SilentlyContinue } catch {}
if ((Test-Path (Join-Path $work 'on-quit-only')) -and -not (Test-Path (Join-Path $work 'quit')) -and -not (Test-Path (Join-Path $work 'relaunch'))) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue; exit 0 }
function Remove-Retry($dir) {
  for ($i = 0; $i -lt 60 -and (Test-Path -LiteralPath $dir); $i++) {
    Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $dir) { Start-Sleep -Milliseconds 500 }
  }
}
function Move-Retry($from, $to) {
  for ($i = 0; $i -lt 50; $i++) {
    try { Move-Item -LiteralPath $from -Destination $to -ErrorAction Stop; return $true } catch { Start-Sleep -Milliseconds 200 }
  }
  return $false
}
if (-not (Move-Retry $target (Join-Path $work 'old'))) { Set-Content (Join-Path $work 'failed') 'move aside failed'; exit 1 }
if (-not (Move-Retry $new $target)) {
  Move-Retry (Join-Path $work 'old') $target | Out-Null
  Set-Content (Join-Path $work 'failed') 'swap failed'
  exit 1
}
if (Test-Path (Join-Path $work 'relaunch')) { Start-Process -FilePath $exe }
Remove-Retry $work
`

func startHelper(c *Config, work, newApp string, pid int) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	if c.GOOS == "windows" {
		script := filepath.Join(work, "swap.ps1")
		if err := os.WriteFile(script, []byte(windowsHelper), 0o644); err != nil {
			return nil, err
		}
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script,
			fmt.Sprint(pid), c.Target, newApp, work, relaunchCommand(c)[0])
	} else {
		script := filepath.Join(work, "swap.sh")
		if err := os.WriteFile(script, []byte(unixHelper), 0o755); err != nil {
			return nil, err
		}
		args := append([]string{script, fmt.Sprint(pid), c.Target, newApp, work}, relaunchCommand(c)...)
		cmd = exec.Command("/bin/sh", args...)
	}
	cmd.Dir = filepath.Dir(c.Target)
	if err := ge1Arm(c, work); err != nil {
		return nil, err
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go cmd.Wait() // reap it should it end while we still run
	return cmd, nil
}
