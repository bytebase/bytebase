package iam

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
)

// dataChangeWidth is the width of a line in an MCP confirmation form. The grants
// a warning is about may take the other lines.
const dataChangeWidth = 70

// RoleGrant is a role, as "roles/{role}", given under a condition.
type RoleGrant struct {
	Role      string
	Condition string
}

// DataChangeWarning says where grants let people change data in SQL Editor, and
// is empty when they do not. A grant with no environment condition does
// everywhere until it ends, also when it starts later.
func (m *Manager) DataChangeWarning(ctx context.Context, workspaceID string, grants ...*RoleGrant) (string, error) {
	environments, err := m.store.GetEnvironment(ctx, workspaceID)
	if err != nil {
		return "", errors.Wrap(err, "failed to get environments")
	}
	now := time.Now()
	everywhere, unset := false, false
	var in []string
	for _, grant := range grants {
		permissions, err := m.GetPermissions(ctx, workspaceID, grant.Role)
		if err != nil {
			return "", errors.Wrapf(err, "failed to get the permissions of %s", grant.Role)
		}
		if !permissions[permission.SQLDdl] && !permissions[permission.SQLDml] {
			continue
		}
		if !strings.Contains(grant.Condition, common.CELAttributeResourceEnvironmentID) {
			holds, err := mayHoldFrom(now, grant.Condition, nil)
			if err != nil {
				return "", errors.Wrapf(err, "invalid condition for %s", grant.Role)
			}
			everywhere = everywhere || holds
			continue
		}
		allowedIn := func(environmentID string) (bool, error) {
			ok, err := mayHoldFrom(now, grant.Condition, map[string]any{common.CELAttributeResourceEnvironmentID: environmentID})
			return ok, errors.Wrapf(err, "invalid condition for %s", grant.Role)
		}
		for _, environment := range environments.GetEnvironments() {
			ok, err := allowedIn(environment.GetId())
			if err != nil {
				return "", err
			}
			if name := strconv.Quote(environment.GetId()); ok && !slices.Contains(in, name) {
				in = append(in, name)
			}
		}
		// SQL Editor checks a database with no environment as in environment "".
		ok, err := allowedIn("")
		if err != nil {
			return "", err
		}
		unset = unset || ok
	}
	if everywhere {
		return "SQL Editor lets them change data without approval in any environment.", nil
	}
	if len(in) == 0 && !unset {
		return "", nil
	}
	if len(in) == 0 {
		return "They can change data without approval where no environment is set.", nil
	}
	text, end, rest := "SQL Editor lets them change data without approval in ", ".", "."
	if unset {
		text, end, rest = "They can change data without approval in ", " or no environment.", " or none."
	}
	if listed := text + strings.Join(in, ", ") + end; len(listed) <= dataChangeWidth {
		return listed, nil
	}
	if len(in) == 1 {
		return text + "1 environment" + rest, nil
	}
	return fmt.Sprintf("%s%d environments%s", text, len(in), rest), nil
}
