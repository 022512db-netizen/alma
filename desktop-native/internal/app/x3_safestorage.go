package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/base64"
	"errors"
)

// Electron's safeStorage (Chromium's os_crypt), as far as opening what
// Electron's Alma sealed takes:
//   - macOS: "v10" + AES-128-CBC, the key PBKDF2-SHA1 of the keychain's
//     "alma Safe Storage" password, salt "saltysalt", 1003 rounds, IV 16
//     spaces.
//   - Linux: the same with one round: "v11" keyed by the secret service's
//     password, "v10" by the fixed "peanuts".
//   - Windows: "v10" + a 12-byte nonce + AES-256-GCM, the key in
//     <userData>/Local State's os_crypt.encrypted_key, sealed by DPAPI.

var x3SSUndecryptable = errors.New("the remembered host could not be decrypted")

// x3SSKey is the CBC key of a password.
func x3SSKey(password string, rounds int) []byte {
	k, _ := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), rounds, 16)
	return k
}

// x3SSOpenCBC opens a macOS/Linux sealed value whose 3-byte prefix is one
// of prefixes.
func x3SSOpenCBC(enc, key []byte, prefixes ...string) (string, error) {
	ok := false
	for _, p := range prefixes {
		ok = ok || bytes.HasPrefix(enc, []byte(p))
	}
	if !ok || len(key) != 16 {
		return "", x3SSUndecryptable
	}
	body := enc[3:]
	if len(body) == 0 || len(body)%aes.BlockSize != 0 {
		return "", x3SSUndecryptable
	}
	blk, _ := aes.NewCipher(key)
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(blk, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(out, body)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize {
		return "", x3SSUndecryptable
	}
	for _, c := range out[len(out)-pad:] {
		if int(c) != pad {
			return "", x3SSUndecryptable
		}
	}
	return string(out[:len(out)-pad]), nil
}

// x3SSOpenGCM opens a Windows sealed value.
func x3SSOpenGCM(enc, key []byte) (string, error) {
	if !bytes.HasPrefix(enc, []byte("v10")) || len(key) != 32 || len(enc) < 3+12+16 {
		return "", x3SSUndecryptable
	}
	blk, _ := aes.NewCipher(key)
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return "", err
	}
	out, err := g.Open(nil, enc[3:15], enc[15:], nil)
	if err != nil {
		return "", x3SSUndecryptable
	}
	return string(out), nil
}

// x3SSBase64 wraps an opener of raw bytes into one of RemoteHostStore's
// base64 "sealed" strings.
func x3SSBase64(open func([]byte) (string, error)) func(string) (string, error) {
	return func(sealed string) (string, error) {
		b, err := base64.StdEncoding.DecodeString(sealed)
		if err != nil {
			return "", x3SSUndecryptable
		}
		return open(b)
	}
}
