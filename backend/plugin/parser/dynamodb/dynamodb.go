package dynamodb

import (
	"github.com/bytebase/omni/dynamodb/analysis"
	"github.com/bytebase/omni/dynamodb/completion"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func init() {
	base.Register(base.OmniEngine(analysis.Engine, completion.Engine), storepb.Engine_DYNAMODB)
}
