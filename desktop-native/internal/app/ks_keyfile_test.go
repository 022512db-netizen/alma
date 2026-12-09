package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A Secret Service that forgets (or hides) the key after a restart: the
// key comes back from the file, and the store gets it back.
func TestKSKeyFileSurvivesForgetfulStore(t *testing.T) {
	dir := t.TempDir()
	st := &ssFakeStore{m: map[string][]byte{}}
	ks := ksStore{store: st, dir: func() string { return dir }}
	k1, err := ssServerKey(ks)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "."+ssServerKeySecret+".key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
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
