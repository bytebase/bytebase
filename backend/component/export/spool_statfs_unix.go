//go:build linux || darwin

package export

import "syscall"

func defaultStatfsFreeBytes(dir string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return statfsAvailableBytes(stat.Bavail, int64(stat.Bsize)), nil
}
