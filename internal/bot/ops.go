package bot

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/util"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

var maintLocal atomic.Bool // used when there is no database

func (b *Bot) maintenance(ctx context.Context) bool {
	if b.DB.Enabled() {
		return b.DB.Maintenance(ctx)
	}
	return maintLocal.Load()
}

func (b *Bot) cmdMaintenance(ctx context.Context, admin usr, replyTo int, args []string) {
	if !b.requireAdmin(ctx, admin, replyTo) {
		return
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		b.reply(ctx, admin, replyTo, "Usage: <code>/maintenance on</code> or <code>off</code>")
		return
	}
	on := args[0] == "on"
	maintLocal.Store(on)
	if err := b.DB.SetMaintenance(ctx, on); err != nil {
		b.reply(ctx, admin, replyTo, "❌ Could not save.")
		return
	}
	b.reply(ctx, admin, replyTo, "🛠 Maintenance mode "+args[0]+".")
}

func startKB() tg.ReplyMarkupClass {
	btn := func(text, data string) tg.KeyboardButtonClass { return markup.Callback(text, []byte(data)) }
	return markup.InlineKeyboard(
		markup.Row(btn("📂 My Files", "m_files"), btn("📊 My Plan", "m_plan")),
		markup.Row(btn("💎 Buy", "m_buy"), btn("🛸 Help", "m_help")),
		markup.Row(markup.URL("✨ Update Channel", updateChannelURL)),
	)
}

func (b *Bot) cbMenu(ctx context.Context, q *tg.UpdateBotCallbackQuery, user usr, data string) {
	b.answer(ctx, q, "", false)
	if !b.isSubscribed(ctx, user) {
		b.sendFsub(ctx, user, 0)
		return
	}
	switch data {
	case "m_files":
		b.cmdMyFiles(ctx, user, 0, nil)
	case "m_plan":
		b.cmdMyPlan(ctx, user, 0)
	case "m_buy":
		b.cmdBuy(ctx, user, 0)
	case "m_help":
		b.reply(ctx, user, 0, helpText)
	}
}

// Report sends a web visitor's complaint to the owner.
func (b *Bot) Report(id int, name, reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	kb := markup.InlineRow(
		markup.Callback("🗑 Delete file", []byte(fmt.Sprintf("ad_del_%d", id))),
		markup.Callback("✅ Keep", []byte(fmt.Sprintf("ad_keep_%d", id))),
	)
	text := fmt.Sprintf("🚩 <b>File reported</b>\n#%d %s\n\n<b>Reason:</b> %s", id, html.EscapeString(name), html.EscapeString(reason))
	if err := b.toOwner(ctx, func(peer tg.InputPeerClass) error {
		_, err := b.send(ctx, peer, text, sendOpts{markup: kb})
		return err
	}); err != nil {
		slog.Error("report", "err", err)
	}
}

func payKB(user int64, utr string) tg.ReplyMarkupClass {
	return markup.InlineRow(
		markup.Callback("✅ Approve 30d", []byte(fmt.Sprintf("ad_pay_%d_%s", user, utr))),
		markup.Callback("❌ Reject", []byte(fmt.Sprintf("ad_rej_%d_%s", user, utr))),
	)
}

// cbAdmin handles the buttons posted in the log channel.
func (b *Bot) cbAdmin(ctx context.Context, q *tg.UpdateBotCallbackQuery, admin usr, data string) {
	if !b.isAdmin(admin) {
		b.answer(ctx, q, "❌ Admins only.", true)
		return
	}
	done := func(text string) {
		b.answer(ctx, q, text, false)
		var peer tg.InputPeerClass = b.logPeer()
		if _, private := q.Peer.(*tg.PeerUser); private {
			peer = admin.peer()
		}
		_ = b.edit(ctx, peer, q.MsgID, html.EscapeString(text), nil)
	}
	p := strings.Split(data, "_")
	if len(p) < 3 {
		return
	}
	n, err := strconv.ParseInt(p[2], 10, 64)
	if err != nil {
		return
	}
	switch p[1] {
	case "keep":
		done(fmt.Sprintf("Report closed, file #%d kept.", n))
	case "del":
		if _, err := b.api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{Channel: b.logCh, ID: []int{int(n)}}); err != nil {
			b.answer(ctx, q, "Delete failed.", true)
			return
		}
		b.DB.DeleteFile(ctx, int(n))
		b.Pool.Forget(int(n))
		done(fmt.Sprintf("🗑 File #%d deleted.", n))
	case "pay", "rej":
		if len(p) != 4 {
			return
		}
		if !b.DB.Enabled() || !b.DB.ClaimAlert(ctx, "utr:"+p[3]) {
			b.answer(ctx, q, "UTR already processed (or no database).", true)
			return
		}
		msg := "❌ Payment could not be verified. Contact " + contactAdmin
		result := fmt.Sprintf("Rejected: user %d, UTR %s", n, p[3])
		if p[1] == "pay" {
			if err := b.DB.ExtendPremium(ctx, n, 30); err != nil {
				b.answer(ctx, q, "DB error, use /addpremium.", true)
				return
			}
			b.DB.AddPayment(ctx, n, p[3])
			msg = "🎉 Payment approved. 30 days Premium added."
			result = fmt.Sprintf("Approved: user %d, UTR %s", n, p[3])
		}
		_, _ = b.send(ctx, &tg.InputPeerUser{UserID: n, AccessHash: b.DB.AccessHash(ctx, n)}, msg, sendOpts{})
		done(result)
	}
}

// dailyReport posts a summary once a day, after 9 PM IST.
func (b *Bot) dailyReport(ctx context.Context) {
	now := time.Now().UTC().Add(330 * time.Minute)
	if now.Hour() < 21 || !b.DB.ClaimAlert(ctx, "daily:"+now.Format("2006-01-02")) {
		return
	}
	users := int64(b.DB.TotalUsers(ctx))
	files, payments := b.DB.LastDay(ctx)
	var today int64
	for _, d := range b.DB.Bandwidth(ctx) {
		if d.Date == time.Now().UTC().Format("2006-01-02") {
			today = d.Bytes
		}
	}
	b.Notify(fmt.Sprintf("🗓 <b>Daily report</b>\n\nUsers: %d (%+d)\nNew links (24h): %d\nBandwidth today: %s\nPayments approved (24h): %d",
		users, users-b.DB.SwapUserCount(ctx, users), files, util.HumanBytes(today), payments))
}
