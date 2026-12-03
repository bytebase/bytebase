package model

import (
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

type Version struct {
	parts []uint64
}

func NewVersion(v string) (*Version, error) {
	if v == "" {
		return nil, errors.New("version cannot be empty")
	}
	parts := strings.Split(v, ".")
	r := &Version{}
	for _, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil, errors.Errorf("invalid version %q", v)
		}
		r.parts = append(r.parts, n)
	}
	return r, nil
}

func (v *Version) LessThan(other *Version) bool {
	return slices.Compare(v.parts, other.parts) < 0
}

func (v *Version) LessThanOrEqual(other *Version) bool {
	return !other.LessThan(v)
}
