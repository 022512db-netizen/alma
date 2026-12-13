package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"unicode/utf8"
)

// bpDecrypt opens a v10/v11 cookie value: AES-128-CBC, an IV of spaces,
// and since Chrome 130 the SHA-256 of the host in front of the value.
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

// bpDecryptAny tries each key that may have sealed the value (on Linux
// there can be several: the keyring's, "peanuts", an empty password) and
// takes the first that opens it into text; a wrong key that happens to
// leave valid padding gives bytes, not text.
func bpDecryptAny(enc []byte, keys [][]byte, host string) (string, bool) {
	fallback, have := "", false
	for _, k := range keys {
		v, ok := bpDecrypt(enc, k, host)
		if !ok {
			continue
		}
		if utf8.ValidString(v) {
			return v, true
		}
		if !have {
			fallback, have = v, true
		}
	}
	return fallback, have
}
