// Package mssql implements the SQL advisor rules for MSSQL.
package mssql

import (
	"github.com/bytebase/omni/mssql/ast"
	mssqlv1review "github.com/bytebase/omni/mssql/v1review"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	mssqlparser "github.com/bytebase/bytebase/backend/plugin/parser/mssql"
)

func init() {
	advisor.RegisterV1(storepb.Engine_MSSQL, func(a base.AST) (ast.Node, bool) {
		n, ok := mssqlparser.GetNode(a)
		return n, ok && n != nil
	}, mssqlv1review.Engine)
}
