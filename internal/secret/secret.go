// Package secret encrypts the passwords and keys that the database holds.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	prefix  = "enc:v1:"
	minText = 32
)

var (
	// ErrKey is returned for a value that another key has sealed.
	ErrKey = errors.New("sealed with another key")

	purpose = []byte("homedash secret v1")
)

// Box seals and opens values with one key (AES-256-GCM).
type Box struct{ aead cipher.AEAD }

// Key says where the key comes from: Text itself or, when that is empty, a File.
type Key struct{ Text, File string }

// String names the source for messages, never the key.
func (k Key) String() string {
	if k.Text != "" {
		return "HOMEDASH_SECRET_KEY"
	}
	return k.File
}

// Load reads the key: any text of at least 32 characters.
func Load(k Key) (*Box, error) {
	text := k.Text
	if text == "" {
		b, err := os.ReadFile(k.File)
		if err != nil {
			return nil, err
		}
		text = string(b)
	}
	text = strings.TrimSpace(text)
	if len(text) < minText {
		return nil, fmt.Errorf("%s: a key needs at least %d characters, for example from \"openssl rand -base64 32\"", k, minText)
	}
	key := sha256.Sum256([]byte(text))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Create writes a new random key, readable by the owner only. An existing file
// is never overwritten.
func Create(path string) (*Box, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n")
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return nil, err
	}
	return Load(Key{File: path})
}

// IsSealed reports whether v looks like the result of Seal.
func IsSealed(v string) bool { return strings.HasPrefix(v, prefix) }

// Seal encrypts v. What this key has sealed already stays as it is, so a
// backup with sealed values can be read back.
func (b *Box) Seal(v string) string {
	if IsSealed(v) {
		if _, err := b.Open(v); err == nil {
			return v
		}
	}
	return prefix + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nil, nil, []byte(v), purpose))
}

// Open decrypts a sealed value; anything else is returned unchanged.
func (b *Box) Open(v string) (string, error) {
	text, ok := strings.CutPrefix(v, prefix)
	if !ok {
		return v, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		return "", ErrKey
	}
	out, err := b.aead.Open(nil, nil, raw, purpose)
	if err != nil {
		return "", ErrKey
	}
	return string(out), nil
}
