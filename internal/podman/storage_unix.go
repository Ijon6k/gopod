//go:build !windows

package podman

import "syscall"

func readRootStorageStats() (usedGB, totalGB float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil || st.Blocks == 0 || st.Bsize <= 0 {
		return 0, 0
	}
	blockSize := float64(st.Bsize)
	totalBytes := float64(st.Blocks) * blockSize
	usedBytes := float64(st.Blocks-st.Bfree) * blockSize
	if usedBytes < 0 {
		usedBytes = 0
	}
	const gb = 1024 * 1024 * 1024
	return usedBytes / gb, totalBytes / gb
}
