package doris

import (
	"github.com/bytebase/omni/doris/analysis"
	doriscompletion "github.com/bytebase/omni/doris/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	base.Register(base.OmniEngine(analysis.Engine, doriscompletion.Engine), storepb.Engine_DORIS)
}
