//go:build !windows

package vhost

import "os"

func openPageFile(path string) (*os.File, error) { return os.Open(path) }
