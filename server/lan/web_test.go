package lan

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublishIdentity(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "phone"}, {Op: "add", ID: "pc"}, {Op: "service", ID: "phone", Service: "files", Port: 8080, Bind: 18080}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	k := g.st.Devices["phone"].Services["files"].Key
	if !g.Publish("phone", "phone.files", "stcp", k) || g.Publish("phone", "phone.files", "tcp", k) || g.Publish("pc", "phone.files", "stcp", k) || g.Publish("phone", "phone.files", "stcp", "wrong") {
		t.Fatal("registration check")
	}
}

func TestManagementBoundary(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	g.Apply(Edit{Op: "add", ID: "pc"})
	key := randomSecret()
	h := g.Handler("10.85.40.101:7601", key, "10.85.40.101", 6001)
	for _, tt := range []struct {
		ip, host, key string
		status        int
	}{{"10.85.40.8:5000", "10.85.40.101:7601", key, 200}, {"10.85.40.8:5000", "10.85.40.101:7601", "", 401}, {"10.85.40.8:5000", "example.org", key, 403}, {"198.51.100.5:4000", "10.85.40.101:7601", key, 403}, {"[2001:db8::1]:80", "10.85.40.101:7601", key, 403}} {
		r := httptest.NewRequest(http.MethodGet, "/api/state", nil)
		r.Host = tt.host
		r.RemoteAddr = tt.ip
		r.Header.Set("X-Forwarded-For", "10.85.40.30")
		r.Header.Set("Authorization", "Bearer "+tt.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.status {
			t.Fatal(tt.ip, w.Code)
		}
		for _, secret := range []string{g.st.Devices["pc"].Token, "PRIVATE KEY", key} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("secret leak")
			}
		}
	}
}
