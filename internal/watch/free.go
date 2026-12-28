package watch

import "syscall"

// spare is what clips leave free on the disk, so that at least the timeline can go on.
const spare = 500 << 20

// free is how many bytes can still be written to a folder.
func free(dir string) (uint64, error) {
	var s syscall.Statfs_t
	err := syscall.Statfs(dir, &s)
	return s.Bavail * uint64(s.Bsize), err
}
