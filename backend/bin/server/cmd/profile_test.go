package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/enterprise"
)

func TestCloudPricingPreviewIsDevSaaSOnly(t *testing.T) {
	originalFlags := flags
	t.Cleanup(func() { flags = originalFlags })
	for _, saas := range []bool{false, true} {
		flags.saas = saas
		profile := activeProfile(t.TempDir())
		licenses, err := enterprise.NewLicenseService(profile.Mode, nil, profile.SaaS, "")
		require.NoError(t, err)
		require.Equal(t, saas && profile.Mode == common.ReleaseModeDev, licenses.CloudPricingPreview())
	}
}

func TestBaseProfileTurnsOnSQLReviewV2OnlyForCloud(t *testing.T) {
	originalFlags := flags
	t.Cleanup(func() { flags = originalFlags })

	flags.saas = false
	require.False(t, getBaseProfile(t.TempDir()).SQLReviewV2, "a self-hosted release build keeps V1")

	flags.saas = true
	require.True(t, getBaseProfile(t.TempDir()).SQLReviewV2)
}
