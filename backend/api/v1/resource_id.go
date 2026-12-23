package v1

import (
	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/common"
)

func validateResourceID(resourceID string) error {
	if !common.IsValidResourceID(resourceID) {
		return connect.Errorf(connect.CodeInvalidArgument, "invalid resource ID %q", resourceID)
	}
	return nil
}
