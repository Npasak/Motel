package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

var magicHeader = []byte("MONKENC1")

// DeriveKey derives a 32-byte AES-256 key from the local backup credentials.
func DeriveKey(user, pass string) []byte {
	sum := sha256.Sum256([]byte("monk-stay-v1:" + user + ":" + pass))
	return sum[:]
}

// DeriveSyncKey derives a 32-byte AES-256 key from the user's Sync Passphrase.
func DeriveSyncKey(passphrase string) []byte {
	sum := sha256.Sum256([]byte("motel-cloud-sync-v2:" + passphrase))
	return sum[:]
}

// DeriveAuthHash derives a hex verifier sent to the relay without exposing the passphrase or AES key.
func DeriveAuthHash(passphrase string) string {
	sum := sha256.Sum256([]byte("motel-gas-auth-v2:" + passphrase))
	return hex.EncodeToString(sum[:])
}

// IsEncrypted reports whether data starts with the MONKENC1 header.
func IsEncrypted(data []byte) bool {
	return len(data) > len(magicHeader) && bytes.Equal(data[:len(magicHeader)], magicHeader)
}

// EncryptBytes encrypts plaintext using AES-256-GCM with a random 12-byte nonce.
func EncryptBytes(plaintext, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, len(magicHeader)+len(nonce)+len(sealed))
	out = append(out, magicHeader...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// DecryptBytes decrypts data produced by EncryptBytes.
func DecryptBytes(ciphertext, key []byte) ([]byte, error) {
	if !IsEncrypted(ciphertext) {
		return nil, errors.New("ไฟล์ไม่ได้เข้ารหัสในรูปแบบที่รองรับ")
	}
	payload := ciphertext[len(magicHeader):]
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(payload) < gcm.NonceSize() {
		return nil, errors.New("ข้อมูลเข้ารหัสไม่สมบูรณ์")
	}
	nonce := payload[:gcm.NonceSize()]
	data := payload[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		return nil, errors.New("ถอดรหัสฐานข้อมูลไม่สำเร็จ (คีย์ไม่ถูกต้อง)")
	}
	return plaintext, nil
}

// EncryptFile reads srcPath, encrypts it, and atomically writes destPath.
func EncryptFile(srcPath, destPath string, key []byte) error {
	plain, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	enc, err := EncryptBytes(plain, key)
	if err != nil {
		return err
	}
	tmp := destPath + ".tmp"
	if err := os.WriteFile(tmp, enc, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, destPath)
}

// DecryptFile reads an encrypted file and writes the plaintext to destPath.
func DecryptFile(encPath, destPath string, key []byte) error {
	enc, err := os.ReadFile(encPath)
	if err != nil {
		return err
	}
	plain, err := DecryptBytes(enc, key)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, plain, 0600)
}
