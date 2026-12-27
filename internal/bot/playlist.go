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
	addTo   string // existing playlist token for /addep
	list    bool   // plain /batch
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

func (b *Bot) cmdSeries(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	if !b.DB.Enabled() {
		b.reply(ctx, user, replyTo, "❌ Series needs DATABASE_URI.")
		return
	}
	plMu.Lock()
	playlists[user.ID] = &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: time.Now(), batch: true}
	plMu.Unlock()
	b.reply(ctx, user, replyTo, "📺 Series mode: send all episodes, in any quality (max 150), then /done. Each file gets Episode, Season, Quality and Delete buttons.")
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

func (b *Bot) cmdBatch(ctx context.Context, user usr, replyTo int) {
	defer persist(user.ID)
	if !b.DB.Enabled() {
		b.reply(ctx, user, replyTo, "❌ Batch needs DATABASE_URI.")
		return
	}
	plMu.Lock()
	playlists[user.ID] = &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: time.Now(), list: true}
	plMu.Unlock()
	b.reply(ctx, user, replyTo, "📚 Send all files (max 150), then /done. You get one link with a numbered list.")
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
	q := item.Q // from the name, else the video resolution
	plMu.Lock()
	p := session(user.ID)
	if p == nil {
		plMu.Unlock()
		return false
	}
	item.Name = name
	if p.list {
		if len(p.items) >= maxBatch {
			plMu.Unlock()
			return false
		}
		item.Ep, item.List, item.Q = true, true, "FILE"
		p.items[listKey(item)] = item
		count := len(p.items)
		plMu.Unlock()
		_ = b.edit(ctx, user.peer(), statusID, fmt.Sprintf("✅ Added (%d): %s · %s", count, html.EscapeString(name), item.Size), deleteKB(item.Msg, user.ID))
		return true
	}
	if p.batch {
		if len(p.items) >= maxBatch {
			plMu.Unlock()
			return false // over the limit: send a normal link
		}
		item.Ep, item.Qual, item.Q = true, q, "EP"
		item.Season, item.Episode = parseEpisode(name)
		if item.Episode == 0 { // not in the name: next number, fix it with the buttons
			item.Season = 1
			for _, it := range p.items {
				item.Episode = max(item.Episode, it.Episode)
			}
			item.Episode++
		}
		p.items[batchKey(item)] = item
		plMu.Unlock()
		_ = b.edit(ctx, user.peer(), statusID, seriesText(item), seriesKB(item.Msg, user.ID, ""))
		return true
	}
	if q != "" {
		item.Q = withTags(q, item)
		p.items[plKey(q, item)] = item
	} else {
		p.pending[item.Msg] = item
	}
	plMu.Unlock()

	if q != "" {
		_ = b.edit(ctx, user.peer(), statusID, "✅ Added <b>"+item.Q+"</b> · "+item.Size+clock(item.Dur)+". Send more or /done.", editKB(item.Msg, user.ID))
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

// picker lists the quality buttons for one file.
func picker(id int, user int64) tg.ReplyMarkupClass {
	btn := func(q string) tg.KeyboardButtonClass {
		return markup.Callback(q, []byte(fmt.Sprintf("pq_%d_%s", id, q)))
	}
	return markup.InlineKeyboard(
		markup.Row(btn("144p"), btn("240p"), btn("360p"), btn("480p")),
		markup.Row(btn("720p"), btn("1080p"), btn("4K")),
		markup.Row(markup.Callback("⌫ Delete", []byte(fmt.Sprintf("rv_%d_%d", id, user)))),
	)
}

// editKB is shown under an added quality file.
func editKB(id int, user int64) tg.ReplyMarkupClass {
	return markup.InlineRow(
		markup.Callback("✏️ Quality", []byte(fmt.Sprintf("pqe_%d", id))),
		markup.Callback("⌫ Delete", []byte(fmt.Sprintf("rv_%d_%d", id, user))),
	)
}

// cbEditQuality swaps the message buttons for the quality list.
func (b *Bot) cbEditQuality(ctx context.Context, q *tg.UpdateBotCallbackQuery, user usr, data string) {
	id, err := strconv.Atoi(strings.TrimPrefix(data, "pqe_"))
	if err != nil {
		return
	}
	plMu.Lock()
	active := session(user.ID) != nil
	plMu.Unlock()
	if !active {
		b.answer(ctx, q, "Playlist already closed.", true)
		return
	}
	b.answer(ctx, q, "", false)
	_ = b.edit(ctx, user.peer(), q.MsgID, "✏️ Choose the correct quality:", picker(id, user.ID))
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
		if _, waiting := p.pending[id]; !waiting && !p.batch {
			for k, it := range p.items {
				if it.Msg == id {
					p.pending[id] = it
					delete(p.items, k)
				}
			}
		}
		if item, ok = p.pending[id]; ok {
			delete(p.pending, id)
			item.Q = withTags(parts[2], item)
			p.items[plKey(parts[2], item)] = item
		}
	}
	plMu.Unlock()
	if !ok {
		b.answer(ctx, q, "Session expired. Use /addquality again.", true)
		return
	}
	b.answer(ctx, q, "Added "+item.Q, false)
	_ = b.edit(ctx, user.peer(), q.MsgID, "✅ Added <b>"+html.EscapeString(item.Q)+"</b> · "+item.Size+". Send more or /done.", editKB(id, user.ID))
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
	addTo := ""
	waiting := 0
	if p != nil {
		waiting = len(p.pending)
		addTo = p.addTo
		for _, q := range slices.Sorted(maps.Keys(p.items)) {
			if it, ok := p.items[q]; ok {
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
			if strings.HasPrefix(it.Q, want) {
				def = it
				break prefer
			}
		}
	}

	warning := ""
	if !items[0].Ep {
		short, long := 0, 0
		for _, it := range items {
			if it.Dur > 0 && (short == 0 || it.Dur < short) {
				short = it.Dur
			}
			long = max(long, it.Dur)
		}
		if short > 0 && long-short > 120 {
			warning = "\n\n⚠️ Durations differ a lot. Check that all files are the same video."
		}
	}

	if items[0].Ep && !items[0].List {
		warning = labelEpisodes(items)
	}

	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not create the playlist.")
		return
	}
	token := hex.EncodeToString(raw)
	expires := time.Now().AddDate(0, 0, max(b.Cfg.FreeLinkDays, b.Cfg.PremiumLinkDays))
	var err error
	if addTo != "" {
		token = addTo
		err = b.DB.UpdatePlaylist(ctx, token, items, expires)
	} else {
		err = b.DB.SavePlaylist(ctx, token, user.ID, items, expires)
	}
	if err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not save the playlist.")
		return
	}
	link := def.Watch + "&pl=" + token
	if !b.isAdmin(user) && !b.DB.IsPremium(ctx, user.ID) && b.Short.Enabled() {
		link = b.Short.Short(ctx, link)
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Q + " (" + it.Size + ")"
	}
	if items[0].Ep {
		names = []string{fmt.Sprintf("%d files", len(items))}
	}
	b.reply(ctx, user, replyTo, fmt.Sprintf("🎬 <b>Playlist ready</b> (%s)\n\n<a href=\"%s\">%s</a>",
		strings.Join(names, ", "), html.EscapeString(link), html.EscapeString(link))+warning)
}
