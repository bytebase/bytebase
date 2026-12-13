package v1

import (
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

type version struct {
	parts []uint64
}

func newVersion(v string) (*version, error) {
	if v == "" {
		return nil, errors.New("version cannot be empty")
	}
	parts := strings.Split(v, ".")
	r := &version{}
	for _, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil, errors.Errorf("invalid version %q", v)
		}
		r.parts = append(r.parts, n)
	}
	return r, nil
}

func (v *version) lessThan(other *version) bool {
	return slices.Compare(v.parts, other.parts) < 0
}

func (v *version) lessThanOrEqual(other *version) bool {
	return !other.lessThan(v)
}
