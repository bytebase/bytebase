package oauth2

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
)

func TestRefreshTokenCrypto(t *testing.T) {
	t.Parallel()

	const (
		secret   = "test-deployment-secret-key"
		clientID = "bb_oauth_client_crypto"
		familyID = "00000000-0000-4000-8000-000000000001"
		rawToken = "bb_refresh_secret_token_for_crypto_test_0123456789"
	)
	tokenHash := auth.HashToken(rawToken)

	t.Run("round trip succeeds", func(t *testing.T) {
		t.Parallel()
		ct, err := encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken)
		require.NoError(t, err)
		require.NotEmpty(t, ct)
		require.NotContains(t, ct, rawToken)

		pt, err := decryptRefreshToken(secret, clientID, familyID, tokenHash, ct)
		require.NoError(t, err)
		require.Equal(t, rawToken, pt)
	})

	t.Run("random nonces produce distinct ciphertexts", func(t *testing.T) {
		t.Parallel()
		ct1, err := encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken)
		require.NoError(t, err)
		ct2, err := encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken)
		require.NoError(t, err)
		require.NotEqual(t, ct1, ct2)
	})

	t.Run("wrong secret fails decryption", func(t *testing.T) {
		t.Parallel()
		ct, err := encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken)
		require.NoError(t, err)

		_, err = decryptRefreshToken("different-secret", clientID, familyID, tokenHash, ct)
		require.Error(t, err)
	})

	t.Run("mismatched AAD fields fail decryption", func(t *testing.T) {
		t.Parallel()
		ct, err := encryptRefreshToken(secret, clientID, familyID, tokenHash, rawToken)
		require.NoError(t, err)

		_, err = decryptRefreshToken(secret, "bb_oauth_other_client", familyID, tokenHash, ct)
		require.Error(t, err, "mismatched clientID must fail")

		_, err = decryptRefreshToken(secret, clientID, "00000000-0000-4000-8000-000000000002", tokenHash, ct)
		require.Error(t, err, "mismatched familyID must fail")

		_, err = decryptRefreshToken(secret, clientID, familyID, auth.HashToken("other-token"), ct)
		require.Error(t, err, "mismatched tokenHash must fail")
	})

	t.Run("invalid inputs fail cleanly", func(t *testing.T) {
		t.Parallel()
		_, err := encryptRefreshToken("", clientID, familyID, tokenHash, rawToken)
		require.Error(t, err)
		_, err = encryptRefreshToken(secret, clientID, familyID, tokenHash, "")
		require.Error(t, err)
		_, err = decryptRefreshToken("", clientID, familyID, tokenHash, "abc")
		require.Error(t, err)
		_, err = decryptRefreshToken(secret, clientID, familyID, tokenHash, "")
		require.Error(t, err)
		_, err = decryptRefreshToken(secret, clientID, familyID, tokenHash, "!!!not-base64!!!")
		require.Error(t, err)
	})
}
