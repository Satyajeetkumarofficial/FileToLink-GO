package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

var qualities = []string{"144p", "240p", "360p", "480p", "720p", "1080p", "4K"}

var qualityRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(144p|240p|360p|480p|720p|1080p|2160p|4k|fhd)(?:[^a-z0-9]|$)`)

const playlistTTL = 30 * time.Minute

type playlist struct {
	items   map[string]db.Quality
	pending map[int]db.Quality // files waiting for the user to pick a quality
	started time.Time
	batch   bool
}

var (
	plMu      sync.Mutex
	playlists = map[int64]*playlist{}
)

func detectQuality(name string) string {
	m := qualityRe.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	switch q := strings.ToLower(m[1]); q {
	case "2160p", "4k":
		return "4K"
	case "fhd":
		return "1080p"
	default:
		return q
	}
}

// session returns the user's live playlist; the caller holds plMu.
func session(user int64) *playlist {
	p := playlists[user]
	if p == nil {
		p = restore(user)
	}
	if p != nil && time.Since(p.started) > playlistTTL {
		delete(playlists, user)
		return nil
	}
	return p
}

func (b *Bot) cmdAddQuality(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	if !b.DB.Enabled() {
		b.reply(ctx, user, replyTo, "❌ Playlist needs DATABASE_URI.")
		return
	}
	plMu.Lock()
	playlists[user.ID] = &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: time.Now()}
	plMu.Unlock()
	b.reply(ctx, user, replyTo, "🎞 Send all quality files of <b>one video</b>, then /done. /cancel to stop.")
}

func (b *Bot) cmdBatch(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	if !b.DB.Enabled() {
		b.reply(ctx, user, replyTo, "❌ Batch needs DATABASE_URI.")
		return
	}
	plMu.Lock()
	playlists[user.ID] = &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: time.Now(), batch: true}
	plMu.Unlock()
	b.reply(ctx, user, replyTo, "📚 Send the episodes (max 50), wait for each to show Added, then /done. They are ordered by file name.")
}

// forgetPending removes a revoked file from a playlist that is being built.
func forgetPending(user int64, id int) {
	defer persist(user)
	plMu.Lock()
	defer plMu.Unlock()
	if p := session(user); p != nil {
		delete(p.pending, id)
		for k, it := range p.items {
			if it.Msg == id {
				delete(p.items, k)
			}
		}
	}
}

func (b *Bot) cmdCancel(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	plMu.Lock()
	delete(playlists, user.ID)
	plMu.Unlock()
	b.reply(ctx, user, replyTo, "✖ Playlist cancelled.")
}

// addToPlaylist takes over the status message when the user is building a playlist.
func (b *Bot) addToPlaylist(ctx context.Context, user usr, statusID int, name string, item db.Quality) bool {
	defer persist(user.ID)
	item.Q = detectQuality(name)
	plMu.Lock()
	p := session(user.ID)
	if p == nil {
		plMu.Unlock()
		return false
	}
	item.Name = name
	if p.batch {
		if len(p.items) >= 50 {
			plMu.Unlock()
			return false // over the limit: send a normal link
		}
		item.Ep, item.Q = true, "EP"
		p.items[fmt.Sprintf("%s|%010d", strings.ToLower(name), item.Msg)] = item
		count := len(p.items)
		plMu.Unlock()
		_ = b.edit(ctx, user.peer(), statusID, fmt.Sprintf("✅ Added (%d). Send more or /done.", count), deleteKB(item.Msg, user.ID))
		return true
	}
	if item.Q != "" {
		p.items[item.Q] = item
	} else {
		p.pending[item.Msg] = item
	}
	plMu.Unlock()

	if item.Q != "" {
		_ = b.edit(ctx, user.peer(), statusID, "✅ Added <b>"+item.Q+"</b>. Send more or /done.", deleteKB(item.Msg, user.ID))
		return true
	}
	btn := func(q string) tg.KeyboardButtonClass {
		return markup.Callback(q, []byte(fmt.Sprintf("pq_%d_%s", item.Msg, q)))
	}
	kb := markup.InlineKeyboard(
		markup.Row(btn("144p"), btn("240p"), btn("360p"), btn("480p")),
		markup.Row(btn("720p"), btn("1080p"), btn("4K")),
	)
	_ = b.edit(ctx, user.peer(), statusID, "❓ Which quality is <i>"+html.EscapeString(name)+"</i>?", kb)
	return true
}

func (b *Bot) cbQuality(ctx context.Context, q *tg.UpdateBotCallbackQuery, user usr, data string) {
	defer persist(user.ID)
	parts := strings.Split(data, "_")
	if len(parts) != 3 {
		return
	}
	id, err := strconv.Atoi(parts[1])
	if err != nil {
		return
	}
	plMu.Lock()
	var item db.Quality
	ok := false
	if p := session(user.ID); p != nil {
		if item, ok = p.pending[id]; ok {
			delete(p.pending, id)
			item.Q = parts[2]
			p.items[item.Q] = item
		}
	}
	plMu.Unlock()
	if !ok {
		b.answer(ctx, q, "Session expired. Use /addquality again.", true)
		return
	}
	b.answer(ctx, q, "Added "+item.Q, false)
	_ = b.edit(ctx, user.peer(), q.MsgID, "✅ Added <b>"+html.EscapeString(item.Q)+"</b>. Send more or /done.", deleteKB(id, user.ID))
}

func (b *Bot) cmdDone(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	plMu.Lock()
	if inflight[user.ID] > 0 {
		plMu.Unlock()
		b.reply(ctx, user, replyTo, "⏳ Files are still processing. Send /done again shortly.")
		return
	}
	p := session(user.ID)
	var items []db.Quality
	waiting := 0
	if p != nil {
		waiting = len(p.pending)
		keys := qualities
		if p.batch {
			keys = slices.Sorted(maps.Keys(p.items))
		}
		for _, q := range keys {
			if it, ok := p.items[q]; ok {
				if it.Ep {
					it.Q = fmt.Sprintf("EP %d", len(items)+1)
				}
				items = append(items, it)
			}
		}
		if waiting == 0 && len(items) > 0 {
			delete(playlists, user.ID)
		}
	}
	plMu.Unlock()
	if waiting > 0 {
		b.reply(ctx, user, replyTo, "❓ First pick the quality for every file.")
		return
	}
	if len(items) == 0 {
		b.reply(ctx, user, replyTo, "Nothing to save. Use /addquality and send files.")
		return
	}

	def := items[len(items)-1]
	if items[0].Ep {
		def = items[0]
	}
prefer:
	for _, want := range []string{"720p", "480p", "1080p"} {
		for _, it := range items {
			if it.Q == want {
				def = it
				break prefer
			}
		}
	}

	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not create the playlist.")
		return
	}
	token := hex.EncodeToString(raw)
	if err := b.DB.SavePlaylist(ctx, token, user.ID, items, time.Now().AddDate(0, 0, max(b.Cfg.FreeLinkDays, b.Cfg.PremiumLinkDays))); err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not save the playlist.")
		return
	}
	link := def.Watch + "&pl=" + token
	if !b.isAdmin(user) && !b.DB.IsPremium(ctx, user.ID) && b.Short.Enabled() {
		link = b.Short.Short(ctx, link)
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Q
	}
	b.reply(ctx, user, replyTo, fmt.Sprintf("🎬 <b>Playlist ready</b> (%s)\n\n<a href=\"%s\">%s</a>",
		strings.Join(names, ", "), html.EscapeString(link), html.EscapeString(link)))
}
