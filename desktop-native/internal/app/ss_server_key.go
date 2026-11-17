package app

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"
)

// The server's secrets table (electron/services/secretsService.ts) is
// sealed with a key the app keeps in the system credential store
// (mygo.Secrets: the login Keychain, the Credential Manager, the Secret
// Service). The server gets it in its environment and takes it out again
// at once (electron/headless/safe-storage.ts), so the shells it starts
// never see it. Without a credential store (Linux with no Secret Service)
// the server stores secrets as it did before, unencrypted, and the
// Secrets page says so.

const (
	ssServerKeySecret = "server-safe-storage-key"
	// ssServerKeyEnv / ssElectronKeyEnv are safe-storage.ts's
	// SAFE_STORAGE_KEY_ENV and SAFE_STORAGE_ELECTRON_KEY_ENV.
	ssServerKeyEnv   = "ALMA_SAFE_STORAGE_KEY"
	ssElectronKeyEnv = "ALMA_SAFE_STORAGE_ELECTRON_KEY"
	// ssKeyWait bounds the credential store: a Secret Service that never
	// answers must not hold the server back.
	ssKeyWait = 8 * time.Second
)

// ssSecretStore is mygo.Secrets, as the key needs it.
type ssSecretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
}

// ssServerKey returns the 32-byte key, making it on first use. Only "not
// found" makes a new one: any other failure (a locked or missing store)
// returns the error, so an existing key is never replaced.
func ssServerKey(store ssSecretStore) ([]byte, error) {
	b, err := store.Get(ssServerKeySecret)
	if err == nil {
		key, derr := base64.StdEncoding.DecodeString(string(b))
		if derr != nil || len(key) != 32 {
			return nil, errors.New("the server's safeStorage key in the credential store is damaged")
		}
		return key, nil
	}
	if !errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := store.Set(ssServerKeySecret, []byte(base64.StdEncoding.EncodeToString(key))); err != nil {
		return nil, err
	}
	return key, nil
}

// ssEnv is the environment the keys go in.
func ssEnv(key, electronKey []byte) []string {
	var env []string
	if len(key) == 32 {
		env = append(env, ssServerKeyEnv+"="+base64.StdEncoding.EncodeToString(key))
	}
	if len(electronKey) == 32 {
		env = append(env, ssElectronKeyEnv+"="+base64.StdEncoding.EncodeToString(electronKey))
	}
	return env
}

// SafeStorageEnv is what main.go adds to the server's environment: the
// server's key, and on Windows Electron Alma's safeStorage key, so secrets
// Electron sealed still open. Never blocks longer than ssKeyWait.
func SafeStorageEnv() []string {
	type result struct {
		key []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		k, err := ssServerKey(mygo.Secrets)
		ch <- result{k, err}
	}()
	var key []byte
	select {
	case r := <-ch:
		if r.err != nil {
			log.Printf("[safeStorage] no credential store key, secrets stay unencrypted: %v", r.err)
		}
		key = r.key
	case <-time.After(ssKeyWait):
		log.Printf("[safeStorage] the credential store did not answer in %s, secrets stay unencrypted", ssKeyWait)
	}
	var electronKey []byte
	if dir := x3ElectronUserData(); dir != "" {
		electronKey, _ = x3SafeStorageGCMKey(dir)
	}
	return ssEnv(key, electronKey)
}
