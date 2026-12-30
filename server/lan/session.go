package lan

import (
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Per-handler sessions, kept in memory. Never send a host-wide cookie to other apps on this router.
type adminSession struct {
	ip    string
	until time.Time
}
type sessionStore struct {
	mu     sync.Mutex
	tokens map[string]adminSession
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
		if !v.until.After(now) {
			delete(s.tokens, k)
		}
	}
	v, found := s.tokens[token]
	session := ok && found && err == nil && v.ip == ip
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
		delete(s.tokens, token)
		w.WriteHeader(204)
		return false
	}
	if len(s.tokens) >= 128 {
		http.Error(w, "会话数量已达上限", 429)
		return false
	}
	id := randomSecret()
	s.tokens[id] = adminSession{ip, now.Add(12 * time.Hour)}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"Session": id})
	return false
}
