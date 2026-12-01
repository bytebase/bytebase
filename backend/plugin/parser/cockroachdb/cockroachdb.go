package cockroachdb

import (
	"github.com/bytebase/omni/cockroachdb/analysis"
	crdbcompletion "github.com/bytebase/omni/cockroachdb/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	engine := base.OmniEngine(analysis.Engine, crdbcompletion.Engine)
	base.Register(engine, storepb.Engine_COCKROACHDB)
}
