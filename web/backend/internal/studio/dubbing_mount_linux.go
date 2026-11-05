//go:build linux

package studio

import "syscall"

// Linux reports the mount's read-only bit through statfs. This is a necessary
// condition, not proof that the broker-sealed inode cannot change elsewhere.
func dubbingReadOnlyMount(path string) bool {
	var fs syscall.Statfs_t
	return syscall.Statfs(path, &fs) == nil && fs.Flags&1 != 0
}
