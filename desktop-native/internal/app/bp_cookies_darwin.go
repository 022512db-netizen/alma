//go:build darwin

package app

// Cookie import on macOS (electron/tools/chromeProfileImporter.ts): the
// "<Browser> Safe Storage" key from the login Keychain, the profile's
// Cookies database read through /usr/bin/sqlite3, each v10/v11 value
// decrypted with AES-128-CBC.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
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

func bpMacKey(source string) ([]byte, error) {
	kc, ok := bpKeychain[source]
	if !ok {
		return nil, fmt.Errorf("unsupported browser %q", source)
	}
	bpKeyMu.Lock()
	defer bpKeyMu.Unlock()
	if k := bpKeyCache[kc[0]]; k != nil {
		return k, nil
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
	return k, nil
}

func bpDecrypt(enc, key []byte, host string) (string, bool) {
	if len(enc) < 3 || (string(enc[:3]) != "v10" && string(enc[:3]) != "v11") {
		return "", false
	}
	body := enc[3:]
	if len(body) == 0 || len(body)%aes.BlockSize != 0 {
		return "", false
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return "", false
	}
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(out, body)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(out) {
		return "", false
	}
	out = out[:len(out)-pad]
	if len(out) >= 32 {
		h := sha256.Sum256([]byte(host))
		if bytes.Equal(out[:32], h[:]) {
			out = out[32:]
		}
	}
	return string(out), true
}

// bpReadChromiumCookies reads and decrypts the profile's cookies.
func bpReadChromiumCookies(pr api.BpProfile) ([]mygo.Cookie, error) {
	db := filepath.Join(pr.ProfilePath, "Network", "Cookies")
	if _, err := os.Stat(db); err != nil {
		db = filepath.Join(pr.ProfilePath, "Cookies")
		if _, err := os.Stat(db); err != nil {
			return nil, fmt.Errorf("no Cookies database in %s", pr.ProfilePath)
		}
	}
	key, err := bpMacKey(pr.Source)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "alma-cookie-import-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "Cookies")
	for _, suf := range []string{"", "-wal", "-shm"} {
		b, err := os.ReadFile(db + suf)
		if err != nil {
			if suf == "" {
				return nil, fmt.Errorf("failed to read cookies: %w", err)
			}
			continue
		}
		_ = os.WriteFile(tmp+suf, b, 0o600)
	}
	// A jar Chrome has wiped has no cookies table: nothing to import,
	// rather than a failure (after T3Code #34698).
	if t, err := exec.Command("/usr/bin/sqlite3", "-readonly", tmp,
		"SELECT 1 FROM sqlite_master WHERE type='table' AND name='cookies'").Output(); err == nil && strings.TrimSpace(string(t)) == "" {
		return nil, nil
	}
	out, err := exec.Command("/usr/bin/sqlite3", "-readonly", "-json", tmp,
		"SELECT host_key, name, value, hex(encrypted_value) AS ev, path, expires_utc, is_secure, is_httponly, samesite FROM cookies").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to read cookies: %w", err)
	}
	var rows []struct {
		Host     string `json:"host_key"`
		Name     string `json:"name"`
		Value    string `json:"value"`
		EV       string `json:"ev"`
		Path     string `json:"path"`
		Expires  int64  `json:"expires_utc"`
		Secure   int    `json:"is_secure"`
		HTTPOnly int    `json:"is_httponly"`
		SameSite int    `json:"samesite"`
	}
	if len(bytes.TrimSpace(out)) > 0 {
		if err := json.Unmarshal(out, &rows); err != nil {
			return nil, err
		}
	}
	cookies := make([]mygo.Cookie, 0, len(rows))
	for _, r := range rows {
		if r.Name == "" || r.Host == "" {
			continue
		}
		val := r.Value
		if enc, err := hex.DecodeString(r.EV); err == nil && len(enc) > 0 {
			if v, ok := bpDecrypt(enc, key, r.Host); ok {
				val = v
			}
		}
		ck := mygo.Cookie{Name: r.Name, Value: val, Domain: r.Host, Path: r.Path, Secure: r.Secure == 1, HTTPOnly: r.HTTPOnly == 1}
		if ck.Path == "" {
			ck.Path = "/"
		}
		if us := r.Expires - 11644473600000000; r.Expires > 0 && us > 0 {
			ck.Expires = time.Unix(us/1000000, 0)
		}
		switch r.SameSite {
		case 0:
			ck.SameSite = mygo.CookieSameSiteNone
		case 1:
			ck.SameSite = mygo.CookieSameSiteLax
		case 2:
			ck.SameSite = mygo.CookieSameSiteStrict
		}
		cookies = append(cookies, ck)
	}
	return cookies, nil
}
