package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

// Linux keeps profiles in ~/.config, or in Flatpak's sandbox; the first
// that exists is read (Discord: youngw).
func TestBpScanLinuxCatalog(t *testing.T) {
	home := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".config/google-chrome/Local State", `{"profile":{"info_cache":{"Default":{"name":"Me"}}}}`)
	put(".config/google-chrome/Default/Cookies", "x")
	put(".config/google-chrome/Profile 1/Network/Cookies", "x")
	put(".var/app/com.brave.Browser/config/BraveSoftware/Brave-Browser/Default/Cookies", "x")
	put(".config/chromium/Default/Preferences", "{}") // opened, nothing to import yet

	got, missing := bpScan(home, bpLinuxCatalog, func(app string) bool { return app == "Microsoft Edge" })
	want := []string{"chrome:Default", "chrome:Profile 1", "brave:Default"}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %v", got, want)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("profile %d = %s, want %s", i, got[i].ID, id)
		}
	}
	if got[0].ProfileName != "Me" || got[2].RootPath != filepath.Join(home, ".var", "app", "com.brave.Browser", "config", "BraveSoftware", "Brave-Browser") {
		t.Fatalf("profiles = %+v", got)
	}
	wantMissing := []bpMissing{{"Chromium", bpNoCookies}, {"Microsoft Edge", bpNeverOpened}}
	if len(missing) != 2 || missing[0] != wantMissing[0] || missing[1] != wantMissing[1] {
		t.Fatalf("missing = %+v, want %+v", missing, wantMissing)
	}
}

func bpSeal(t *testing.T, prefix string, key []byte, host, value string) []byte {
	t.Helper()
	h := sha256.Sum256([]byte(host))
	plain := append(h[:], value...)
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(out, plain)
	return append([]byte(prefix), out...)
}

// v10 is sealed with "peanuts", v11 with the keyring's password; the
// right key is found among them, a wrong one never yields the value.
func TestBpDecryptLinuxKeys(t *testing.T) {
	keyring := bpLinuxKey("s3cr3t-from-keyring")
	keys := [][]byte{keyring, bpLinuxKey("peanuts"), bpLinuxKey("")}
	for _, c := range []struct {
		prefix string
		key    []byte
	}{{"v10", bpLinuxKey("peanuts")}, {"v11", keyring}, {"v11", bpLinuxKey("")}} {
		enc := bpSeal(t, c.prefix, c.key, ".example.com", "session=abc123")
		if v, ok := bpDecryptAny(enc, keys, ".example.com"); !ok || v != "session=abc123" {
			t.Fatalf("%s: got %q %v", c.prefix, v, ok)
		}
	}
	enc := bpSeal(t, "v11", keyring, ".example.com", "session=abc123")
	if v, ok := bpDecryptAny(enc, [][]byte{bpLinuxKey("peanuts")}, ".example.com"); ok && v == "session=abc123" {
		t.Fatal("decrypted with the wrong key")
	}
}

func TestBpSecretToolSecrets(t *testing.T) {
	out := "[/org/freedesktop/secrets/collection/login/7]\nlabel = Brave Safe Storage\nsecret = brave-pw\ncreated = 2026-01-01\n" +
		"[/org/freedesktop/secrets/collection/login/9]\nlabel = Chrome Safe Storage\nsecret = chrome-pw\n" +
		"[/org/freedesktop/secrets/collection/login/3]\nlabel = Wi-Fi\nsecret = nope\n"
	got := bpSecretToolSecrets(out, "Chrome Safe Storage")
	if len(got) != 2 || got[0] != "chrome-pw" || got[1] != "brave-pw" {
		t.Fatalf("got %v", got)
	}
}
