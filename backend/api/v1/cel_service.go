package v1

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	expr "google.golang.org/genproto/googleapis/api/expr/v1alpha1"

	"github.com/google/cel-go/cel"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// CelService represents a service for managing CEL.
type CelService struct {
	v1connect.UnimplementedCelServiceHandler
}

// NewCelService returns a CEL service instance.
func NewCelService() *CelService {
	return &CelService{}
}

// BatchParse parses a CEL expression.
func (*CelService) BatchParse(
	_ context.Context,
	req *v1pb.BatchParseRequest,
) (*v1pb.BatchParseResponse, error) {
	e, err := cel.NewEnv(common.IAMPolicyConditionCELAttributes...)
	if err != nil {
		return nil, connect.Errorf(connect.CodeInternal, "failed to create CEL environment: %v", err).WithCause(err)
	}
	resp := &v1pb.BatchParseResponse{}
	for _, expression := range req.Expressions {
		ast, issues := e.Parse(expression)
		if issues != nil && issues.Err() != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrapf(issues.Err(), "failed to parse expression").Error())
		}
		parsedExpr, err := cel.AstToParsedExpr(ast)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInternal, "failed to convert ast to parsed expression: %v", err).WithCause(err)
		}
		resp.Expressions = append(resp.Expressions, parsedExpr.Expr)
	}
	return resp, nil
}

// BatchDeparse deparses a parsed CEL expression.
func (*CelService) BatchDeparse(
	_ context.Context,
	req *v1pb.BatchDeparseRequest,
) (*v1pb.BatchDeparseResponse, error) {
	resp := &v1pb.BatchDeparseResponse{}
	for _, expression := range req.Expressions {
		ast := cel.ParsedExprToAst(&expr.ParsedExpr{Expr: expression})
		expressionStr, err := cel.AstToString(ast)
		if err != nil {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "failed to deparse expression: %v", err).WithCause(err)
		}
		resp.Expressions = append(resp.Expressions, expressionStr)
	}
	return resp, nil
}
