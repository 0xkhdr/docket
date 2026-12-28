package framework

import (
	"os"
	"syscall"
)

// A file replaced by a FIFO between Lstat and open must not block detection.
func openManifest(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}
