package oauth2

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
)

// A session token issued before the lifetime was fixed can carry an expiry days
// away. It must not approve a grant once it is past the limit.
func TestConsentRefusesLongLivedSession(t *testing.T) {
	const secret = "test-secret"
	s := &Service{secret: secret}
	issued := func(age time.Duration) string {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, &sessionClaims{
			RegisteredClaims: jwt.RegisteredClaims{
				Audience:  jwt.ClaimStrings{auth.AccessTokenAudience},
				IssuedAt:  jwt.NewNumericDate(time.Now().Add(-age)),
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
				Subject:   "member@example.com",
			},
			WorkspaceID: "default",
		})
		token.Header["kid"] = "v1"
		signed, err := token.SignedString([]byte(secret))
		require.NoError(t, err)
		return signed
	}

	claims, failure := s.parseSessionClaims(issued(30 * time.Minute))
	require.Nil(t, failure)
	require.Equal(t, "member@example.com", claims.Subject)

	_, failure = s.parseSessionClaims(issued(2 * time.Hour))
	require.NotNil(t, failure)
	require.Equal(t, "access_denied", failure.code)
}
