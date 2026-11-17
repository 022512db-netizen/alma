package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

type ssFakeStore struct {
	m      map[string][]byte
	getErr error
	sets   int
}

func (s *ssFakeStore) Get(k string) ([]byte, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	v, ok := s.m[k]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v, nil
}

func (s *ssFakeStore) Set(k string, v []byte) error { s.sets++; s.m[k] = v; return nil }

func TestSSServerKeyMadeOnceThenKept(t *testing.T) {
	st := &ssFakeStore{m: map[string][]byte{}}
	k1, err := ssServerKey(st)
	if err != nil || len(k1) != 32 {
		t.Fatalf("first key: %v %d", err, len(k1))
	}
	k2, err := ssServerKey(st)
	if err != nil || !bytes.Equal(k1, k2) || st.sets != 1 {
		t.Fatalf("second key differs or was rewritten: %v sets=%d", err, st.sets)
	}
}

func TestSSServerKeyNeverReplacedOnStoreError(t *testing.T) {
	st := &ssFakeStore{m: map[string][]byte{ssServerKeySecret: []byte("keep")}, getErr: errors.ErrUnsupported}
	if _, err := ssServerKey(st); err == nil {
		t.Fatal("want an error from an unavailable store")
	}
	if st.sets != 0 || string(st.m[ssServerKeySecret]) != "keep" {
		t.Fatal("an unavailable store must not get a new key")
	}
	st = &ssFakeStore{m: map[string][]byte{ssServerKeySecret: []byte("damaged")}}
	if _, err := ssServerKey(st); err == nil || st.sets != 0 {
		t.Fatalf("a damaged key must be reported, not replaced: %v sets=%d", err, st.sets)
	}
}

func TestSSEnv(t *testing.T) {
	if env := ssEnv(nil, nil); len(env) != 0 {
		t.Fatalf("no key, no env: %v", env)
	}
	key := bytes.Repeat([]byte{7}, 32)
	env := ssEnv(key, key[:16])
	if len(env) != 1 || !strings.HasPrefix(env[0], ssServerKeyEnv+"=") {
		t.Fatalf("env = %v", env)
	}
	if got, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(env[0], ssServerKeyEnv+"=")); !bytes.Equal(got, key) {
		t.Fatal("key round trip")
	}
	if env := ssEnv(key, key); len(env) != 2 || !strings.HasPrefix(env[1], ssElectronKeyEnv+"=") {
		t.Fatalf("electron key env = %v", env)
	}
}

// TestSSServerKeyRealStore makes, reads back and removes the key in this
// machine's own credential store. ALMA_SS_REAL_STORE=1 runs it.
func TestSSServerKeyRealStore(t *testing.T) {
	if os.Getenv("ALMA_SS_REAL_STORE") != "1" {
		t.Skip("ALMA_SS_REAL_STORE=1 runs it against the real credential store")
	}
	store := mygo.Secrets.Service("alma-ss-test")
	defer store.Delete(ssServerKeySecret)
	k1, err := ssServerKey(store)
	if err != nil {
		t.Fatalf("make: %v", err)
	}
	k2, err := ssServerKey(store)
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("read back: %v", err)
	}
	t.Logf("credential store key ok; env %d entries", len(ssEnv(k1, nil)))
}
