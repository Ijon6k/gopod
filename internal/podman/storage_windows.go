//go:build windows

package podman

// Windows builds are cross-compiled only; GOPOD runs on Linux rootless Podman.
func readRootStorageStats() (usedGB, totalGB float64) {
	return 0, 0
}
