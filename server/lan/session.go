package lan

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Persist only keyed token digests. Never send a host-wide cookie to other router apps.
const sessionTTL = 72 * time.Hour

type adminSession struct {
	IP    string
	Until time.Time
}
type sessionStore struct {
	mu     sync.Mutex
	tokens map[string]adminSession
	path   string
}

func sessionID(key, token string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("frp-perm/session/v1:" + token))
	return hex.EncodeToString(mac.Sum(nil))
}
func newSessionStore(dir string) *sessionStore {
	s := &sessionStore{path: filepath.Join(dir, "admin-sessions.json"), tokens: make(map[string]adminSession)}
	var records map[string]adminSession
	if b, err := os.ReadFile(s.path); err == nil && json.Unmarshal(b, &records) == nil && len(records) <= 128 {
		now := time.Now()
		for k, v := range records {
			if v.Until.After(now) && !v.Until.After(now.Add(sessionTTL)) {
				s.tokens[k] = v
			}
		}
	}
	return s
}
func (s *sessionStore) save() error {
	b, err := json.Marshal(s.tokens)
	if err != nil {
		return err
	}
	return atomicSave(s.path, b)
}

func (s *sessionStore) authorize(w http.ResponseWriter, r *http.Request, key string) bool {
	h := r.Header.Get("Authorization")
	full := len(key) == 64 && subtle.ConstantTimeCompare([]byte(h), []byte("Bearer "+key)) == 1
	token, ok := strings.CutPrefix(h, "Bearer ")
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.tokens {
		if !v.Until.After(now) {
			delete(s.tokens, k)
		}
	}
	digest := sessionID(key, token)
	v, found := s.tokens[digest]
	session := ok && found && err == nil && v.IP == ip
	login := r.URL.Path == "/api/login"
	logout := r.URL.Path == "/api/logout"
	if !full && (!session || login) {
		http.Error(w, "请重新登录或检查管理密钥", 401)
		return false
	}
	if !login && !logout {
		return true
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || err != nil {
		http.Error(w, "invalid request", 400)
		return false
	}
	if logout {
		if found {
			delete(s.tokens, digest)
			if s.save() != nil {
				http.Error(w, "会话撤销未持久化", 503)
				return false
			}
		}
		appendEvent(filepath.Dir(s.path), event{Kind: "logout", Source: ip})
		w.WriteHeader(204)
		return false
	}
	if len(s.tokens) >= 128 {
		http.Error(w, "会话数量已达上限", 429)
		return false
	}
	id := randomSecret()
	hash := sessionID(key, id)
	until := now.Add(sessionTTL)
	s.tokens[hash] = adminSession{ip, until}
	if s.save() != nil {
		delete(s.tokens, hash)
		http.Error(w, "无法保存会话，请检查数据目录", 503)
		return false
	}
	appendEvent(filepath.Dir(s.path), event{Kind: "login", Source: ip})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"Session": id, "Expires": until.UnixMilli()})
	return false
}
