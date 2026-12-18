package oauth2

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
)

const refreshTokenCipherDomain = "bytebase/oauth2-refresh-token/v1"

func refreshTokenCipher(secret string) (cipher.AEAD, error) {
	if secret == "" {
		return nil, errors.New("missing refresh token encryption secret")
	}
	key := hmac.New(sha256.New, []byte(secret))
	_, _ = key.Write([]byte(refreshTokenCipherDomain))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func refreshTokenAAD(clientID, familyID, tokenHash string) ([]byte, error) {
	return json.Marshal([]string{refreshTokenCipherDomain, clientID, familyID, tokenHash})
}

// encryptRefreshToken encrypts a rotated successor refresh token with AES-256-GCM
// using a domain-separated key derived from secret and AAD bound to the token's
// client, family, and SHA-256 hash.
func encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken string) (string, error) {
	if rawToken == "" {
		return "", errors.New("empty refresh token")
	}
	aead, err := refreshTokenCipher(secret)
	if err != nil {
		return "", err
	}
	aad, err := refreshTokenAAD(clientID, familyID, tokenHash)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, []byte(rawToken), aad)), nil
}

// decryptRefreshToken decrypts and authenticates a stored successor refresh
// token ciphertext against the expected client, family, and token hash.
func decryptRefreshToken(secret, clientID, familyID, tokenHash, ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", errors.New("empty refresh token ciphertext")
	}
	aead, err := refreshTokenCipher(secret)
	if err != nil {
		return "", err
	}
	aad, err := refreshTokenAAD(clientID, familyID, tokenHash)
	if err != nil {
		return "", err
	}
	data, err := base64.RawURLEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", errors.New("invalid refresh token ciphertext")
	}
	plaintext, err := aead.Open(nil, nil, data, aad)
	if err != nil || len(plaintext) == 0 {
		return "", errors.New("failed to decrypt refresh token")
	}
	return string(plaintext), nil
}
