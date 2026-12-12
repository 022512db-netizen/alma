package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// ksNeedSeal skips where the key file can't be sealed: DPAPI refuses a
// session without the user's password (ssh with a key, as win-run).
func ksNeedSeal(t *testing.T) {
	if _, err := ksSealKeyFile([]byte("x")); err != nil {
		t.Skipf("DPAPI unavailable in this session: %v", err)
	}
}

// A Secret Service that forgets (or hides) the key after a restart: the
// key comes back from the file, and the store gets it back.
func TestKSKeyFileSurvivesForgetfulStore(t *testing.T) {
	ksNeedSeal(t)
	dir := t.TempDir()
	st := &ssFakeStore{m: map[string][]byte{}}
	ks := ksStore{store: st, dir: func() string { return dir }}
	k1, err := ssServerKey(ks)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "."+ssServerKeySecret+".key"))
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("key file: %v %v", err, fi)
	}

	// Restart with a keyring that answers "not found".
	st.m = map[string][]byte{}
	sets := st.sets
	k2, err := ssServerKey(ks)
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("key replaced after the store forgot it: %v", err)
	}
	if st.sets != sets+1 || st.m[ssServerKeySecret] == nil {
		t.Fatal("the store should get the key back")
	}

	// A store that errors (locked, not started yet) still gives the key.
	st.getErr = errors.ErrUnsupported
	k3, err := ssServerKey(ks)
	if err != nil || !bytes.Equal(k1, k3) {
		t.Fatalf("store error: %v", err)
	}
}

// A key the store already had before this version is mirrored on read.
func TestKSKeyFileMirrorsExistingKey(t *testing.T) {
	ksNeedSeal(t)
	dir := t.TempDir()
	st := &ssFakeStore{m: map[string][]byte{"k": []byte("v")}}
	ks := ksStore{store: st, dir: func() string { return dir }}
	if v, err := ks.Get("k"); err != nil || string(v) != "v" {
		t.Fatal(v, err)
	}
	st.m = map[string][]byte{}
	if v, err := ks.Get("k"); err != nil || string(v) != "v" {
		t.Fatalf("mirrored key not read back: %q %v", v, err)
	}
}

// Without a store nothing is written: never a key the store never had.
func TestKSKeyFileNothingWithoutStore(t *testing.T) {
	dir := t.TempDir()
	st := &ssFakeStore{m: map[string][]byte{}, getErr: errors.ErrUnsupported}
	ks := ksStore{store: st, dir: func() string { return dir }}
	if _, err := ks.Get("k"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("want the store's error, got %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("files written without a store: %v", ents)
	}
}

// On Windows the key file is DPAPI-sealed: the key is not in it as is,
// and it opens again (Discord: pethap).
func TestKSKeyFileSealed(t *testing.T) {
	ksNeedSeal(t)
	dir := t.TempDir()
	st := &ssFakeStore{m: map[string][]byte{}}
	ks := ksStore{store: st, dir: func() string { return dir }}
	if err := ks.Set("k", []byte("the-key-value")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".k.key"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && bytes.Contains(raw, []byte("the-key-value")) {
		t.Fatal("key file holds the key in the clear")
	}
	st.m = map[string][]byte{} // the Credential Manager lost it at restart
	if v, err := ks.Get("k"); err != nil || string(v) != "the-key-value" {
		t.Fatalf("key not read back: %q %v", v, err)
	}
	if string(st.m["k"]) != "the-key-value" {
		t.Fatal("the store should get the key back")
	}
}
