package store

import (
	"strings"

	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	celoverloads "github.com/google/cel-go/common/overloads"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// AccountListFilter contains the filter query for service accounts and workload identities.
type AccountListFilter struct {
	Query     *qb.Query
	ProjectID *string
}

// GetAccountListFilter parses a CEL filter string and returns a query for filtering service accounts and workload identities.
func GetAccountListFilter(filter string) (*AccountListFilter, error) {
	if filter == "" {
		return &AccountListFilter{}, nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return nil, err
	}

	var getFilter func(expr celast.Expr) (*qb.Query, error)
	var projectID *string

	parseToSQL := func(variable string, value any) (*qb.Query, error) {
		switch variable {
		case "email":
			return qb.Q().Space("email = ?", value.(string)), nil
		case "name":
			return qb.Q().Space("name = ?", value.(string)), nil
		case "state":
			stateStr, ok := value.(string)
			if !ok {
				return nil, errors.Errorf("state value must be string, got %T", value)
			}
			// Try with STATE_ prefix first (e.g., "STATE_ACTIVE", "STATE_DELETED")
			v1State, ok := v1pb.State_value[stateStr]
			if !ok {
				// If not found, try without STATE_ prefix (e.g., "ACTIVE", "DELETED")
				if v, exists := v1pb.State_value[strings.TrimPrefix(stateStr, "STATE_")]; exists {
					v1State = v
					ok = true
				}
			}
			if !ok {
				return nil, errors.Errorf("invalid state filter %q", value)
			}
			return qb.Q().Space("deleted = ?", v1pb.State(v1State) == v1pb.State_DELETED), nil
		case "project":
			pid, err := common.GetProjectID(value.(string))
			if err != nil {
				return nil, errors.Errorf("invalid project filter %q", value)
			}
			projectID = &pid
			return qb.Q().Space("TRUE"), nil
		default:
			return nil, errors.Errorf("unsupported variable %q", variable)
		}
	}

	parseToEmailsSQL := func(value any) (*qb.Query, error) {
		rawEmails, ok := value.([]any)
		if !ok {
			return nil, errors.Errorf("invalid email filter %v", value)
		}
		if len(rawEmails) == 0 {
			return nil, errors.Errorf("empty email filter")
		}
		emails := make([]string, 0, len(rawEmails))
		for _, rawEmail := range rawEmails {
			email, ok := rawEmail.(string)
			if !ok {
				return nil, errors.Errorf("invalid email filter %v", rawEmail)
			}
			// Emails are stored in lower case.
			emails = append(emails, strings.ToLower(email))
		}
		return qb.Q().Space("email = ANY(?)", emails), nil
	}

	getFilter = func(expr celast.Expr) (*qb.Query, error) {
		q := qb.Q()
		switch expr.Kind() {
		case celast.CallKind:
			functionName := expr.AsCall().FunctionName()
			switch functionName {
			case celoperators.LogicalOr:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.Or("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.LogicalAnd:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.And("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.Equals:
				variable, value := getVariableAndValueFromExpr(expr)
				return parseToSQL(variable, value)
			case celoperators.In:
				variable, value := getVariableAndValueFromExpr(expr)
				if variable != "email" {
					return nil, errors.Errorf(`only "email" supports "in" operator, but found %q`, variable)
				}
				return parseToEmailsSQL(value)
			case celoverloads.Contains:
				variable := expr.AsCall().Target().AsIdent()
				args := expr.AsCall().Args()
				if len(args) != 1 {
					return nil, errors.Errorf(`invalid args for %q`, variable)
				}
				value := args[0].AsLiteral().Value()
				if variable != "name" && variable != "email" {
					return nil, errors.Errorf(`only "name" and "email" support %q operator, but found %q`, celoverloads.Contains, variable)
				}
				strValue, ok := value.(string)
				if !ok {
					return nil, errors.Errorf("expect string, got %T, hint: filter literals should be string", value)
				}
				return qb.Q().Space("LOWER("+variable+") LIKE ? ESCAPE '\\'", containsPattern(strings.ToLower(strValue))), nil
			default:
				return nil, errors.Errorf("unexpected function %v", functionName)
			}
		default:
			return nil, errors.Errorf("unexpected expr kind %v", expr.Kind())
		}
	}

	q, err := getFilter(ast.NativeRep().Expr())
	if err != nil {
		return nil, err
	}

	return &AccountListFilter{
		Query:     qb.Q().Space("(?)", q),
		ProjectID: projectID,
	}, nil
}
