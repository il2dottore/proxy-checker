// Package secret encrypts credentials for storage in Redis and derives
// keyed hashes so raw values never need to be stored or compared.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

const keyLen = 32

// Box seals values with AES-256-GCM and computes labelled HMACs.
type Box struct {
	aead cipher.AEAD
	key  []byte
}

// New builds a Box from a base64 key that decodes to exactly 32 bytes.
func New(b64Key string) (*Box, error) {
	key, err := base64.StdEncoding.DecodeString(b64Key)
	if err != nil {
		return nil, errors.New("secret: key is not valid base64")
	}
	if len(key) != keyLen {
		return nil, fmt.Errorf("secret: key must be %d bytes, got %d", keyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead, key: key}, nil
}

// Seal returns base64(nonce || ciphertext) using a fresh random nonce.
func (b *Box) Seal(plain []byte) string {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic("secret: system random source failed: " + err.Error())
	}
	return base64.StdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, plain, nil))
}

// Open reverses Seal; it fails on malformed or tampered input.
func (b *Box) Open(s string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("secret: invalid encoding")
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns+b.aead.Overhead() {
		return nil, errors.New("secret: value too short")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return nil, errors.New("secret: cannot decrypt value")
	}
	return plain, nil
}

// MAC returns the hex HMAC-SHA256 of data under a key derived from label, so
// digests made for different purposes never collide or cross-verify.
func (b *Box) MAC(label string, data []byte) string {
	d := hmac.New(sha256.New, b.key)
	d.Write([]byte("proxyprobe:" + label))
	h := hmac.New(sha256.New, d.Sum(nil))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
