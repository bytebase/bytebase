// Package licensetest provides ephemeral keys for subscription tests.
package licensetest

import (
	"crypto/rand"
	"crypto/rsa"
	"reflect"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/store"
)

func NewCloudService(t testing.TB, stores *store.Store) *enterprise.LicenseService {
	t.Helper()
	s, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	cfg := config(t, s)
	cfg.PrivateKey = key
	cfg.PublicKey = &key.PublicKey
	return s
}

func SetPublicKey(t testing.TB, s *enterprise.LicenseService, key *rsa.PublicKey) {
	t.Helper()
	config(t, s).PublicKey = key
}

// Keep key substitution confined to tests, outside the production trust configuration.
func config(t testing.TB, s *enterprise.LicenseService) *enterprise.Config {
	t.Helper()
	field := reflect.ValueOf(s).Elem().FieldByName("config")
	cfg, ok := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface().(*enterprise.Config)
	require.True(t, ok)
	return cfg
}
