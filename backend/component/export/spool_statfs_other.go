//go:build !linux && !darwin

package export

import "math"

func defaultStatfsFreeBytes(string) (int64, error) {
	return math.MaxInt64, nil
}
