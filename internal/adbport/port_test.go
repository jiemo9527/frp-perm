package adbport

import (
	"strings"
	"testing"
)

func TestAutoIsOptInAndScoped(t *testing.T) {
	var r Route
	if r.Target("wadb", 5001) != 5001 {
		t.Fatal("fixed mode changed")
	}
	r.Enable("手机调试")
	if r.Target("手机调试", 5001) != 0 {
		t.Fatal("auto mode must not expose fixed port while waiting")
	}
	for _, p := range []struct {
		line string
		want int
	}{{"41234", 41234}, {"43751", 43751}, {"0", 0}, {"65536", 0}, {"80", 0}, {"127.0.0.1:5555", 0}, {"42000", 42000}} {
		r.Follow(strings.NewReader(p.line + "\n"))
		if got := r.Target("手机调试", 5001); got != p.want {
			t.Fatalf("%s: got %d", p.line, got)
		}
		for _, name := range []string{"wadb", "手机调试2", "other", "手机调试.udp"} {
			if r.Target(name, 5001) != 5001 {
				t.Fatal("unrelated route changed", name)
			}
		}
	}
}
func TestAutoOnlyLoopbackSTCP(t *testing.T) {
	var r Route
	r.Enable("wadb")
	r.Follow(strings.NewReader("40000\n"))
	for _, test := range []struct{ name, protocol, ip string }{
		{"other", "stcp", "127.0.0.1"},
		{"wadb", "tcp", "127.0.0.1"},
		{"wadb", "sudp", "127.0.0.1"},
		{"wadb", "stcp", "127.0.0.2"},
		{"wadb", "stcp", "localhost"},
	} {
		if e := r.Resolve(test.name, test.protocol, test.ip, 5555); e.Auto() || e.Port != 5555 {
			t.Fatalf("unexpected automatic target for %+v", test)
		}
	}
}
