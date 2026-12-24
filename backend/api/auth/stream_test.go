package auth

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

type fakeServerStream struct {
	connect.ServerStream
	receive func() error
}

func (s *fakeServerStream) Receive(any) error { return s.receive() }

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
	conn := &fakeServerStream{receive: func() error { return nil }}

	served := false
	in := New(stores, secret, nil, nil, &config.Profile{})
	server := connect.NewServer(in.Intercept)
	spec := connect.Spec{Procedure: v1connect.SQLServiceAdminExecuteProcedure, StreamType: connect.StreamTypeBidi}
	server.Register(connect.Method{Spec: spec, Handler: func(_ context.Context, _ connect.Spec, stream connect.ServerStream) error {
		served = true
		require.NoError(t, stream.Receive(nil))
		// The user is deactivated while the stream waits for the next message.
		conn.receive = func() error {
			_, err := stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
			return err
		}
		return stream.Receive(nil)
	}})
	info := &connect.CallInfo{}
	info.RequestHeader().Set("Authorization", "Bearer "+token)
	err = server.Call(ctx, spec.Procedure, info, conn)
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
		conn := &fakeServerStream{receive: func() error { return nil }}
		tokenExpiry := time.Now().Add(time.Hour)
		stream := &common.HookedStream{ServerStream: conn, OnReceive: func(any) error {
			return checkStreamAccess(tokenExpiry, func() error { return nil })
		}}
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
