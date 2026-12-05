package parser

import (
	omniengines "github.com/bytebase/omni/engines"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Capability returns engine's implementation of an omni contract.
func Capability[T any](engine storepb.Engine) (T, bool) {
	return omniengines.Capability[T](engines.Kind(engine))
}

func has[T any](engine storepb.Engine) bool {
	_, ok := Capability[T](engine)
	return ok
}

func unsupported(engine storepb.Engine) error {
	return errors.Errorf("engine %s is not supported", engine)
}
