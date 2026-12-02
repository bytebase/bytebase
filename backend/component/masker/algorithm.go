package masker

import (
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// maxFullMaskSubstitutionBytes is the longest full-mask substitution a rule may set.
const maxFullMaskSubstitutionBytes = 16

// ForAlgorithm returns the masker that a masking rule's algorithm applies.
// Reveal returns a NoneMasker; callers check MasksValues rather than the type.
func ForAlgorithm(algorithm *storepb.MaskingAlgorithm) (Masker, error) {
	switch m := algorithm.GetMask().(type) {
	case *storepb.MaskingAlgorithm_FullMask_:
		if m.FullMask.GetSubstitution() == "" {
			return NewDefaultFullMasker(), nil
		}
		return NewFullMasker(m.FullMask.GetSubstitution()), nil
	case *storepb.MaskingAlgorithm_RangeMask_:
		slices := make([]*MaskRangeSlice, 0, len(m.RangeMask.GetSlices()))
		for _, slice := range m.RangeMask.GetSlices() {
			slices = append(slices, &MaskRangeSlice{Start: slice.Start, End: slice.End, Substitution: slice.Substitution})
		}
		return NewRangeMasker(slices), nil
	case *storepb.MaskingAlgorithm_Sha256Mask:
		return NewSHA256Masker(m.Sha256Mask.GetSalt()), nil
	case *storepb.MaskingAlgorithm_InnerOuterMask_:
		return NewInnerOuterMasker(m.InnerOuterMask.GetType(), m.InnerOuterMask.GetPrefixLen(), m.InnerOuterMask.GetSuffixLen(), m.InnerOuterMask.GetSubstitution())
	case *storepb.MaskingAlgorithm_DefaultPartialMask_:
		return NewDefaultRangeMasker(), nil
	case *storepb.MaskingAlgorithm_Reveal_:
		return NewNoneMasker(), nil
	default:
		return nil, errors.New("masking algorithm is not set")
	}
}

// ValidateAlgorithm reports why a masking rule may not store algorithm. A rule
// must name its algorithm, Reveal included, so a missing one never reads as
// a silent decision to leave data unmasked.
func ValidateAlgorithm(algorithm *storepb.MaskingAlgorithm) error {
	switch m := algorithm.GetMask().(type) {
	case nil:
		return errors.New("algorithm is required; use unmasked to leave matched columns unmasked")
	case *storepb.MaskingAlgorithm_FullMask_:
		if len(m.FullMask.GetSubstitution()) > maxFullMaskSubstitutionBytes {
			return errors.Errorf("full mask substitution must be at most %d bytes", maxFullMaskSubstitutionBytes)
		}
	case *storepb.MaskingAlgorithm_RangeMask_:
		if len(m.RangeMask.GetSlices()) == 0 {
			return errors.New("range mask must have at least one slice")
		}
		for _, slice := range m.RangeMask.GetSlices() {
			if slice.GetStart() < 0 || slice.GetStart() >= slice.GetEnd() {
				return errors.Errorf("range mask slice [%d, %d) must satisfy 0 <= start < end", slice.GetStart(), slice.GetEnd())
			}
		}
	case *storepb.MaskingAlgorithm_InnerOuterMask_:
		if m.InnerOuterMask.GetType() == storepb.MaskingAlgorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED {
			return errors.New("inner outer mask type must be specified")
		}
		if m.InnerOuterMask.GetPrefixLen() < 0 || m.InnerOuterMask.GetSuffixLen() < 0 {
			return errors.New("inner outer mask prefix and suffix lengths must not be negative")
		}
	default:
	}
	return nil
}

// AlgorithmName names the kind of masking an algorithm applies, as masking
// reasons show it.
func AlgorithmName(algorithm *storepb.MaskingAlgorithm) string {
	switch algorithm.GetMask().(type) {
	case *storepb.MaskingAlgorithm_FullMask_:
		return "Full mask"
	case *storepb.MaskingAlgorithm_RangeMask_:
		return "Range mask"
	case *storepb.MaskingAlgorithm_Sha256Mask:
		return "Hash (SHA-256)"
	case *storepb.MaskingAlgorithm_InnerOuterMask_:
		return "Inner/Outer mask"
	case *storepb.MaskingAlgorithm_DefaultPartialMask_:
		return "Partial mask"
	case *storepb.MaskingAlgorithm_Reveal_:
		return "Reveal"
	default:
		return ""
	}
}
