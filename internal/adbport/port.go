// Package adbport routes one explicitly selected local TCP service on Android.
// A zero port means unavailable; do not fall back to another local service.
package adbport

import (
	"bufio"
	"io"
	"strconv"
	"sync/atomic"
)

// Configured once before the first dial. Only the Android parent can opt in.
type Route struct {
	current atomic.Pointer[selection]
}

type selection struct {
	service string
	port    int
}

var Local Route

func (r *Route) Enable(service string) { r.current.Store(&selection{service: service}) }

func (r *Route) Follow(s io.Reader) {
	lines := bufio.NewScanner(s)
	for lines.Scan() {
		p, err := strconv.ParseUint(lines.Text(), 10, 16)
		if err != nil || p < 1024 {
			p = 0
		}
		if old := r.current.Load(); old != nil {
			r.current.Store(&selection{service: old.service, port: int(p)})
		}
	}
}

// Endpoint is comparable: fixed probes can share a result by port, but an
// automatic probe also depends on the discovery generation (even A -> 0 -> A).
type Endpoint struct {
	Port     int
	selected *selection
}

func (r *Route) Resolve(name, protocol, ip string, port int) Endpoint {
	if protocol == "stcp" && ip == "127.0.0.1" {
		if s := r.current.Load(); s != nil && s.service != "" && name == s.service {
			return Endpoint{Port: s.port, selected: s}
		}
	}
	return Endpoint{Port: port}
}

func (r *Route) Target(name string, port int) int {
	return r.Resolve(name, "stcp", "127.0.0.1", port).Port
}

func (e Endpoint) Auto() bool            { return e.selected != nil }
func (r *Route) Current(e Endpoint) bool { return !e.Auto() || r.current.Load() == e.selected }
