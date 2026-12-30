package main

import (
	"io"
	"os"
)

// The foreground service owns stdin. Never keep a tunnel after its process dies.
func init() {
	if os.Getenv("FRP_WADB_PARENT") == "1" {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}()
	}
}
