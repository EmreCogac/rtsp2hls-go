//go:build !windows

package hls

import "os"

func replaceFile(src, dst string) error { return os.Rename(src, dst) }
