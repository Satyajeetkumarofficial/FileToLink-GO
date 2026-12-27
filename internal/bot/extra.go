package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/media"
	"github.com/gotd/td/tg"
)

var plStore *db.DB

// SetPlaylistStore enables restart-safe playlists.
func SetPlaylistStore(d *db.DB) { plStore = d }

// persist writes the in-memory playlist (or its removal) to the database.
func persist(user int64) {
	if plStore == nil {
		return
	}
	plMu.Lock()
	defer plMu.Unlock()
	var s *db.PlState
	if p := playlists[user]; p != nil {
		s = &db.PlState{Started: p.started, Batch: p.batch, AddTo: p.addTo, List: p.list}
		for k, it := range p.items {
			s.Items = append(s.Items, db.PlItem{Key: k, Item: it})
		}
		for _, it := range p.pending {
			s.Pending = append(s.Pending, it)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	plStore.SaveState(ctx, user, s)
}

// restore loads a saved playlist after a restart; the caller holds plMu.
func restore(user int64) *playlist {
	if plStore == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := plStore.LoadState(ctx, user)
	if s == nil {
		return nil
	}
	p := &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: s.Started, batch: s.Batch, addTo: s.AddTo, list: s.List}
	for _, it := range s.Items {
		p.items[it.Key] = it.Item
	}
	for _, it := range s.Pending {
		p.pending[it.Msg] = it
	}
	playlists[user] = p
	return p
}

// cmdGenCode handles /gencode <days> [count] (admin).
func (b *Bot) cmdGenCode(ctx context.Context, admin usr, replyTo int, args []string) {
	if !b.requireAdmin(ctx, admin, replyTo) {
		return
	}
	days, count := 0, 1
	if len(args) > 0 {
		days, _ = strconv.Atoi(args[0])
	}
	if len(args) > 1 {
		count, _ = strconv.Atoi(args[1])
	}
	if !b.DB.Enabled() || days < 1 || days > 3650 || count < 1 || count > 20 {
		b.reply(ctx, admin, replyTo, "Usage: <code>/gencode days [count up to 20]</code> (needs database)")
		return
	}
	var out strings.Builder
	fmt.Fprintf(&out, "🎟 <b>%d day codes</b>\n\n", days)
	for range count {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			break
		}
		code := "PX-" + strings.ToUpper(hex.EncodeToString(raw))
		if b.DB.AddCode(ctx, code, days) == nil {
			fmt.Fprintf(&out, "<code>/redeem %s</code>\n", code)
		}
	}
	b.reply(ctx, admin, replyTo, out.String())
}

func (b *Bot) cmdRedeem(ctx context.Context, user usr, replyTo int, args []string) {
	days := 0
	if len(args) == 1 {
		days = b.DB.UseCode(ctx, strings.ToUpper(args[0]), user.ID)
	}
	if days == 0 {
		b.reply(ctx, user, replyTo, "❌ Invalid or used code. Usage: <code>/redeem CODE</code>")
		return
	}
	if err := b.DB.ExtendPremium(ctx, user.ID, days); err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not add Premium. Contact "+contactAdmin)
		return
	}
	b.reply(ctx, user, replyTo, fmt.Sprintf("🎉 %d day(s) Premium added. Check /myplan.", days))
}

// cmdRenew gives a Premium user a fresh link for an existing file.
func (b *Bot) cmdRenew(ctx context.Context, user usr, replyTo int, args []string) {
	until, _ := b.DB.Plan(ctx, user.ID)
	if until.IsZero() && !b.isAdmin(user) {
		b.reply(ctx, user, replyTo, "💎 Renew is for Premium users.")
		return
	}
	id := 0
	if len(args) == 1 {
		id, _ = strconv.Atoi(args[0])
	}
	f, ok := b.DB.GetFile(ctx, id, user.ID)
	if !ok || f.Media == 0 {
		b.reply(ctx, user, replyTo, "❌ This file cannot be renewed. Usage: <code>/renew ID</code> (IDs are in /myfiles)")
		return
	}
	expires := time.Now().AddDate(0, 0, b.Cfg.PremiumLinkDays)
	link := fmt.Sprintf("%swatch/%d?hash=%s", b.Cfg.URL, id, media.ExpiringHash(b.Cfg.HashSecret, f.Media, expires))
	if err := b.DB.RenewFile(ctx, id, link, expires); err != nil {
		b.reply(ctx, user, replyTo, "❌ Could not renew, try again.")
		return
	}
	b.reply(ctx, user, replyTo, fmt.Sprintf("♻️ New link, valid %d days:\n%s", b.Cfg.PremiumLinkDays, html.EscapeString(link)))
}

// Reminders messages users a day before premium or a link ends (checked hourly).
func (b *Bot) Reminders(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	notify := func(id int64, text string) {
		_, _ = b.send(ctx, &tg.InputPeerUser{UserID: id, AccessHash: b.DB.AccessHash(ctx, id)}, text, sendOpts{})
		time.Sleep(100 * time.Millisecond)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		b.checkBandwidth(ctx)
		b.dailyReport(ctx)
		for _, id := range b.DB.DuePremium(ctx) {
			notify(id, "⏰ Your Premium ends within 24 hours. Use /redeem or contact "+contactAdmin)
		}
		count := map[int64]int{}
		for _, f := range b.DB.DueFiles(ctx) {
			count[f.User]++
		}
		for id, n := range count {
			notify(id, fmt.Sprintf("⏰ %d of your link(s) expire within 24 hours. See /myfiles.", n))
		}
	}
}
