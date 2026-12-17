package v1

import (
	"errors"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/store"
)

// Capacity errors are distinct from IAM denials and feature upgrade prompts.
func capacityError(err error) error {
	if errors.Is(err, enterprise.ErrPolicyUnavailable) {
		return connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	var limit *store.CapacityError
	if !errors.As(err, &limit) {
		return nil
	}
	result := connect.NewError(connect.CodeResourceExhausted, limit)
	if detail, err := connect.NewErrorDetail(&errdetails.ErrorInfo{
		Domain:   "bytebase.com",
		Reason:   "CAPACITY_EXCEEDED",
		Metadata: capacityMetadata(limit),
	}); err == nil {
		result.AddDetail(detail)
	}
	return result
}

func capacityMetadata(limit *store.CapacityError) map[string]string {
	return map[string]string{
		"resource": string(limit.Resource),
		"count":    strconv.Itoa(limit.Count),
		"limit":    strconv.Itoa(limit.Limit),
		"increase": strconv.Itoa(limit.Increase),
	}
}
