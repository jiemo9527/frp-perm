package lan

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"strings"
)

// Only parsed values reach the exported file. Never append user-supplied TOML or templates.
type ClientOptions struct {
	Host    string
	Port    int
	Exit    bool
	Level   string
	Timeout int
}

func (c ClientOptions) text() string {
	return fmt.Sprintf(`serverAddr = %q
serverPort = %d
loginFailExit = %t
log.level = %q
transport.dialServerTimeout = %d
`, c.Host, c.Port, c.Exit, c.Level, c.Timeout)
}
func parseClient(text string) (ClientOptions, error) {
	var c ClientOptions
	var root map[string]any
	if err := toml.Unmarshal([]byte(text), &root); err != nil {
		return c, errors.New("TOML 格式错误，请检查引号、重复项和等号")
	}
	if len(root) != 5 {
		return c, errors.New("只允许修改编辑区内的五项配置，不可增加或删除字段")
	}
	log, _ := root["log"].(map[string]any)
	tr, _ := root["transport"].(map[string]any)
	if len(log) != 1 || len(tr) != 1 {
		return c, errors.New("日志或连接参数不合法，不可覆盖受管配置")
	}
	c.Host, _ = root["serverAddr"].(string)
	p, _ := root["serverPort"].(int64)
	timeout, _ := tr["dialServerTimeout"].(int64)
	if !validEndpoint(c.Host) || p < 1 || p > 65535 {
		return c, errors.New("serverAddr 需为域名或 IP，serverPort 为 1–65535 的整数")
	}
	c.Port = int(p)
	var ok bool
	c.Exit, ok = root["loginFailExit"].(bool)
	if !ok {
		return c, errors.New("loginFailExit 只能是 true 或 false")
	}
	c.Level, _ = log["level"].(string)
	switch c.Level {
	case "trace", "debug", "info", "warn", "error":
	default:
		return c, errors.New("log.level 可选 trace、debug、info、warn、error")
	}
	if timeout < 1 || timeout > 300 {
		return c, errors.New("transport.dialServerTimeout 需为 1–300 秒的整数")
	}
	c.Timeout = int(timeout)
	return c, nil
}
func (st State) options(d Device, rt runtimeInfo) ClientOptions {
	host, port := rt.DefaultHost, rt.DefaultPort
	if !d.LAN && st.Endpoint != "" {
		host, port = st.Endpoint, st.EndpointPort
	}
	if d.Custom != nil {
		return *d.Custom
	}
	return ClientOptions{host, port, true, "info", 10}
}

// managed holds identity only. Tunnels are pushed after login, see delivery.
func (st State) managed(id string, redact bool) string {
	d := st.Devices[id]
	mask := func(v string) string {
		if redact {
			return "<自动填入>"
		}
		return v
	}
	var t strings.Builder
	fmt.Fprintf(&t, `user = %q
auth.token = %q
metadatas.managed = "1"
transport.tls.enable = true
transport.tls.certFile = "client.crt"
transport.tls.keyFile = "client.key"
transport.tls.trustedCaFile = "ca.crt"
transport.tls.serverName = "hub.frp.internal"
`, id, mask(d.Token))
	return t.String()
}

type clientDocument struct{ Text, Managed, Revision, Defaults string }

func (st State) document(id string, rt runtimeInfo) clientDocument {
	d := st.Devices[id]
	text := st.options(d, rt).text()
	modified := d.Custom != nil
	d.Custom = nil
	defaults := st.options(d, rt).text()
	managed := st.managed(id, true)
	return clientDocument{text, managed, fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%t|%t|%s|%s|%s", d.Cert, d.LAN, modified, defaults, text, managed)))), defaults}
}
func (g *Gate) config(id string, rt runtimeInfo) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return nil, errors.New("未知或已停用的设备")
	}
	return json.Marshal(g.st.document(id, rt))
}
