package utils // nolint:revive

import (
	"context"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

const setupExternalURLError = "external URL isn't setup yet, see https://docs.bytebase.com/get-started/self-host/external-url"

type externalURLStore interface {
	GetWorkspaceProfileSetting(context.Context, string) (*storepb.WorkspaceProfileSetting, error)
}

type discoveryExternalURLStore interface {
	externalURLStore
	GetWorkspaceID(context.Context) (string, error)
}

// GetEffectiveExternalURL returns the external URL to use, preferring the command-line flag over the database setting.
// This ensures that when the --external-url flag is set, it takes precedence over any value stored in the database.
func GetEffectiveExternalURL(ctx context.Context, stores externalURLStore, profile *config.Profile, workspaceID string) (string, error) {
	// Use command-line flag value if set, otherwise use database value
	externalURL := profile.ExternalURL
	if externalURL == "" {
		setting, err := stores.GetWorkspaceProfileSetting(ctx, workspaceID)
		if err != nil {
			return "", connect.Errorf(connect.CodeInternal, "failed to get workspace setting: %v", err).WithCause(err)
		}
		externalURL = setting.ExternalUrl
	}

	if externalURL == "" {
		return "", connect.Errorf(connect.CodeFailedPrecondition, setupExternalURLError)
	}
	return externalURL, nil
}

// GetDiscoveryExternalURL resolves the configured external URL for
// workspace-agnostic discovery endpoints.
func GetDiscoveryExternalURL(ctx context.Context, stores discoveryExternalURLStore, profile *config.Profile) (string, error) {
	if profile.ExternalURL != "" {
		return profile.ExternalURL, nil
	}

	// A self-hosted deployment has one workspace, so its DB-backed external URL
	// can be resolved without authentication. SaaS cannot choose a workspace
	// safely here because discovery requests are unauthenticated.
	if profile.SaaS {
		return "", connect.Errorf(connect.CodeFailedPrecondition, setupExternalURLError)
	}
	workspaceID, err := stores.GetWorkspaceID(ctx)
	if err != nil {
		return "", connect.Errorf(connect.CodeInternal, "failed to get workspace: %v", err).WithCause(err)
	}
	if workspaceID == "" {
		return "", connect.Errorf(connect.CodeFailedPrecondition, setupExternalURLError)
	}
	return GetEffectiveExternalURL(ctx, stores, profile, workspaceID)
}
