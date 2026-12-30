package lan

import (
	"github.com/fatedier/frp/pkg/msg"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNetworkSettings(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	key := randomSecret()
	host := "10.85.40.1:7500"
	h := g.Handler(host, key, "10.85.40.1", 6000)
	req := func(ip, body string) int {
		path, m := "/api/state", "GET"
		if body != "" {
			path, m = "/api/edit", "POST"
		}
		r := httptest.NewRequest(m, "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = ip + ":5023"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	addr := "10.85.40.22"
	peer := "10.86.1.6"
	if req(peer, "") != 403 {
		t.Fatal("initial isolation")
	}
	for _, list := range []string{`[]`, `["0.0.0.0/0"]`, `["10.86.1.0/24"]`, `["10.85.40.22/24"]`, `["10.85.40.0/24","10.85.40.0/25"]`, `["10.85.40.0/24","203.0.113.0/24"]`, `["10.0.0.0/8"]`, `["10.85.40.0/24","::1/128"]`} {
		if req(addr, `{"Op":"networks","Networks":`+list+`}`) != 400 {
			t.Fatal(list)
		}
	}
	if req(addr, `{"Op":"networks","Networks":["10.85.40.0/24","10.86.1.0/24"]}`) != http.StatusNoContent || req(peer, "") != 200 {
		t.Fatal("add LAN")
	}
	if err = g.Apply(Edit{Op: "add", ID: "home", LAN: true}); err != nil {
		t.Fatal(err)
	}
	login := &msg.Login{User: "home", RunID: "test"}
	if err = g.Reserve(login, peer+":4321", g.Token("home")); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer b.Close()
	defer a.Close()
	g.sessions[&lanConn{a, peer}] = "home"
	if req(addr, `{"Op":"networks","Networks":["10.85.40.22/32"]}`) != 204 || req(peer, "") != 403 || req(addr, "") != 200 {
		t.Fatal("remove network")
	}
	b.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = b.Read(make([]byte, 1)); err == nil || err.Error() != "EOF" {
		t.Fatalf("not closed: %v", err)
	}
	if len(g.owners) != 0 {
		t.Fatal("stale manager")
	}
	g, err = Open(dir, "10.85.40.0/24")
	if err != nil || g.Local("10.85.40.12:3") || !g.Local(addr+":2") || !g.Local("127.0.0.1:4") {
		t.Fatal("restart")
	}
}

type lanConn struct {
	net.Conn
	ip string
}

func (l *lanConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP(l.ip), Port: 4321} }
