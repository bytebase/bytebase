package mcp

import (
	"context"
	"slices"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

type testServerStore struct {
	workspaceID      string
	workspaceProfile *storepb.WorkspaceProfileSetting
	capability       storepb.MCPSetting_Capability
	capabilityErr    error

	// auditRows collects what the connection gate recorded, so a test can
	// assert on the row a denial wrote without a database.
	auditRows []*storepb.AuditLog
	auditErr  error
	// writeCtxErr is the write context's error at the moment of the write,
	// which is what shows the row survives a client that hung up.
	writeCtxErr error
	// writeCtxHasDeadline shows the detached write is still bounded: dropping
	// the request's cancellation also drops its deadline.
	writeCtxHasDeadline bool
	// deletedRefreshGrants records the (user, client) pairs the reauthorize
	// tool asked to revoke.
	deletedRefreshGrants [][2]string
	deleteRefreshErr     error
	// activeSessions are the browser sessions that have not ended.
	activeSessions []string
	sessionErr     error
}

func newTestServerStore() *testServerStore {
	return &testServerStore{
		workspaceID:      "ws-test",
		workspaceProfile: &storepb.WorkspaceProfileSetting{},
		capability:       storepb.MCPSetting_READ_WRITE,
	}
}

func (s *testServerStore) GetWorkspaceID(context.Context) (string, error) {
	return s.workspaceID, nil
}

// GetWorkspaceProfileSetting answers for its own workspace alone, so a caller
// that names another workspace reads an empty profile, as the real store would.
func (s *testServerStore) GetWorkspaceProfileSetting(_ context.Context, workspaceID string) (*storepb.WorkspaceProfileSetting, error) {
	if workspaceID != s.workspaceID {
		return &storepb.WorkspaceProfileSetting{}, nil
	}
	return s.workspaceProfile, nil
}

func (s *testServerStore) GetMCPSettings(context.Context, string) (*storepb.MCPSetting, error) {
	if s.capabilityErr != nil {
		return nil, s.capabilityErr
	}
	return &storepb.MCPSetting{Capability: s.capability}, nil
}

func (s *testServerStore) DeleteOAuth2RefreshTokensByUserAndClient(_ context.Context, userEmail, clientID string) error {
	s.deletedRefreshGrants = append(s.deletedRefreshGrants, [2]string{userEmail, clientID})
	if s.deleteRefreshErr != nil {
		return s.deleteRefreshErr
	}
	return nil
}

func (s *testServerStore) WebSessionActive(_ context.Context, sessionID, _ string) (bool, error) {
	return slices.Contains(s.activeSessions, sessionID), s.sessionErr
}

func (s *testServerStore) CreateAuditLog(ctx context.Context, _ string, payload *storepb.AuditLog) error {
	s.writeCtxErr = ctx.Err()
	_, s.writeCtxHasDeadline = ctx.Deadline()
	if s.auditErr != nil {
		return s.auditErr
	}
	s.auditRows = append(s.auditRows, payload)
	return nil
}
