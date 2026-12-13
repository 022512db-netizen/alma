//go:build darwin

package app

import (
	"crypto/pbkdf2"
	"crypto/sha1"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// bpKeychain is MAC_CATALOG's service and account per source.
var bpKeychain = map[string][2]string{
	"chrome":        {"Chrome Safe Storage", "Chrome"},
	"chrome-beta":   {"Chrome Safe Storage", "Chrome"},
	"chrome-dev":    {"Chrome Safe Storage", "Chrome"},
	"chrome-canary": {"Chromium Safe Storage", "Chromium"},
	"chromium":      {"Chromium Safe Storage", "Chromium"},
	"edge":          {"Microsoft Edge Safe Storage", "Microsoft Edge"},
	"brave":         {"Brave Safe Storage", "Brave"},
	"arc":           {"Arc Safe Storage", "Arc"},
	"vivaldi":       {"Vivaldi Safe Storage", "Vivaldi"},
}

var (
	bpKeyMu    sync.Mutex
	bpKeyCache = map[string][]byte{}
)

// bpCookieKeys is the "<Browser> Safe Storage" key from the login
// Keychain, 1003 PBKDF2 rounds.
func bpCookieKeys(source string) ([][]byte, error) {
	kc, ok := bpKeychain[source]
	if !ok {
		return nil, fmt.Errorf("unsupported browser %q", source)
	}
	bpKeyMu.Lock()
	defer bpKeyMu.Unlock()
	if k := bpKeyCache[kc[0]]; k != nil {
		return [][]byte{k}, nil
	}
	pw := ""
	for _, args := range [][]string{
		{"find-generic-password", "-w", "-s", kc[0], "-a", kc[1]},
		{"find-generic-password", "-w", "-s", kc[0]},
	} {
		out, err := exec.Command("/usr/bin/security", args...).Output()
		if err == nil && strings.TrimSpace(string(out)) != "" {
			pw = strings.TrimSpace(string(out))
			break
		}
	}
	if pw == "" {
		return nil, fmt.Errorf("could not read %q from your login Keychain", kc[0])
	}
	k, err := pbkdf2.Key(sha1.New, pw, []byte("saltysalt"), 1003, 16)
	if err != nil {
		return nil, err
	}
	bpKeyCache[kc[0]] = k
	return [][]byte{k}, nil
}

func bpSQLiteJSON(db, query string) ([]byte, error) {
	return exec.Command("/usr/bin/sqlite3", "-readonly", "-json", db, query).Output()
}
