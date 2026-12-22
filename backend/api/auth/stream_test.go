package auth

import (
	"context"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

type fakeStreamConn struct {
	connect.StreamingHandlerConn
	header  http.Header
	receive func() error
}

func (*fakeStreamConn) Spec() connect.Spec {
	return connect.Spec{Procedure: v1connect.SQLServiceAdminExecuteProcedure}
}
func (c *fakeStreamConn) RequestHeader() http.Header { return c.header }
func (c *fakeStreamConn) Receive(any) error          { return c.receive() }

func TestStreamRefusesMessagesAfterDeactivation(t *testing.T) {
	const (
		secret      = "test-secret"
		workspaceID = "default"
	)
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID, Payload: &storepb.WorkspacePayload{},
	}, user.Email)
	require.NoError(t, err)
	token, err := GenerateAccessToken(user.Email, workspaceID, secret, time.Hour)
	require.NoError(t, err)
	conn := &fakeStreamConn{
		header:  http.Header{"Authorization": {"Bearer " + token}},
		receive: func() error { return nil },
	}

	served := false
	in := New(stores, secret, nil, nil, &config.Profile{})
	err = in.WrapStreamingHandler(func(_ context.Context, stream connect.StreamingHandlerConn) error {
		served = true
		require.NoError(t, stream.Receive(nil))
		// The user is deactivated while the stream waits for the next message.
		conn.receive = func() error {
			_, err := stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
			return err
		}
		return stream.Receive(nil)
	})(ctx, conn)
	require.True(t, served)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.ErrorContains(t, err, "deactivated")
}

// Tokens issued before the lifetime was fixed can carry an expiry days away.
func TestLongLivedAccessToken(t *testing.T) {
	const (
		secret      = "test-secret"
		workspaceID = "default"
	)
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspaceID, Payload: &storepb.WorkspacePayload{},
	}, user.Email)
	require.NoError(t, err)
	issued := func(age time.Duration) string {
		issuedAt := time.Now().Add(-age)
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, &claimsMessage{
			RegisteredClaims: jwt.RegisteredClaims{
				Audience:  jwt.ClaimStrings{AccessTokenAudience},
				IssuedAt:  jwt.NewNumericDate(issuedAt),
				ExpiresAt: jwt.NewNumericDate(issuedAt.Add(7 * 24 * time.Hour)),
				Subject:   user.Email,
			},
			WorkspaceID: workspaceID,
		})
		token.Header["kid"] = keyID
		signed, err := token.SignedString([]byte(secret))
		require.NoError(t, err)
		return signed
	}
	in := New(stores, secret, nil, nil, &config.Profile{})

	_, _, _, err = in.AuthenticateToken(ctx, issued(2*time.Hour))
	require.ErrorContains(t, err, "expired")

	// Connections opened with it close at the returned expiry.
	_, _, expiry, err := in.AuthenticateToken(ctx, issued(30*time.Minute))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), expiry, 5*time.Second)
}

func TestStreamReceiveChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := &fakeStreamConn{receive: func() error { return nil }}
		stream := &authStreamingConn{
			StreamingHandlerConn: conn,
			tokenExpiry:          time.Now().Add(time.Hour),
			checkUser:            func() error { return nil },
		}
		require.NoError(t, stream.Receive(nil))

		// The token expires while Receive waits.
		conn.receive = func() error {
			time.Sleep(2 * time.Hour)
			return nil
		}
		err := stream.Receive(nil)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		require.ErrorContains(t, err, "expired")

		closed := errors.New("closed")
		conn.receive = func() error { return closed }
		require.Equal(t, closed, stream.Receive(nil))
	})
}
