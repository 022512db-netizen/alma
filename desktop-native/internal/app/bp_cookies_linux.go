//go:build linux

package app

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	bpKeyMu    sync.Mutex
	bpKeyCache = map[string][][]byte{}
)

// bpCookieKeys gathers every key the profile's cookies may be sealed
// with: the browser's password from the Secret Service (GNOME Keyring,
// KeePassXC…) or KWallet for v11, "peanuts" for v10 (no keyring), and an
// empty password, which older Chrome used when the keyring was locked.
func bpCookieKeys(source string) ([][]byte, error) {
	label, folder := bpLinuxLabel(source)
	bpKeyMu.Lock()
	defer bpKeyMu.Unlock()
	if k := bpKeyCache[label]; k != nil {
		return k, nil
	}
	var pws []string
	run := func(name string, args ...string) string {
		if _, err := exec.LookPath(name); err != nil {
			return ""
		}
		// --unlock may ask for the keyring's password; give the person time.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, name, args...).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	for _, schema := range []string{"chrome_libsecret_os_crypt_password_v2", "chrome_libsecret_os_crypt_password_v1"} {
		pws = append(pws, bpSecretToolSecrets(run("secret-tool", "search", "--all", "--unlock", "xdg:schema", schema), label)...)
	}
	app := map[string]string{"Chrome Safe Storage": "chrome", "Chromium Safe Storage": "chromium", "Brave Safe Storage": "brave",
		"Microsoft Edge Safe Storage": "microsoft-edge", "Vivaldi Safe Storage": "vivaldi"}[label]
	if pw := strings.TrimSpace(run("secret-tool", "lookup", "application", app)); pw != "" {
		pws = append(pws, pw)
	}
	for _, wallet := range []string{"kdewallet", "kwallet"} {
		if pw := strings.TrimSpace(run("kwallet-query", "-r", label, "-f", folder, wallet)); pw != "" && !strings.Contains(pw, "not found") {
			pws = append(pws, pw)
			break
		}
	}
	seen := map[string]bool{}
	var keys [][]byte
	for _, pw := range append(pws, "peanuts", "") {
		if seen[pw] {
			continue
		}
		seen[pw] = true
		keys = append(keys, bpLinuxKey(pw))
	}
	bpKeyCache[label] = keys
	return keys, nil
}

// bpSQLiteJSON reads the database with the sqlite3 command, or Python's
// sqlite3 module where that isn't installed (most desktops have one).
func bpSQLiteJSON(db, query string) ([]byte, error) {
	if p, err := exec.LookPath("sqlite3"); err == nil {
		if out, err := exec.Command(p, "-readonly", "-json", db, query).Output(); err == nil {
			return out, nil
		}
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		return nil, errors.New("reading the browser's cookies needs sqlite3 or python3; install one (e.g. sudo apt install sqlite3)")
	}
	const script = `import sqlite3, json, sys
c = sqlite3.connect(sys.argv[1])  # a copy of the jar, in a temp folder
c.row_factory = sqlite3.Row
print(json.dumps([dict(r) for r in c.execute(sys.argv[2])]))`
	return exec.Command(py, "-I", "-c", script, db, query).Output()
}
