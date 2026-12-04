package v1

import (
	"context"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func getSemanticTypesSettingWithBuiltins(ctx context.Context, stores *store.Store) (*storepb.SemanticTypeSetting, error) {
	setting, err := stores.GetSemanticTypesSetting(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return &storepb.SemanticTypeSetting{Types: masker.WithBuiltinSemanticTypes(setting.GetTypes())}, nil
}

func validateStoreAlgorithm(alg *storepb.Algorithm) error {
	if alg == nil || alg.GetMask() == nil {
		return errors.New("masking algorithm must specify a mask")
	}
	switch m := alg.GetMask().(type) {
	case *storepb.Algorithm_FullMask_:
		if m.FullMask == nil {
			return errors.New("full mask must be set")
		}
		if len(m.FullMask.GetSubstitution()) > 16 {
			return errors.New("full mask substitution must be at most 16 bytes")
		}
	case *storepb.Algorithm_RangeMask_:
		if m.RangeMask == nil {
			return errors.New("range mask must be set")
		}
		if len(m.RangeMask.GetSlices()) == 0 {
			return errors.New("range mask must have at least one slice")
		}
		for _, sl := range m.RangeMask.GetSlices() {
			if sl == nil {
				return errors.New("range mask slice must be set")
			}
			start, end := sl.GetStart(), sl.GetEnd()
			if (start >= 0 && end >= 0 && start >= end) || (start < 0 && end < 0 && start >= end) {
				return errors.Errorf("range mask slice must have start (%d) less than end (%d)", start, end)
			}
			if start < 0 && end >= 0 {
				return errors.Errorf("range mask slice cannot have negative start (%d) with non-negative end (%d)", start, end)
			}
		}
	case *storepb.Algorithm_Md5Mask:
		if m.Md5Mask == nil {
			return errors.New("md5 mask must be set")
		}
	case *storepb.Algorithm_InnerOuterMask_:
		if m.InnerOuterMask == nil {
			return errors.New("inner outer mask must be set")
		}
		if m.InnerOuterMask.Type != storepb.Algorithm_InnerOuterMask_INNER &&
			m.InnerOuterMask.Type != storepb.Algorithm_InnerOuterMask_OUTER {
			return errors.New("inner outer mask type has to be specified")
		}
		if m.InnerOuterMask.PrefixLen < 0 || m.InnerOuterMask.SuffixLen < 0 {
			return errors.New("inner outer mask prefix_len and suffix_len must be non-negative")
		}
		if m.InnerOuterMask.Type == storepb.Algorithm_InnerOuterMask_OUTER &&
			m.InnerOuterMask.PrefixLen == 0 && m.InnerOuterMask.SuffixLen == 0 {
			return errors.New("outer mask requires prefix_len or suffix_len greater than 0")
		}
		if m.InnerOuterMask.GetSubstitution() == "" {
			return errors.New("inner outer mask substitution cannot be empty")
		}
		if len(m.InnerOuterMask.GetSubstitution()) > 16 {
			return errors.New("inner outer mask substitution must be at most 16 bytes")
		}
	case *storepb.Algorithm_Sha256Mask:
		if m.Sha256Mask == nil {
			return errors.New("sha256 mask must be set")
		}
	default:
		return errors.New("unsupported masking algorithm")
	}
	return nil
}
