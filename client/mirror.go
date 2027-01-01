package client

import (
	"encoding/base64"
	"fmt"
	"os"
	"runtime"
	"strings"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
)

type mirrorHint struct {
	label string
	rdp   bool
}

func mirrorHints(visits []msg.ManagedVisit) map[string]mirrorHint {
	hints := make(map[string]mirrorHint)
	for _, v := range visits {
		hints[v.Owner+"."+v.Name] = mirrorHint{v.Label, v.RDP}
	}
	return hints
}

// Use only validated managed visitors and their actual bind results, never publication logs.
func mirrorList(v []v1.VisitorConfigurer, states map[string]string, hints map[string]mirrorHint) string {
	var items []string
	for _, cfg := range v {
		b := cfg.GetBaseConfig()
		if !hints[b.Name].rdp && b.Type == "stcp" && states[b.Name] == "listening" && msg.ValidLoopback(b.BindAddr) && b.BindPort > 0 && b.BindPort <= 65535 {
			item := fmt.Sprintf("%s@%s:%d", b.Name, b.BindAddr, b.BindPort)
			if label := hints[b.Name].label; label != "" && len(label) <= 96 {
				item += "#" + base64.RawURLEncoding.EncodeToString([]byte(label))
			}
			items = append(items, item)
		}
	}
	return strings.Join(items, " ")
}

// Serialized under managed.mu; a per-process marker separates snapshots from untrusted log lines.
func mirrorSnapshot(v []v1.VisitorConfigurer, states map[string]string, hints map[string]mirrorHint) {
	if runtime.GOOS == "android" && os.Getenv("FRP_WADB_PARENT") == "1" {
		if marker := os.Getenv("FRP_VISIT_MARKER"); marker != "" {
			fmt.Println(marker, mirrorList(v, states, hints))
		}
	}
}
