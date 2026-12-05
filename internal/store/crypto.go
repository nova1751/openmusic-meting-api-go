package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const sealedPrefix = "enc:v1:"

// ParseKey accepts a 32-byte key encoded as 64 hex digits or standard base64.
func ParseKey(encoded string) ([]byte, error) {
	raw := strings.TrimSpace(encoded)
	if len(raw) == 64 {
		if key, err := hex.DecodeString(raw); err == nil {
			return key, nil
		}
	}
	if key, err := base64.StdEncoding.DecodeString(raw); err == nil && len(key) == 32 {
		return key, nil
	}
	return nil, errors.New("credential key must be 32 bytes in hex or base64")
}

// ReadKeyFile reads a key file written by LoadOrCreateKeyFile or by the Node service.
func ReadKeyFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return nil, err
	}
	key, err := ParseKey(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return key, nil
}

// LoadOrCreateKeyFile returns the key in path, creating a random one with
// owner-only permissions when the file does not exist.
func LoadOrCreateKeyFile(path string) ([]byte, error) {
	key, err := ReadKeyFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = io.WriteString(file, hex.EncodeToString(key)+"\n")
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return key, nil
}

// SealCredential encrypts a credential. The account id and platform are authenticated
// so a sealed value cannot be moved to another account.
func SealCredential(key []byte, id, platform, plaintext string) (string, error) {
	return SealSecret(key, id+":"+platform, plaintext)
}

// OpenCredential decrypts a value produced by SealCredential (or by the Node service, which uses
// the same format). Values without the prefix are returned unchanged.
func OpenCredential(key []byte, id, platform, value string) (string, error) {
	return OpenSecret(key, id+":"+platform, value)
}

// SealSecret encrypts plaintext with AES-256-GCM bound to aad.
func SealSecret(key []byte, aad, plaintext string) (string, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	body, tag := sealed[:len(sealed)-aead.Overhead()], sealed[len(sealed)-aead.Overhead():]
	encode := base64.StdEncoding.EncodeToString
	return sealedPrefix + encode(nonce) + ":" + encode(tag) + ":" + encode(body), nil
}

// OpenSecret decrypts a value produced by SealSecret. Plaintext values without
// the sealed prefix are returned unchanged for backward compatibility.
func OpenSecret(key []byte, aad, value string) (string, error) {
	rest, sealed := strings.CutPrefix(value, sealedPrefix)
	if !sealed {
		return value, nil
	}
	parts := strings.Split(rest, ":")
	if len(parts) != 3 {
		return "", errors.New("malformed sealed credential")
	}
	var decoded [3][]byte
	for i, part := range parts {
		var err error
		if decoded[i], err = base64.StdEncoding.DecodeString(part); err != nil {
			return "", errors.New("malformed sealed credential")
		}
	}
	aead, err := newAEAD(key)
	if err != nil {
		return "", err
	}
	nonce, tag, body := decoded[0], decoded[1], decoded[2]
	if len(nonce) != aead.NonceSize() || len(tag) != aead.Overhead() {
		return "", errors.New("malformed sealed credential")
	}
	plaintext, err := aead.Open(nil, nonce, append(body, tag...), []byte(aad))
	if err != nil {
		return "", errors.New("cannot decrypt credential with the configured key")
	}
	return string(plaintext), nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
