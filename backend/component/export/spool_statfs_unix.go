//go:build linux || darwin

package export

import (
	"math"
	"syscall"
)

func defaultStatfsFreeBytes(dir string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0, nil
	}
	bsize := uint64(stat.Bsize)
	if stat.Bavail > math.MaxInt64/bsize {
		return math.MaxInt64, nil
	}
	return int64(stat.Bavail * bsize), nil
}
