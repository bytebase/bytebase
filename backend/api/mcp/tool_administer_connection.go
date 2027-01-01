package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// connectionTest is a request that connects as another would, and saves nothing.
type connectionTest struct {
	procedure string
	request   proto.Message
}

// connectionTests returns the tests of the connections request would save. An
// instance is saved even when Bytebase cannot connect to it, so the tool tests
// first, as the console does.
func (s *Server) connectionTests(ctx context.Context, procedure string, request proto.Message) ([]connectionTest, error) {
	switch r := request.(type) {
	case *v1pb.CreateInstanceRequest:
		if r.GetValidateOnly() {
			return nil, nil
		}
		test := proto.CloneOf(r)
		test.ValidateOnly = true
		return []connectionTest{{procedure, test}}, nil
	case *v1pb.AddDataSourceRequest:
		if r.GetValidateOnly() {
			return nil, nil
		}
		test := proto.CloneOf(r)
		test.ValidateOnly = true
		return []connectionTest{{procedure, test}}, nil
	case *v1pb.UpdateDataSourceRequest:
		if r.GetValidateOnly() {
			return nil, nil
		}
		test := proto.CloneOf(r)
		test.ValidateOnly = true
		return []connectionTest{{procedure, test}}, nil
	case *v1pb.UpdateInstanceRequest:
		return s.createdInstanceTests(ctx, r)
	case *v1pb.BatchUpdateInstancesRequest:
		return s.createdInstanceTests(ctx, r.GetRequests()...)
	default:
		return nil, nil
	}
}

// createdInstanceTests tests the instances that updates would create. An update
// has no validate_only of its own.
func (s *Server) createdInstanceTests(ctx context.Context, updates ...*v1pb.UpdateInstanceRequest) ([]connectionTest, error) {
	var tests []connectionTest
	for _, update := range updates {
		if !update.GetAllowMissing() {
			continue
		}
		name := update.GetInstance().GetName()
		resp, err := s.apiRequest(ctx, v1connect.InstanceServiceGetInstanceProcedure, map[string]any{"name": name})
		if err != nil {
			return nil, err
		}
		if resp.Status < http.StatusBadRequest {
			continue
		}
		if connectCodeOf(resp.Body) != connect.CodeNotFound {
			refused := resp.refused()
			refused.reason = fmt.Sprintf("failed to read %s: %s", name, refused.reason)
			return nil, refused
		}
		test := &v1pb.CreateInstanceRequest{Instance: update.GetInstance(), ValidateOnly: true}
		if projectID, instanceID, err := common.GetProjectIDInstanceID(name); err == nil {
			parent := common.FormatProject(projectID)
			test.Parent, test.InstanceId = &parent, instanceID
		} else if test.InstanceId, err = common.GetInstanceID(name); err != nil {
			return nil, errors.Wrapf(err, "%q names no instance", name)
		}
		tests = append(tests, connectionTest{v1connect.InstanceServiceCreateInstanceProcedure, test})
	}
	return tests, nil
}

// testConnections connects as request would once it is saved. The user has
// confirmed request, which takes the actions given.
func (s *Server) testConnections(ctx context.Context, procedure string, request proto.Message, actions []auth.MCPAction, unasked unaskedWrite) error {
	tests, err := s.connectionTests(ctx, procedure, request)
	if err != nil {
		return err
	}
	for _, test := range tests {
		resp, err := s.sendCovered(ctx, test, actions)
		if err := connectionTestFailure(resp, err, unasked); err != nil {
			return err
		}
	}
	return nil
}

// connectionTestFailure returns why the test that resp and err answer failed, or
// nil. Only a test that ran says anything about the connection.
func connectionTestFailure(resp *apiResponse, err error, unasked unaskedWrite) error {
	why := refusal(resp, err)
	if why == "" {
		return nil
	}
	if err == nil {
		if stopped := neverReached(resp.refused(), unasked.notDone+": "+why, unasked); stopped != nil {
			return stopped
		}
	}
	return &toolError{
		Code:       "CONNECTION_TEST_FAILED",
		Message:    fmt.Sprintf("Bytebase's connection test refused the request, so %s: %s", unasked.notDone, why),
		Suggestion: "correct the request with the user as the message says, then call administer_workspace again; the user confirms the corrected request in a new form",
	}
}

// sendCovered sends a test under the confirmation of the request it tests, if
// it takes no action that the confirmation does not cover.
func (s *Server) sendCovered(ctx context.Context, test connectionTest, actions []auth.MCPAction) (*apiResponse, error) {
	body, err := protojson.Marshal(test.request)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build the connection test")
	}
	resp, err := s.apiRequest(auth.WithMCPFormPreview(ctx), test.procedure, json.RawMessage(body))
	if err != nil {
		return nil, err
	}
	asked := auth.MCPChangeFromErrorInfo(confirmationInfoIn(resp.Body))
	if asked == nil || slices.ContainsFunc(asked.Actions, func(action auth.MCPAction) bool { return !slices.Contains(actions, action) }) {
		return resp, nil
	}
	return s.apiRequest(auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: test.procedure,
		Request:   auth.MCPRequestDigest(test.request),
		Actions:   asked.Actions,
		Digest:    asked.Digest,
		ToolTest:  true,
	}), test.procedure, json.RawMessage(body))
}
