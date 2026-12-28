//go:build !linux

package framework

import "os"

func openManifest(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
