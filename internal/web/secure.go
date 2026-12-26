package web

import (
	"crypto/subtle"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/media"
)

var (
	failMu sync.Mutex
	fails  = map[string][]time.Time{}
)

func (s *Server) ip(r *http.Request) string {
	if s.cfg.TrustProxy {
		return clientIP(r)
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// blocked reports 10 or more wrong passwords in 10 minutes; add records one more.
func blocked(ip string, add bool) bool {
	failMu.Lock()
	defer failMu.Unlock()
	var recent []time.Time
	for _, t := range fails[ip] {
		if time.Since(t) < 10*time.Minute {
			recent = append(recent, t)
		}
	}
	if add {
		recent = append(recent, time.Now())
	}
	if len(recent) == 0 {
		delete(fails, ip)
		return false
	}
	fails[ip] = recent
	return len(recent) >= 10
}

// unlock returns true when the request may see the page of file id.
func (s *Server) unlock(w http.ResponseWriter, r *http.Request, id int, hash, key string) bool {
	if s.DB == nil {
		return true
	}
	pass, err := s.DB.FilePass(r.Context(), id)
	if err != nil {
		slog.Error("password lookup", "err", err)
		http.Error(w, "Please retry", http.StatusServiceUnavailable)
		return false
	}
	if pass == "" {
		return true
	}
	want := media.PassKey(s.cfg.HashSecret, id, pass)
	if subtle.ConstantTimeCompare([]byte(key), []byte(want)) == 1 {
		return true
	}
	msg := ""
	if r.Method == http.MethodPost {
		ip := s.ip(r)
		if blocked(ip, false) {
			http.Error(w, "Too many attempts, try later", http.StatusTooManyRequests)
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if media.PassHash(s.cfg.HashSecret, r.PostFormValue("pw")) == pass {
			q := r.URL.Query()
			q.Set("hash", hash+"~"+want)
			// relative redirect to the same file page
			last := r.URL.EscapedPath()[strings.LastIndex(r.URL.EscapedPath(), "/")+1:]
			http.Redirect(w, r, (&url.URL{Path: last, RawQuery: q.Encode()}).String(), http.StatusSeeOther)
			return false
		}
		blocked(ip, true)
		msg = "Wrong password"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = lockTpl.Execute(w, msg)
	return false
}

var lockTpl = template.Must(template.New("l").Parse(`<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><title>Locked</title>
<body style="font-family:sans-serif;text-align:center;padding:40px 16px;background:#111;color:#eee">
<h2>🔒 Password required</h2><p>{{.}}</p><form method="post"><input type="password" name="pw" required style="padding:10px"> <button style="padding:10px 18px">Open</button></form>`))

var adminTpl = template.Must(template.New("a").Parse(`<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><title>Admin</title>
<body style="font-family:sans-serif;padding:16px;background:#111;color:#eee">
<h2>Admin · ProXBotz</h2>
<p>Users: {{.Users}} · Banned: {{.BanCount}} · Live streams: {{.Live}}</p>
<p>Files: {{.T.Files}} · Views: {{.T.Views}} · Downloads: {{.T.Downloads}} · Bytes sent: {{.T.Bytes}}</p>
<h3>Top files</h3><ol>{{range .Top}}<li>{{.Name}} ({{.Downloads}} downloads)</li>{{end}}</ol>
<h3>Banned users</h3><ul>{{range .Bans}}<li>{{.ID}} {{.Name}}: {{.Reason}}</li>{{end}}</ul>`))

func (s *Server) admin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AdminPassword == "" || s.DB == nil {
		http.NotFound(w, r)
		return
	}
	ip := s.ip(r)
	if blocked(ip, false) {
		http.Error(w, "Too many attempts, try later", http.StatusTooManyRequests)
		return
	}
	user, pw, ok := r.BasicAuth()
	if !ok || user != "admin" || subtle.ConstantTimeCompare([]byte(pw), []byte(s.cfg.AdminPassword)) != 1 {
		if ok {
			blocked(ip, true)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="admin"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var live int64
	for _, n := range s.pool.Loads() {
		live += int64(n)
	}
	ctx := r.Context()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	err := adminTpl.Execute(w, struct {
		Users    int64
		BanCount int
		Live     int64
		T        db.Totals
		Top      []db.File
		Bans     []db.Ban
	}{s.DB.TotalUsers(ctx), s.DB.TotalBanned(ctx), live, s.DB.Totals(ctx, 0), s.DB.TopFiles(ctx), s.DB.Banned(ctx, 50)})
	if err != nil {
		slog.Error("admin page", "err", err)
	}
}
