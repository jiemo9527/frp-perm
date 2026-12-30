package lan

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// Only digests are retained in memory. Issuing a new code invalidates the previous one.
type ticket struct {
	digest [32]byte
	until  time.Time
}

func (g *Gate) pairToken(id string, now time.Time) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return "", errors.New("设备不可用")
	}
	if g.tickets == nil {
		g.tickets = map[string]ticket{}
	}
	token := randomSecret()
	g.tickets[id] = ticket{sha256.Sum256([]byte(token)), now.Add(2 * time.Minute)}
	return token, nil
}
func (g *Gate) redeem(token, addr string, port int) ([]byte, string, string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	sum := sha256.Sum256([]byte(token))
	now := time.Now()
	for id, t := range g.tickets {
		if !now.Before(t.until) {
			delete(g.tickets, id)
			continue
		}
		if t.digest == sum {
			delete(g.tickets, id)
			data, label, err := g.exportLocked(id, addr, port, false)
			return data, label, id, err
		}
	}
	return nil, "", "", errors.New("二维码已失效或已领取，请重新生成")
}
func (g *Gate) sendQR(w http.ResponseWriter, host, id string) {
	token, err := g.pairToken(id, time.Now())
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	data, err := qrcode.Encode("https://"+host+"/receive#"+token, qrcode.Medium, 320)
	if err != nil {
		http.Error(w, "生成二维码失败", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"Image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), "TTL": 120})
}
func (g *Gate) receive(w http.ResponseWriter, r *http.Request, addr string, port int) {
	if r.Method == "GET" && r.URL.Path == "/receive" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(receivePage))
		return
	}
	if r.Method != "POST" || r.URL.Path != "/api/redeem" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "invalid request", 400)
		return
	}
	var body struct{ Token string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&body) != nil || len(body.Token) != 64 {
		http.Error(w, "二维码格式错误", 400)
		return
	}
	data, label, id, err := g.redeem(body.Token, addr, port)
	if err != nil {
		http.Error(w, err.Error(), 410)
		return
	}
	setDownloadHeader(w, id, label)
	w.Write(data)
}

const receivePage = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>领取设备配置</title><style>body{max-width:28em;margin:12vh auto;padding:24px;font:16px/1.6 system-ui;color:#123633}button{padding:14px;background:#006858;color:white;border:none;border-radius:10px;width:100%;font-size:16px}</style><h2>领取设备配置</h2><p>仅限这台设备使用。下载后在客户端内导入 ZIP，并删除多余副本。请勿转发。</p><button id="take">下载配置 ZIP</button><p id="result" role="status"></p><script>
const token=location.hash.slice(1),b=document.getElementById('take'),out=document.getElementById('result');history.replaceState(null,'','/receive');
b.onclick=async()=>{b.disabled=true;try{const r=await fetch('/api/redeem',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Token:token})});if(!r.ok)throw Error('领取失败，请在面板重新生成二维码。');const a=document.createElement('a');a.download=decodeURIComponent(r.headers.get('Content-Disposition').split("UTF-8''")[1]);a.href=URL.createObjectURL(await r.blob());a.click();setTimeout(()=>URL.revokeObjectURL(a.href),60000);out.textContent='已请求下载，二维码已失效。'}catch(e){out.textContent=e.message}};
</script></html>`
