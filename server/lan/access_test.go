package lan

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCorrectWrongManagerRole(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "test-client", LAN: true}, {Op: "add", ID: "other"}, {Op: "service", ID: "other", Service: "admin", Port: 80, Bind: 28080}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	old := g.st.Devices["test-client"]
	if err := g.Apply(Edit{Op: "publisher", ID: "test-client"}); err != nil {
		t.Fatal(err)
	}
	d := g.st.Devices["test-client"]
	if d.LAN || d.Cert != old.Cert || d.Token != old.Token || len(g.st.Rules) != 0 {
		t.Fatal("unsafe role conversion")
	}
	if err := g.Apply(Edit{Op: "service", ID: "test-client", Service: "rdp", Port: 3389, Bind: 1001}); err != nil {
		t.Fatal(err)
	}
	if g.st.Allowed("test-client", "other.admin") {
		t.Fatal("former manager kept access")
	}
}

func TestAutoIDAndLabel(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = g.Apply(Edit{Op: "add", Label: "资料室"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(g.st.Devices) != 2 {
		t.Fatal("duplicate ID")
	}
	for id, d := range g.st.Devices {
		if !validName.MatchString(id) || d.Label != "资料室" {
			t.Fatal(id)
		}
		for _, s := range []string{"电脑", ""} {
			if err := g.Apply(Edit{Op: "rename", ID: id, Label: s}); err != nil || g.st.Devices[id].Label != s || g.st.Devices[id].Cert != d.Cert {
				t.Fatal("rename")
			}
		}
	}
}
func TestRefreshAndLogout(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	admin := randomSecret()
	host := "10.85.40.101:7500"
	h := g.Handler(host, admin, "10.85.40.101", 6000)
	req := func(ip, path, token string, status int) string {
		method := "POST"
		if path == "state" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "https://"+host+"/api/"+path, strings.NewReader("{}"))
		r.RemoteAddr = ip + ":12345"
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s returned %d, expected %d", path, w.Code, status)
		}
		return w.Body.String()
	}
	ip := "10.85.40.2"
	req(ip, "login", "wrong", 401)
	raw := req(ip, "login", admin, 200)
	var v struct{ Session string }
	if json.Unmarshal([]byte(raw), &v) != nil || len(v.Session) < 32 || strings.Contains(raw, admin) {
		t.Fatal("session credential")
	}
	req(ip, "state", v.Session, 200)
	h = g.Handler(host, admin, "10.85.40.101", 6000)
	req(ip, "state", v.Session, 200)
	h = g.Handler(host, randomSecret(), "10.85.40.101", 6000)
	req(ip, "state", v.Session, 401)
	h = g.Handler(host, admin, "10.85.40.101", 6000)
	req("10.85.40.3", "state", v.Session, 401)
	req(ip, "login", v.Session, 401)
	req(ip, "logout", v.Session, 204)
	h = g.Handler(host, admin, "10.85.40.101", 6000)
	req(ip, "state", v.Session, 401)
	req(ip, "state", admin, http.StatusOK)
}
