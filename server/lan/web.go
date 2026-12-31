package lan

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fatedier/frp/pkg/util/version"
)

//go:embed index.html
var page []byte

func (g *Gate) AdminKey() (string, error) {
	path := filepath.Join(g.dir, "admin.key")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		s := randomSecret()
		return s, atomicSave(path, []byte(s))
	}
	if err != nil || len(b) != 64 {
		return "", errors.New("invalid admin.key")
	}
	return string(b), nil
}

type runtimeInfo struct {
	Admin, DefaultHost string
	DefaultPort        int
}

func (g *Gate) snapshot() []byte { return g.view(runtimeInfo{}) }
func (g *Gate) view(info runtimeInfo) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	type service struct {
		Name, Protocol, Tunnel string
		Port, Bind             int
		Status                 string
		Channels               map[string]string
		Loopback               string
		LocalPort              int
		Paused                 bool
	}
	type device struct {
		ID, Label, Loopback           string
		LAN, Disabled, Online, Custom bool
		Group                         string
		Favorite                      bool
		Services                      []service
		Info                          deviceInfo
	}
	devices := []device{}
	live := map[string]bool{}
	for _, p := range g.peers {
		live[p.id] = true
	}
	for _, id := range slices.Sorted(maps.Keys(g.st.Devices)) {
		d := g.st.Devices[id]
		v := device{id, d.Label, d.Loopback, d.LAN, d.Disabled, live[id] && !d.Disabled, d.Custom != nil, d.Group, d.Favorite, []service{}, g.infoLocked(id, d, live[id] && !d.Disabled)}
		for _, name := range slices.Sorted(maps.Keys(d.Services)) {
			s := d.Services[name]
			status, channels := serviceInfo(v.Info, name, s, d.Disabled)
			if s.Paused {
				status = "paused"
				channels = map[string]string{}
			}
			v.Services = append(v.Services, service{name, s.protocol(), s.tunnel(), s.Port, s.Bind, status, channels, d.Loopback, s.Bind, s.Paused})
		}
		devices = append(devices, v)
	}
	b, _ := json.Marshal(map[string]any{
		"Version": version.Full(), "ClientVersion": version.Full(), "AndroidVersion": androidVersion, "AndroidCoreVersion": androidCoreVersion,
		"Pool": g.st.Pool, "MinPort": g.st.MinPort, "MaxPort": g.st.MaxPort,
		"Runtime": info, "Endpoint": g.st.Endpoint, "EndpointPort": g.st.EndpointPort, "Devices": devices, "Rules": append([]Rule{}, g.st.Rules...), "LAN": strings.Join(g.networksLocked(), ", "), "Networks": g.networksLocked(), "Streams": len(g.streams)})
	return b
}
func (g *Gate) profile(id, addr string, port int) ([]byte, error) {
	data, _, err := g.exportProfile(id, addr, port, false)
	return data, err
}
func (g *Gate) exportProfile(id, addr string, port int, bundle bool) ([]byte, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.exportLocked(id, addr, port, bundle)
}
func (g *Gate) exportLocked(id, addr string, port int, bundle bool) ([]byte, string, error) {
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return nil, "", errors.New("未知或已停用的设备")
	}
	opts := g.st.options(d, runtimeInfo{DefaultHost: addr, DefaultPort: port})
	text := opts.text() + g.st.managed(id, false)
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	add := func(name, content string) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0600)
		f, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, content)
		return err
	}
	// Configuration stays at the front: the Android app stops reading once it has these four.
	files := [][2]string{{"frpc.toml", text}, {"ca.crt", g.st.CA}, {"client.crt", d.Cert}, {"client.key", d.Private}}
	for _, f := range files {
		if err := add(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	if bundle {
		files[0][1] += "log.to = \"frpc.log\"\n" // The Windows client runs without a window.
		for _, f := range files {
			if err := add("Windows/"+f[0], f[1]); err != nil {
				return nil, "", err
			}
		}
	}
	if err := z.Close(); err != nil {
		return nil, "", err
	}
	return data.Bytes(), d.Label, nil
}
func (g *Gate) Handler(host, key, addr string, port int) http.Handler {
	auth := newSessionStore(g.dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		origin := r.Header.Get("Origin")
		if r.Host != host || !g.Local(r.RemoteAddr) || (origin != "" && origin != scheme+"://"+host) {
			http.Error(w, "仅允许本地管理", 403)
			return
		}
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			return
		}
		if !auth.authorize(w, r, key) {
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/history" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(g.historyView())
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/state" {
			w.Header().Set("Content-Type", "application/json")
			w.Write(g.view(runtimeInfo{host, addr, port}))
			return
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "invalid request", 400)
			return
		}
		var e struct {
			Edit
			Platforms []string
			Platform  string
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "参数不合法", 400)
			return
		}
		e.runtime = runtimeInfo{host, addr, port}
		e.source = r.RemoteAddr
		switch r.URL.Path {
		case "/api/program":
			if _, ok := programs[e.Platform]; !ok {
				http.Error(w, "请选择有效平台", 400)
				return
			}
			if err := downloadProgram(w, e.Platform); err != nil {
				http.Error(w, "客户端更新包不可用", 503)
				return
			}
			g.recordEvent("export", eventIP(r.RemoteAddr), e.Platform, "下载纯程序更新包")
			return
		case "/api/probe":
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			result, err := g.Probe(ctx, e.From, e.ID, e.Service)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(result)
			return
		case "/api/qr":
			g.sendQR(w, e.ID, e.runtime, eventIP(r.RemoteAddr))
			return
		case "/api/config":
			data, err := g.config(e.ID, e.runtime)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(data)
		case "/api/edit":
			if e.Op == "add" && e.ID == "" {
				e.ID = "dev-" + randomSecret()[:12]
			}
			if err := g.Apply(e.Edit); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			g.recordEdit(e.Edit)
			w.WriteHeader(204)
		case "/api/profile", "/api/bundle":
			picked, valid := selectedPlatforms(e.Platforms)
			if !valid {
				http.Error(w, "请选择有效的客户端类型", 400)
				return
			}
			data, label, err := g.exportProfile(e.ID, addr, port, r.URL.Path != "/api/profile" && picked["Windows"])
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if r.URL.Path != "/api/profile" {
				record := func() { g.recordEvent("export", eventIP(r.RemoteAddr), e.ID, "导出完整客户端包") }
				if err := clientBundle(w, e.ID, label, data, picked, record); err != nil {
					http.Error(w, "多平台客户端包不可用，请检查服务端安装", 503)
				}
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			g.recordEvent("export", eventIP(r.RemoteAddr), e.ID, "仅导出配置")
			setDownloadHeader(w, e.ID, label)
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
	})
}
