//nolint:revive
package utils

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/genproto/googleapis/type/expr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetMatchedDatabasesInDatabaseGroup(t *testing.T) {
	prod := "prod"
	databases := []*store.DatabaseMessage{
		{InstanceID: "i1", DatabaseName: "gcp_prod", EffectiveEnvironmentID: &prod, Metadata: &storepb.DatabaseMetadata{Labels: map[string]string{"unit": "gcp"}}},
		{InstanceID: "i1", DatabaseName: "aws", Metadata: &storepb.DatabaseMetadata{Labels: map[string]string{"unit": "aws"}}},
		{InstanceID: "i2", DatabaseName: "unlabeled", Metadata: &storepb.DatabaseMetadata{}},
		{InstanceID: "i2", DatabaseName: "gcp", Metadata: &storepb.DatabaseMetadata{Labels: map[string]string{"unit": "gcp"}}},
	}

	tests := []struct {
		name       string
		expression string
		databases  []*store.DatabaseMessage
		want       []string
		wantErr    string
	}{
		{
			name:       "label",
			expression: `has(resource.database_labels.unit) && resource.database_labels.unit == "gcp"`,
			databases:  databases,
			want:       []string{"gcp_prod", "gcp"},
		},
		{
			name:       "environment",
			expression: `resource.environment_id == "prod"`,
			databases:  databases,
			want:       []string{"gcp_prod"},
		},
		{
			name:       "instance and database name",
			expression: `resource.instance_id == "i2" && resource.database_name.startsWith("g")`,
			databases:  databases,
			want:       []string{"gcp"},
		},
		{
			name:       "no match",
			expression: `resource.database_name == "missing"`,
			databases:  databases,
		},
		{
			name:       "evaluation error",
			expression: `resource.database_labels.unit == "gcp"`,
			databases:  databases,
			wantErr:    "no such key: unit",
		},
		{
			name:       "non-boolean rule",
			expression: `resource.database_name`,
			databases:  databases,
			wantErr:    "expect bool result",
		},
		{
			name:       "invalid rule",
			expression: `resource.unknown == "x"`,
			databases:  databases,
			wantErr:    "undeclared reference",
		},
		{
			name:      "empty rule",
			databases: databases,
			wantErr:   "Syntax error",
		},
		{
			name:       "invalid rule without databases",
			expression: `resource.unknown == "x"`,
		},
		{
			name: "empty rule without databases",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			group := &store.DatabaseGroupMessage{Expression: &expr.Expr{Expression: tt.expression}}
			matches, err := GetMatchedDatabasesInDatabaseGroup(context.Background(), group, tt.databases)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			assert.NoError(t, err)
			var got []string
			for _, database := range matches {
				got = append(got, database.DatabaseName)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCheckIssueApprovedForPlan(t *testing.T) {
	tests := []struct {
		name      string
		issueType storepb.Issue_Type
		issue     *storepb.Issue
		plan      *storepb.PlanConfig
		want      bool
		wantErr   string
	}{
		{
			name:      "database change approved for matching plan version",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 2,
				},
			},
			plan: &storepb.PlanConfig{ApprovalInputVersion: 2},
			want: true,
		},
		{
			name:      "database change stale approval is not approved",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 1,
				},
			},
			plan: &storepb.PlanConfig{ApprovalInputVersion: 2},
		},
		{
			name:      "database change matching version still requires completed approval",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalInputVersion: 2,
				},
			},
			plan: &storepb.PlanConfig{ApprovalInputVersion: 2},
		},
		{
			name:      "non database change keeps existing approval behavior",
			issueType: storepb.Issue_ROLE_GRANT,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 1,
				},
			},
			plan: &storepb.PlanConfig{ApprovalInputVersion: 2},
			want: true,
		},
		{
			name:      "empty approval flow skips approval",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 2,
					ApprovalTemplate: &storepb.ApprovalTemplate{
						Flow: &storepb.ApprovalFlow{},
					},
				},
			},
			plan: &storepb.PlanConfig{ApprovalInputVersion: 2},
			want: true,
		},
		{
			name:      "empty approval role is invalid",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 2,
					ApprovalTemplate: &storepb.ApprovalTemplate{
						Flow: &storepb.ApprovalFlow{Roles: []string{""}},
					},
				},
			},
			plan:    &storepb.PlanConfig{ApprovalInputVersion: 2},
			wantErr: "approval template role at position 1 cannot be empty",
		},
		{
			name:      "blank approval role is invalid",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 2,
					ApprovalTemplate: &storepb.ApprovalTemplate{
						Flow: &storepb.ApprovalFlow{Roles: []string{" "}},
					},
				},
			},
			plan:    &storepb.PlanConfig{ApprovalInputVersion: 2},
			wantErr: "approval template role at position 1 cannot be empty",
		},
		{
			name:      "nil approval flow is invalid",
			issueType: storepb.Issue_DATABASE_CHANGE,
			issue: &storepb.Issue{
				Approval: &storepb.IssuePayloadApproval{
					ApprovalFindingDone:  true,
					ApprovalInputVersion: 2,
					ApprovalTemplate:     &storepb.ApprovalTemplate{},
				},
			},
			plan:    &storepb.PlanConfig{ApprovalInputVersion: 2},
			wantErr: "approval template flow cannot be nil",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CheckIssueApprovedForPlan(&store.IssueMessage{
				Type:    tt.issueType,
				Payload: tt.issue,
			}, &store.PlanMessage{
				Config: tt.plan,
			})
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				assert.False(t, got)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
