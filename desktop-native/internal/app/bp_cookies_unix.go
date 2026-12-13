//go:build darwin || linux

package app

// Cookie import (electron/tools/chromeProfileImporter.ts): the browser's
// key (bpCookieKeys, per platform), the profile's Cookies database read
// through sqlite3 (bpSQLiteJSON), each v10/v11 value decrypted with
// AES-128-CBC.

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpReadChromiumCookies reads and decrypts the profile's cookies.
func bpReadChromiumCookies(pr api.BpProfile) ([]mygo.Cookie, error) {
	db := filepath.Join(pr.ProfilePath, "Network", "Cookies")
	if _, err := os.Stat(db); err != nil {
		db = filepath.Join(pr.ProfilePath, "Cookies")
		if _, err := os.Stat(db); err != nil {
			return nil, fmt.Errorf("no Cookies database in %s", pr.ProfilePath)
		}
	}
	keys, err := bpCookieKeys(pr.Source)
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
	if t, err := bpSQLiteJSON(tmp, "SELECT name FROM sqlite_master WHERE type='table' AND name='cookies'"); err == nil {
		if t = bytes.TrimSpace(t); len(t) == 0 || string(t) == "[]" {
			return nil, nil
		}
	}
	out, err := bpSQLiteJSON(tmp, "SELECT host_key, name, value, hex(encrypted_value) AS ev, path, expires_utc, is_secure, is_httponly, samesite FROM cookies")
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
			if v, ok := bpDecryptAny(enc, keys, r.Host); ok {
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
