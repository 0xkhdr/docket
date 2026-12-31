//go:build !gtk || !cgo || !linux

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "docket-gtk: build on Linux with CGO_ENABLED=1, GTK4 development files, and -tags gtk")
	os.Exit(1)
}
