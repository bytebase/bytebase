package starrocks

import (
	"github.com/bytebase/omni/starrocks/analysis"
	starrockscompletion "github.com/bytebase/omni/starrocks/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	base.Register(base.OmniEngine(analysis.Engine, starrockscompletion.Engine), storepb.Engine_STARROCKS)
}
