package redshift

import (
	"github.com/bytebase/omni/redshift/analysis"
	"github.com/bytebase/omni/redshift/ast"
	redshiftcompletion "github.com/bytebase/omni/redshift/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine, redshiftcompletion.Engine)
	base.Register(engine, storepb.Engine_REDSHIFT)
}

// GetNode extracts the omni AST node from a base.AST interface.
func GetNode(a base.AST) (ast.Node, bool) {
	return base.ExtractNode[ast.Node](a)
}
