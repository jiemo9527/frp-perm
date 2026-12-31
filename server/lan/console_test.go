package lan

import (
	"encoding/json"
	"github.com/fatedier/frp/pkg/util/version"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConsoleOperations(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	key := randomSecret()
	host := "10.85.40.1:7500"
	h := g.Handler(host, key, "10.85.40.1", 6000)
	req := func(path, body string, auth bool, expected int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "http://"+host+"/api/"+path, strings.NewReader(body))
		if auth {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = "10.85.40.8:4321"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s HTTP %d, wanted %d", path, w.Code, expected)
		}
		return w.Body.String()
	}
	for _, path := range []string{"program", "history", "probe"} {
		b := "{}"
		if path == "history" {
			b = ""
		}
		req(path, b, false, http.StatusUnauthorized)
	}
	req("program", `{"Platform":"Windows/.."}`, true, 400)
	apply := func(body string) { t.Helper(); req("edit", body, true, 204) }
	apply(`{"Op":"add","ID":"demo"}`)
	apply(`{"Op":"pool","Pool":"127.20.8.0/24","MinPort":22000,"MaxPort":22999}`)
	apply(`{"Op":"organize","ID":"demo","Favorite":true,"Group":"设备组"}`)
	apply(`{"Op":"address","ID":"demo","Loopback":"127.20.8.15"}`)
	apply(`{"Op":"service","ID":"demo","Service":"desk","Protocol":"tcp+udp","Port":3389}`)
	apply(`{"Op":"pause","ID":"demo","Service":"desk"}`)
	var view struct {
		Version, ClientVersion, AndroidVersion, Pool string
		MinPort, MaxPort                             int
		Devices                                      []struct {
			Group, Loopback string
			Favorite        bool
			Services        []struct {
				Paused bool
				Status string
				Bind   int
			}
		}
	}
	if err = json.Unmarshal([]byte(req("state", "", true, 200)), &view); err != nil {
		t.Fatal(err)
	}
	if view.Version != version.Full() || view.ClientVersion != view.Version || view.AndroidVersion == "" || view.Pool != "127.20.8.0/24" || view.MinPort != 22000 || view.MaxPort != 22999 || len(view.Devices) != 1 {
		t.Fatal("runtime metadata missing")
	}
	d := view.Devices[0]
	if !d.Favorite || d.Group != "设备组" || d.Loopback != "127.20.8.15" || len(d.Services) != 1 {
		t.Fatal("metadata")
	}
	s := d.Services[0]
	if !s.Paused || s.Status != "paused" || s.Bind < 22000 || s.Bind > 22999 {
		t.Fatal("paused service")
	}
	apply(`{"Op":"resume","ID":"demo","Service":"desk"}`)
	req("profile", `{"ID":"demo"}`, true, 200)
	events := req("history", "", true, 200)
	for _, v := range []string{key, "PRIVATE KEY", "CERTIFICATE", g.Token("demo"), g.st.Devices["demo"].Services["desk"].Key} {
		if v != "" && strings.Contains(events, v) {
			t.Fatal("sensitive material in events")
		}
	}
	for _, v := range []string{"demo", "10.85.40.8", "导出", "暂停", "恢复"} {
		if !strings.Contains(events, v) {
			t.Fatalf("audit missing %s", v)
		}
	}
}
