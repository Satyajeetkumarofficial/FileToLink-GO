// Package web serves the home page, player/download pages and the ranged
// file stream endpoint.
package web

import (
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/config"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/media"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/util"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/worker"
)

const (
	slotWait     = 45 * time.Second // queue for a free stream slot before "busy"
	writeTimeout = 5 * time.Minute  // client reading nothing this long is dropped (it can resume)
)

// deadlineWriter renews the write deadline before every chunk, so a dead or frozen client
// cannot keep its slot and buffers forever.
type deadlineWriter struct {
	w    http.ResponseWriter
	rc   *http.ResponseController
	sent int64
}

func (d *deadlineWriter) Write(b []byte) (int, error) {
	_ = d.rc.SetWriteDeadline(time.Now().Add(writeTimeout))
	n, err := d.w.Write(b)
	d.sent += int64(n)
	return n, err
}

// Server is the HTTP front-end.
type Server struct {
	cfg   *config.Config
	pool  *worker.Pool
	start time.Time

	// OnFatalError is called for unexpected errors (auto-restart detection).
	OnFatalError func(err error, ctx string)

	// Report sends a visitor complaint to the admins.
	Report func(id int, name, reason string)

	// BotName returns the bot username for the home page.
	BotName func() string

	// DB backs link passwords and the admin panel.
	DB *db.DB

	// Playlist looks up a quality playlist by token.
	Playlist func(ctx context.Context, token string) []db.Quality

	// OnServed records per-file traffic.
	OnServed func(id, views, downloads int, bytes int64)

	slots chan struct{}
	ipMu  sync.Mutex
	ips   map[string]int
	http  *http.Server
}

// New builds the server.
func New(cfg *config.Config, pool *worker.Pool, started time.Time) *Server {
	return &Server{
		cfg: cfg, pool: pool, start: started,
		slots: make(chan struct{}, cfg.MaxActiveStreams),
		ips:   map[string]int{},
	}
}

// Run listens until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	s.http = &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", s.cfg.Port),
		Handler:           http.HandlerFunc(s.route),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- s.http.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return s.http.Shutdown(sctx)
	}
}

var idRe = regexp.MustCompile(`^(\d+)(?:/.*)?$`)

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	isPage := strings.TrimSuffix(r.URL.Path, "/") == "/admin"
	for _, pre := range []string{"/watch/", "/stream/", "/movi/", "/download/", "/view/"} {
		isPage = isPage || strings.HasPrefix(r.URL.Path, pre)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && isPage) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		s.home(w, r)
		return
	}
	if strings.TrimSuffix(p, "/") == "admin" {
		s.admin(w, r)
		return
	}
	switch {
	case hasPrefix(&p, "watch/"), hasPrefix(&p, "stream/"), hasPrefix(&p, "movi/"):
		s.page(w, r, p, true)
	case hasPrefix(&p, "download/"), hasPrefix(&p, "view/"):
		s.page(w, r, p, false)
	default:
		hasPrefix(&p, "dl/")
		s.download(w, r, p)
	}
}

func hasPrefix(p *string, pre string) bool {
	if strings.HasPrefix(*p, pre) {
		*p = strings.TrimPrefix(*p, pre)
		return true
	}
	return false
}

func parsePath(p string, q url.Values) (int, string, error) {
	m := idRe.FindStringSubmatch(p)
	if m == nil {
		return 0, "", errors.New("Invalid file path")
	}
	id, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, "", errors.New("Invalid file path")
	}
	return id, q.Get("hash"), nil
}

// ───────────────────────── home ─────────────────────────

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	loads := s.pool.Loads()
	ids := make([]int, 0, len(loads))
	for id := range loads {
		ids = append(ids, id)
	}
	sortInts(ids)
	var nodes []nodeData
	var active int64
	for _, id := range ids {
		l := loads[id]
		active += l
		pct := l * 25
		if pct > 100 {
			pct = 100
		}
		if pct < 6 {
			pct = 6
		}
		nodes = append(nodes, nodeData{ID: id, Active: l, Pct: pct})
	}
	up := util.WebUptime(int64(time.Since(s.start).Seconds()))
	if r.URL.Query().Get("json") == "true" {
		cl := make([]map[string]any, 0, len(nodes))
		for _, n := range nodes {
			cl = append(cl, map[string]any{"client_id": n.ID, "active_streams": n.Active})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "online", "uptime": up, "multi_client": len(nodes) > 1,
			"total_clients": len(nodes), "active_streams": active, "clients": cl,
		})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	bot := ""
	if s.BotName != nil {
		bot = s.BotName()
	}
	if err := tpls.ExecuteTemplate(w, "home.html", homeData{
		Bot: bot, Price: s.cfg.PremiumPrice, FreeLimit: s.cfg.FreeDailyLimit,
		FreeDays: s.cfg.FreeLinkDays, PremiumDays: s.cfg.PremiumLinkDays,
		Uptime: up, TotalClients: len(nodes), MultiClient: len(nodes) > 1,
		ActiveStreams: active, Clients: nodes,
	}); err != nil {
		slog.Error("render home", "err", err)
	}
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// ───────────────────────── pages ─────────────────────────

