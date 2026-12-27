package web

import (
	"crypto/subtle"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/media"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/util"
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

// opened reports whether the browser cookie or a fresh link token unlocks the file.
func (s *Server) opened(r *http.Request, id int, pass, key string) bool {
	want := media.PassKey(s.cfg.HashSecret, id, pass)
	if c, err := r.Cookie("pk" + strconv.Itoa(id)); err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) == 1 {
		return true
	}
	return key != "" && media.ValidHash(s.cfg.HashSecret+"|"+pass, int64(id), key)
}

// unlock returns the hash to build page links with, and whether to show the page.
// Pages open only with the cookie, so sharing the address does not skip the password.
func (s *Server) unlock(w http.ResponseWriter, r *http.Request, id int, base string) (string, bool) {
	if s.DB == nil {
		return base, true
	}
	pass, err := s.DB.FilePass(r.Context(), id)
	if err != nil {
		slog.Error("password lookup", "err", err)
		http.Error(w, "Please retry", http.StatusServiceUnavailable)
		return "", false
	}
	if pass == "" {
		return base, true
	}
	if (r.Method != http.MethodPost || r.URL.Query().Has("report")) && s.opened(r, id, pass, "") {
		return base + "~" + media.ExpiringHash(s.cfg.HashSecret+"|"+pass, int64(id), time.Now().Add(6*time.Hour)), true
	}
	msg := ""
	if r.Method == http.MethodPost {
		ip := s.ip(r)
		if blocked(ip, false) {
			http.Error(w, "Too many attempts, try later", http.StatusTooManyRequests)
			return "", false
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if media.PassHash(s.cfg.HashSecret, r.PostFormValue("pw")) == pass {
			http.SetCookie(w, &http.Cookie{Name: "pk" + strconv.Itoa(id), Value: media.PassKey(s.cfg.HashSecret, id, pass),
				Path: "/", MaxAge: 21600, HttpOnly: true, SameSite: http.SameSiteLaxMode,
				Secure: strings.HasPrefix(s.cfg.URL, "https://")})
			q := r.URL.Query()
			q.Set("hash", base)
			http.Redirect(w, r, r.URL.EscapedPath()+"?"+q.Encode(), http.StatusSeeOther)
			return "", false
		}
		blocked(ip, true)
		msg = "Wrong password"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = lockTpl.Execute(w, msg)
	return "", false
}

const css = `<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;font-family:system-ui,sans-serif;background:radial-gradient(circle at top,#232657,#0b0c16 60%);color:#eef;padding:20px}
.card{max-width:380px;margin:12vh auto;padding:28px;border-radius:20px;background:rgba(255,255,255,.07);border:1px solid rgba(255,255,255,.12);text-align:center}
.ic{font-size:40px}input{width:100%;padding:13px;margin:8px 0;border-radius:12px;border:1px solid #444a7a;background:#12142a;color:#fff;font-size:16px}
button{width:100%;padding:13px;border:0;border-radius:12px;background:linear-gradient(90deg,#646cff,#a45cff);color:#fff;font-weight:700;font-size:15px}
.err{color:#ff8b8b}.wrap{max-width:760px;margin:auto}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(140px,1fr));gap:12px}
.box{padding:16px;border-radius:16px;background:rgba(255,255,255,.07);border:1px solid rgba(255,255,255,.1);margin-bottom:12px}
.box b{display:block;font-size:24px}.box span{opacity:.65;font-size:13px}.row{padding:10px 0;border-top:1px solid rgba(255,255,255,.1);overflow-wrap:anywhere}</style>`

var lockTpl = template.Must(template.New("l").Parse(`<!doctype html>` + css + `<title>Locked</title>
<div class="card"><div class="ic">🔒</div><h2>Password required</h2>{{if .}}<p class="err">{{.}}</p>{{end}}
<form method="post"><input type="password" name="pw" placeholder="File password" required autofocus><button>Unlock</button></form></div>`))

var loginTpl = template.Must(template.New("g").Parse(`<!doctype html>` + css + `<title>Admin login</title>
<div class="card"><div class="ic">🛡️</div><h2>Admin panel</h2>{{if .}}<p class="err">{{.}}</p>{{end}}
<form method="post"><input type="password" name="pw" placeholder="Admin password" required autofocus><button>Login</button></form></div>`))

var adminTpl = template.Must(template.New("a").Parse(`<!doctype html>` + css + `<title>Admin</title><style>
.wrap{padding-bottom:30px}.top{display:flex;justify-content:space-between;align-items:center;margin-bottom:16px}
.top h2{margin:0;font-size:20px}.out{color:#fff;text-decoration:none;padding:8px 14px;border-radius:999px;border:1px solid rgba(255,255,255,.2);font-size:13px}
.stats{display:grid;grid-template-columns:repeat(auto-fit,minmax(105px,1fr));gap:10px;margin-bottom:12px}
.stats .box{margin:0;text-align:center;padding:14px 8px}.stats b{font-size:20px}h3{margin:0 0 10px;font-size:16px}
.chart{display:flex;align-items:flex-end;gap:5px;height:150px;margin-top:12px}
.col{flex:1;height:100%;display:flex;flex-direction:column;justify-content:flex-end;text-align:center}
.col i{display:block;min-height:3px;border-radius:6px 6px 0 0;background:linear-gradient(#a45cff,#646cff)}.col small{font-size:10px;opacity:.6}
.tag{display:inline-block;padding:3px 9px;margin:4px 4px 0 0;border-radius:999px;font-size:11px;background:rgba(255,255,255,.12)}
.gold{background:#8a6d1a}.red{background:#8f2f3f}.btns{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-top:10px}
.btns button,.mini{font-size:13px;padding:10px}button.gold{background:#b8891b}button.red{background:#c0394f}button.gray{background:#3a3f66}
.search{display:flex;gap:8px}.search input{margin:0}.search button{width:auto}.ok{border-color:#4ade80}
</style><div class="wrap">
<div class="top"><h2>🛡️ ProXBotz Admin</h2><a class="out" href="/admin?logout">Logout</a></div>
{{if .Msg}}<div class="box ok">✅ {{.Msg}}</div>{{end}}
<div class="stats">
<div class="box">👥<b>{{.Users}}</b><span>Users</span></div><div class="box">🚫<b>{{.BanCount}}</b><span>Banned</span></div>
<div class="box">📡<b>{{.Live}}</b><span>Live streams</span></div><div class="box">📁<b>{{.T.Files}}</b><span>Files</span></div>
<div class="box">👁<b>{{.T.Views}}</b><span>Views</span></div><div class="box">⬇️<b>{{.T.Downloads}}</b><span>Downloads</span></div></div>
<div class="box"><h3>📊 Bandwidth</h3><span>This month: {{.Month}} · All time: {{.Sent}}</span>
<div class="chart">{{range .Bars}}<div class="col" title="{{.Date}}: {{.Size}}"><i style="height:{{.Pct}}%"></i><small>{{slice .Date 8}}</small></div>{{else}}<span>No data yet</span>{{end}}</div></div>
<div class="box"><h3>🔎 Users</h3><form class="search" method="get"><input name="q" value="{{.Q}}" placeholder="User ID or name"><button>Search</button></form>
{{range .Found}}<div class="row"><strong>{{.Name}}</strong> · {{.ID}}<br>{{if .Premium}}<span class="tag gold">💎 Premium</span>{{else}}<span class="tag">Free</span>{{end}}{{if .Banned}}<span class="tag red">Banned</span>{{end}}
<form method="post" action="/admin?q={{$.Q}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><div class="btns">
<button class="gold" name="action" value="premium">+30d Premium</button><button class="gray" name="action" value="nopremium" onclick="return confirm('Remove Premium?')">Remove Premium</button>
<button class="red" name="action" value="ban" onclick="return confirm('Ban this user?')">Ban</button><button class="gray" name="action" value="unban">Unban</button></div></form></div>{{end}}</div>
<div class="box"><h3>🔥 Top files</h3>{{range .Top}}<div class="row">{{.Name}}<br><span class="tag">⬇ {{.Downloads}}</span><span class="tag">👁 {{.Views}}</span></div>{{else}}<span>No data yet</span>{{end}}</div>
<div class="box"><h3>🚫 Banned users</h3>{{range .Bans}}<div class="row"><strong>{{.Name}}</strong> · {{.ID}}<br><span>{{.Reason}}</span><form method="post" action="/admin"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}"><button class="gray mini" name="action" value="unban">Unban</button></form></div>{{else}}<span>None</span>{{end}}</div></div>`))

// adminToken is a signed, expiring login cookie value.
func (s *Server) adminToken(exp string) string {
	return exp + "." + media.PassHash(s.cfg.HashSecret, "admin|"+s.cfg.AdminPassword+"|"+exp)
}

func (s *Server) admin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if s.cfg.AdminPassword == "" || s.DB == nil {
		_ = loginTpl.Execute(w, "ADMIN_PASSWORD is not set on the server")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.Method == http.MethodPost && r.PostFormValue("action") == "" {
		ip := s.ip(r)
		if blocked(ip, false) {
			http.Error(w, "Too many attempts, try later", http.StatusTooManyRequests)
			return
		}
		if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(r.PostFormValue("pw"))), []byte(s.cfg.AdminPassword)) != 1 {
			blocked(ip, true)
			_ = loginTpl.Execute(w, "Wrong password")
			return
		}
		exp := strconv.FormatInt(time.Now().Add(12*time.Hour).Unix(), 10)
		http.SetCookie(w, &http.Cookie{Name: "adm", Value: s.adminToken(exp), Path: "/", MaxAge: 43200,
			HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.cfg.URL, "https://")})
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	ok, csrf, msg := false, "", ""
	if r.URL.Query().Has("logout") {
		http.SetCookie(w, &http.Cookie{Name: "adm", Path: "/", MaxAge: -1})
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if c, err := r.Cookie("adm"); err == nil {
		exp, _, _ := strings.Cut(c.Value, ".")
		until, _ := strconv.ParseInt(exp, 10, 64)
		ok = time.Now().Unix() < until && subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.adminToken(exp))) == 1
		csrf = media.PassHash(s.cfg.HashSecret, "csrf|"+c.Value)
	}
	if !ok {
		_ = loginTpl.Execute(w, "")
		return
	}
	if r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(csrf)) != 1 {
			http.Error(w, "Session expired, reload the page", http.StatusForbidden)
			return
		}
		// redirect so that a refresh cannot repeat the action
		v := url.Values{"msg": {s.adminAction(r)}, "q": {r.URL.Query().Get("q")}}
		http.Redirect(w, r, "/admin?"+v.Encode(), http.StatusSeeOther)
		return
	}
	msg = r.URL.Query().Get("msg")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	type bar struct {
		Date, Size string
		Pct        int64
	}
	days := s.DB.Bandwidth(r.Context())
	var peak, monthBytes int64 = 1, 0
	month := time.Now().UTC().Format("2006-01")
	for _, d := range days {
		peak = max(peak, d.Bytes)
		if strings.HasPrefix(d.Date, month) {
			monthBytes += d.Bytes
		}
	}
	var bars []bar
	for _, d := range days[max(0, len(days)-14):] {
		bars = append(bars, bar{d.Date, util.HumanBytes(d.Bytes), d.Bytes * 100 / peak})
	}
	var live int64
	for _, n := range s.pool.Loads() {
		live += int64(n)
	}
	ctx := r.Context()
	t := s.DB.Totals(ctx, 0)
	err := adminTpl.Execute(w, struct {
		Users    int64
		BanCount int
		Live     int64
		T        db.Totals
		Sent     string
		Top      []db.File
		Bans     []db.Ban
		Q, CSRF  string
		Msg      string
		Month    string
		Found    []foundUser
		Bars     []bar
	}{s.DB.TotalUsers(ctx), s.DB.TotalBanned(ctx), live, t, util.HumanBytes(t.Bytes), s.DB.TopFiles(ctx), s.DB.Banned(ctx, 50),
		q, csrf, msg, util.HumanBytes(monthBytes), s.found(ctx, q), bars})
	if err != nil {
		slog.Error("admin page", "err", err)
	}
}
