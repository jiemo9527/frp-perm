package main

import (
	"io"
	"os"

	"github.com/fatedier/frp/internal/adbport"
)

// The foreground service owns stdin. Never keep a tunnel after its process dies.
func init() {
	if os.Getenv("FRP_WADB_PARENT") == "1" {
		name := os.Getenv("FRP_WADB_AUTO_SERVICE")
		adbport.Local.Enable(name)
		go func() {
			if name == "" {
				_, _ = io.Copy(io.Discard, os.Stdin)
			} else {
				adbport.Local.Follow(os.Stdin)
			}
			os.Exit(0)
		}()
	}
}
