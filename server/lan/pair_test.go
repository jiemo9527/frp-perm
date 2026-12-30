package lan

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPairOnce(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Apply(Edit{Op: "add", ID: "phone"}); err != nil {
		t.Fatal(err)
	}
	key := randomSecret()
	h := g.Handler("10.85.40.10:7500", key, "10.85.40.10", 6000)
	post := func(path, body string, tlsOn, admin bool) int {
		r := httptest.NewRequest("POST", "https://10.85.40.10:7500/api/"+path, strings.NewReader(body))
		r.RemoteAddr = "10.85.40.11:4567"
		r.TLS = nil
		if tlsOn {
			r.TLS = &tls.ConnectionState{}
		}
		r.Header.Set("Content-Type", "application/json")
		if admin {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if post("pair", `{"ID":"phone"}`, false, true) != 403 || post("pair", `{"ID":"phone"}`, true, false) != 401 || post("pair", `{"ID":"phone"}`, true, true) != http.StatusOK {
		t.Fatal("issue boundary")
	}
	token, err := g.pairToken("phone", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body := `{"Token":"` + token + `"}`
	if post("redeem", body, false, false) != 403 {
		t.Fatal("cleartext")
	}
	var wg sync.WaitGroup
	var wins atomic.Int32
	for range 8 {
		wg.Go(func() {
			if post("redeem", body, true, false) == 200 {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
	token, _ = g.pairToken("phone", time.Now().Add(-3*time.Minute))
	if post("redeem", `{"Token":"`+token+`"}`, true, false) != 410 {
		t.Fatal("expired")
	}
	token, _ = g.pairToken("phone", time.Now())
	if err = g.Apply(Edit{Op: "resetidentity", ID: "phone"}); err != nil {
		t.Fatal(err)
	}
	if post("redeem", `{"Token":"`+token+`"}`, true, false) != 410 {
		t.Fatal("reset")
	}
}