func (s *Server) page(w http.ResponseWriter, r *http.Request, p string, watch bool) {
	id, hash, err := parsePath(p, r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, release, ok := s.pool.Acquire()
	if !ok {
		http.Error(w, "No Telegram clients available", http.StatusServiceUnavailable)
		return
	}
	defer release()

	fi, err := wk.FileInfo(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base, _, _ := strings.Cut(hash, "~")
	if !media.ValidHash(s.cfg.HashSecret, fi.MediaID, base) {
		http.Error(w, "Invalid or expired link", http.StatusForbidden)
		return
	}
	hash, ok = s.unlock(w, r, id, base)
	if !ok {
		return
	}
	if s.OnServed != nil && r.Method == http.MethodGet {
		go s.OnServed(id, 1, 0, 0)
	}
	_, data := s.buildPage(fi, id, hash)
	if r.Method == http.MethodPost && r.URL.Query().Has("report") {
		// one report per visitor and file every 10 minutes
		if s.Report != nil && !blocked("report:"+s.ip(r)+":"+strconv.Itoa(id), false) {
			for range 10 {
				blocked("report:"+s.ip(r)+":"+strconv.Itoa(id), true)
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			reason := []rune(strings.TrimSpace(r.PostFormValue("reason") + " - " + r.PostFormValue("note")))
			if len(reason) > 250 {
				reason = reason[:250]
			}
			go s.Report(id, data.FileName, strings.TrimSuffix(string(reason), " -"))
		}
		q := r.URL.Query()
		q.Del("report")
		q.Set("reported", "1")
		http.Redirect(w, r, r.URL.EscapedPath()+"?"+strings.Replace(q.Encode(), "hash="+url.QueryEscape(hash), "hash="+url.QueryEscape(base), 1), http.StatusSeeOther)
		return
	}
	if pl := r.URL.Query().Get("pl"); pl != "" && s.Playlist != nil {
		items := s.Playlist(r.Context(), pl)
		for _, it := range items {
			if it.Msg == id { // only show a playlist that contains this file
				data.PL, data.Msg = pl, id
				list := items
				if items[0].List {
					fileList(&data, items, id, pl)
					list = nil
				} else if items[0].Ep {
					list = series(&data, items, id, pl)
				}
				for _, q := range list {
					if q.Msg == id {
						q.Down = data.FileURL // carries the unlock key
					} else if s.DB != nil {
						if pass, err := s.DB.FilePass(r.Context(), q.Msg); err != nil || pass != "" {
							continue
						}
					}
					data.Qualities = append(data.Qualities, q)
				}
				break
			}
		}
	}
	tmpl := "dl.html"
	if watch && (data.IsVideo || data.IsAudio) {
		tmpl = "movi.html"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tpls.ExecuteTemplate(w, tmpl, data); err != nil {
		slog.Error("render page", "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, worker.ErrNotFound):
		http.Error(w, "File not found", http.StatusNotFound)
	case errors.Is(err, context.Canceled), r.Context().Err() != nil:
		w.WriteHeader(499)
	default:
		slog.Error("unhandled error", "path", r.URL.Path, "err", err)
		if s.OnFatalError != nil {
			go s.OnFatalError(err, "route_handler")
		}
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

// ───────────────────────── download / stream ─────────────────────────

func parseRange(h string, size int64) (int64, int64, error) {
	if h == "" {
		return 0, size - 1, nil
	}
	if !strings.HasPrefix(h, "bytes=") {
		return 0, 0, errors.New("invalid range")
	}
	v, _, _ := strings.Cut(h[6:], ",")
	v = strings.TrimSpace(v)
	a, b, found := strings.Cut(v, "-")
	if !found {
		return 0, 0, errors.New("invalid range")
	}
	var start, end int64
	var err error
	if a == "" {
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, errors.New("invalid suffix")
		}
		start, end = max(size-n, 0), size-1
	} else {
		if start, err = strconv.ParseInt(a, 10, 64); err != nil {
			return 0, 0, err
		}
		end = size - 1
		if b != "" {
			if end, err = strconv.ParseInt(b, 10, 64); err != nil {
				return 0, 0, err
			}
		}
	}
	if start < 0 || start >= size || end < start {
		return 0, 0, errors.New("not satisfiable")
	}
	return start, min(end, size-1), nil
}

var onRailway = os.Getenv("RAILWAY_ENVIRONMENT") != ""

func clientIP(r *http.Request) string {
	// Railway's edge overwrites X-Real-IP with the client address; the last X-Forwarded-For
	// entry there can be a proxy, which would make unrelated users share one per-IP limit.
	if ip := r.Header.Get("X-Real-IP"); onRailway && ip != "" {
		return ip
	}
	// PaaS routers append the real client IP as the LAST X-Forwarded-For entry.
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, p string) {
	id, hash, err := parsePath(p, r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	isHead := r.Method == http.MethodHead
	ip := clientIP(r)
	if !s.cfg.TrustProxy {
		if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			ip = h
		}
	}

	if !isHead {
		s.ipMu.Lock()
		over := s.ips[ip] >= s.cfg.MaxStreamsPerIP
		if !over {
			s.ips[ip]++
		}
		s.ipMu.Unlock()
		if over {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Too many parallel connections from your IP", http.StatusTooManyRequests)
			return
		}
		defer func() {
			s.ipMu.Lock()
			if s.ips[ip]--; s.ips[ip] <= 0 {
				delete(s.ips, ip)
			}
			s.ipMu.Unlock()
		}()

		wait := time.NewTimer(slotWait)
		defer wait.Stop()
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-r.Context().Done():
			return
		case <-wait.C:
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Server busy, retry shortly", http.StatusServiceUnavailable)
			return
		}
	}

	wk, release, ok := s.pool.Acquire()
	if !ok {
		http.Error(w, "No Telegram clients available", http.StatusServiceUnavailable)
		return
	}
	defer release()

	fi, err := wk.FileInfo(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base, key, _ := strings.Cut(hash, "~")
	if !media.ValidHash(s.cfg.HashSecret, fi.MediaID, base) {
		http.Error(w, "Invalid or expired link", http.StatusForbidden)
		return
	}
	if s.DB != nil {
		pass, err := s.DB.FilePass(r.Context(), id)
		if err != nil {
			http.Error(w, "Please retry", http.StatusServiceUnavailable)
			return
		}
		if pass != "" && !s.opened(r, id, pass, key) {
			// locked: send the visitor to the password page
			http.Redirect(w, r, s.cfg.URL+"watch/"+strconv.Itoa(id)+"?hash="+url.QueryEscape(base), http.StatusSeeOther)
			return
		}
	}
	if fi.Size <= 0 {
		http.Error(w, "Empty file", http.StatusNotFound)
		return
	}

	// Strong validator: lets Chrome & co. resume an interrupted download (they refuse to
	// without an ETag / Last-Modified) and honour If-Range.
	etag := fmt.Sprintf(`"%v-%d"`, fi.MediaID, fi.Size)
	rangeHdr := r.Header.Get("Range")
	if ir := r.Header.Get("If-Range"); ir != "" && ir != etag {
		rangeHdr = "" // file changed (or unknown validator): send it whole, as RFC 9110 says
	}
	from, until, err := parseRange(rangeHdr, fi.Size)
	if err != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", fi.Size))
		w.Header().Set("Accept-Ranges", "bytes")
		http.Error(w, "416: Range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return
	}

	name, mt := fi.Name, fi.Mime
	if name == "" {
		name = "file_" + hash
	}
	if mt == "" {
		mt = media.GuessType(name)
	}
	clean := strings.ReplaceAll(name, `"`, "_")
	disp := `attachment; filename="` + clean + `"`
	if !isASCII(clean) {
		disp = "attachment; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(clean), "+", "%20")
	}

	h := w.Header()
	h.Set("Content-Type", mt)
	h.Set("Content-Length", strconv.FormatInt(until-from+1, 10))
	h.Set("Content-Disposition", disp)
	h.Set("Accept-Ranges", "bytes")
	h.Set("ETag", etag)
	h.Set("Cache-Control", "no-store")
	status := http.StatusOK
	if rangeHdr != "" {
		status = http.StatusPartialContent
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, until, fi.Size))
	}
	if isHead {
		w.WriteHeader(status)
		return
	}

	slog.Info("stream start", "worker", wk.ID, "msg", id, "dc", fi.DCID, "size", fi.Size, "from", from, "to", until, "ip", ip)
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	started := false
	begin := func() error {
		started = true
		w.WriteHeader(status)
		flush() // headers hit the wire now => browser starts the download immediately
		return nil
	}
	rc := http.NewResponseController(w)
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }() // keep-alive reuses the connection
	out := &deadlineWriter{w: w, rc: rc}
	t0 := time.Now()
	err = s.pool.Stream(r.Context(), wk, fi, from, until, out, flush, begin)
	if s.OnServed != nil {
		downloads := 0
		if from == 0 {
			downloads = 1
		}
		go s.OnServed(id, 0, downloads, out.sent)
	}
	slog.Info("stream end", "msg", id, "from", from, "sent", out.sent, "want", until-from+1, "sec", int(time.Since(t0).Seconds()), "ip", ip)
	switch {
	case err == nil:
	case errors.Is(err, context.Canceled) || r.Context().Err() != nil:
		slog.Info("stream cancelled by client", "msg", id)
	case !started:
		// Nothing sent yet: reply with a real error instead of a hung tab.
		slog.Error("stream failed before first byte", "msg", id, "err", err)
		for _, k := range []string{"Content-Length", "Content-Disposition", "Content-Range", "Content-Type", "ETag"} {
			h.Del(k)
		}
		http.Error(w, "Telegram fetch failed, please retry", http.StatusBadGateway)
		if s.OnFatalError != nil {
			go s.OnFatalError(err, "stream")
		}
	default:
		slog.Warn("stream aborted mid-way", "worker", wk.ID, "err", err)
		if conn, _, herr := http.NewResponseController(w).Hijack(); herr == nil {
			_ = conn.Close()
		}
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
