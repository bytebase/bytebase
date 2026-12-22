package v1

import (
	"github.com/bytebase/bytebase/backend/common/permission"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

type queryError struct {
	err         error
	resources   []string
	permission  permission.Permission
	commandType v1pb.QueryResult_CommandError_Type
	// mcpRefused marks a statement the MCP project limit refused before it
	// ran, which names no resource a role request could grant.
	mcpRefused bool
}

func (qe *queryError) Error() string {
	return qe.err.Error()
}
