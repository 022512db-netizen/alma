package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
)

// On Linux a Secret Service that works may still not answer with a key it
// was given: a login keyring left locked by auto-login (its unlock prompt
// dismissed, or nobody at the screen), a KeePassXC database not opened
// yet or not saved. libsecret then reports nothing found, and the saved
// remote hosts failed with "mygo: secret not found" after every restart
// until paired again (X: @Chan89508678), while the server's secrets key
// was replaced by a new one, so the secrets sealed with it were lost.
//
// So on Linux a key the Secret Service has taken is also kept in a 0600
// file beside the data it seals, and read from there when the Secret
// Service doesn't give it. That file is no weaker there than the Secret
// Service itself, which hands its items to any program of the user
// without asking. Without a Secret Service nothing changes: no key is
// ever written to a file that the store never had.
//
// Windows loses them too: on some computers the Credential Manager drops
// Alma's generic credentials at restart (a policy against stored
// credentials, a cleaner), and saved remote computers asked to be paired
// again (Discord: pethap). There the file is sealed with DPAPI for the
// user (ks_keyfile_windows.go), the protection the Credential Manager
// gives its own items.

// ksKeyFileOn is whether keys are mirrored to files (Linux, Windows).
var ksKeyFileOn = runtime.GOOS == "linux" || runtime.GOOS == "windows"

// ksKeyDir is where the mirrored keys go: the app's user data folder.
var ksKeyDir = func() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return dir
}

// ksStore is mygo.Secrets with the Linux key file behind it.
type ksStore struct {
	store ssSecretStore
	dir   func() string
}

// ksSecrets is the app's credential store for the keys that seal data.
func ksSecrets() ssSecretStore {
	if !ksKeyFileOn {
		return mygo.Secrets
	}
	return ksStore{store: mygo.Secrets, dir: ksKeyDir}
}

func (s ksStore) path(key string) string {
	dir := s.dir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "."+key+".key")
}

func (s ksStore) Get(key string) ([]byte, error) {
	v, err := s.store.Get(key)
	if err == nil {
		s.mirror(key, v)
		return v, nil
	}
	p := s.path(key)
	if p == "" {
		return nil, err
	}
	b, ferr := ksReadKeyFile(p)
	if ferr != nil || len(b) == 0 {
		return nil, err
	}
	if errors.Is(err, mygo.ErrSecretNotFound) {
		_ = s.store.Set(key, b) // give the store its key back
	}
	return b, nil
}

func (s ksStore) Set(key string, value []byte) error {
	if err := s.store.Set(key, value); err != nil {
		return err
	}
	s.mirror(key, value)
	return nil
}

// mirror writes value to key's file unless it holds it already.
func (s ksStore) mirror(key string, value []byte) {
	p := s.path(key)
	if p == "" || len(value) == 0 {
		return
	}
	if b, err := ksReadKeyFile(p); err == nil && string(b) == string(value) {
		return
	}
	sealed, err := ksSealKeyFile(value)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
	}
}

// ksReadKeyFile is a key file's key, opened (ksOpenKeyFile).
func ksReadKeyFile(p string) ([]byte, error) {
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return nil, err
	}
	return ksOpenKeyFile(b)
}
