package lsp

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestCheckSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		checks := 0
		var userErr error
		h := &Handler{
			tokenExpiry:   time.Now().Add(time.Hour),
			lastUserCheck: time.Now(),
			checkUser: func(context.Context) error {
				checks++
				return userErr
			},
		}

		require.NoError(t, h.checkSession(ctx))
		require.Zero(t, checks)

		time.Sleep(userCheckInterval)
		require.NoError(t, h.checkSession(ctx))
		require.NoError(t, h.checkSession(ctx))
		require.Equal(t, 1, checks)

		userErr = errors.New("deactivated")
		time.Sleep(userCheckInterval)
		require.ErrorIs(t, h.checkSession(ctx), userErr)

		userErr = nil
		time.Sleep(time.Hour)
		require.ErrorContains(t, h.checkSession(ctx), "expired")
	})
}
