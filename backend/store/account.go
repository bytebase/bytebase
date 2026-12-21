package store

import (
	"context"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// AccountMessage is a unified account representation for the auth layer.
// It contains only the fields needed for authentication and authorization,
// regardless of the underlying principal type (END_USER, SERVICE_ACCOUNT, WORKLOAD_IDENTITY).
type AccountMessage struct {
	Email string
	Name  string
	Type  storepb.PrincipalType
	// Phone conforms E.164 format. Empty for principals without a phone number.
	Phone string
	// Workspace is the workspace resource ID.
	// Empty for END_USER (global identity, workspace resolved via IAM policy).
	// Populated for SERVICE_ACCOUNT and WORKLOAD_IDENTITY (workspace-scoped).
	Workspace     string
	PasswordHash  string
	MemberDeleted bool

	// user is the row the account was read from. Nil unless END_USER.
	user *UserMessage
}

// GetAccountByEmail gets any principal (user, service account, or workload identity) by email.
// Used by the auth layer (login, token validation) and runners.
// Queries cross-workspace — safe because all PKs (email, id) are globally unique.
func (s *Store) GetAccountByEmail(ctx context.Context, email string) (*AccountMessage, error) {
	if common.IsServiceAccountEmail(email) {
		sa, err := s.GetServiceAccountByEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		if sa == nil {
			return nil, nil
		}
		return &AccountMessage{
			Email:         sa.Email,
			Name:          sa.Name,
			Workspace:     sa.Workspace,
			PasswordHash:  sa.ServiceKeyHash,
			Type:          storepb.PrincipalType_SERVICE_ACCOUNT,
			MemberDeleted: sa.MemberDeleted,
		}, nil
	}

	if common.IsWorkloadIdentityEmail(email) {
		wi, err := s.GetWorkloadIdentityByEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		if wi == nil {
			return nil, nil
		}
		return &AccountMessage{
			Email:         wi.Email,
			Name:          wi.Name,
			Workspace:     wi.Workspace,
			Type:          storepb.PrincipalType_WORKLOAD_IDENTITY,
			MemberDeleted: wi.MemberDeleted,
		}, nil
	}

	// Default to end user lookup.
	user, err := s.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, nil
	}
	return &AccountMessage{
		Email:         user.Email,
		Name:          user.Name,
		Type:          storepb.PrincipalType_END_USER,
		Phone:         user.Phone,
		PasswordHash:  user.PasswordHash,
		MemberDeleted: user.MemberDeleted,
		user:          user,
	}, nil
}

// AsUser converts an account GetAccountByEmail returned into a *UserMessage for
// downstream code that expects the legacy single-table principal shape.
//
// Service accounts and workload identities live in separate tables and have no
// profile/MFA data, so theirs has Profile and MFAConfig zero-initialized: code
// dereferencing those fields does not panic.
func (account *AccountMessage) AsUser() *UserMessage {
	if account.user != nil {
		return account.user
	}
	return &UserMessage{
		Email:         account.Email,
		Name:          account.Name,
		Type:          account.Type,
		MemberDeleted: account.MemberDeleted,
		Profile:       &storepb.UserProfile{},
		MFAConfig:     &storepb.MFAConfig{},
	}
}
