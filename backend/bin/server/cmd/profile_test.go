package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
)

func TestCloudPricingPreviewIsDevSaaSOnly(t *testing.T) {
	originalFlags := flags
	t.Cleanup(func() { flags = originalFlags })
	dir := t.TempDir()
	flags.saas = true
	t.Setenv("STRIPE_API_SECRET", "test")
	t.Setenv("STRIPE_WEBHOOK_SECRET", "test")
	require.False(t, getBaseProfile(dir).CloudPricingSignup)
	profile := activeProfile(dir)
	require.Equal(t, profile.Mode == common.ReleaseModeDev, profile.CloudPricingSignup)

	flags.saas = false
	require.False(t, activeProfile(dir).CloudPricingSignup)
}

func TestBaseProfileTurnsOnSQLReviewV2OnlyForCloud(t *testing.T) {
	originalFlags := flags
	t.Cleanup(func() { flags = originalFlags })

	flags.saas = false
	require.False(t, getBaseProfile(t.TempDir()).SQLReviewV2, "a self-hosted release build keeps V1")

	flags.saas = true
	require.True(t, getBaseProfile(t.TempDir()).SQLReviewV2)
}
