package bot

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

var (
	utrRe  = regexp.MustCompile(`^[0-9]{12}$`)
	paidMu sync.Mutex
	paidAt = map[int64]time.Time{}
)

func ownerKB() tg.ReplyMarkupClass {
	return markup.InlineRow(markup.URL("💬 Contact Owner", "https://t.me/"+strings.TrimPrefix(contactAdmin, "@")))
}

// cmdBuy shows the QR image and UPI ID from the config.
func (b *Bot) cmdBuy(ctx context.Context, user usr, replyTo int) {
	if b.Cfg.UPIID == "" {
		_, _ = b.send(ctx, user.peer(), "Payments are not set up. Contact "+contactAdmin, sendOpts{reply: replyTo, markup: ownerKB()})
		return
	}
	if b.Cfg.UPIQR != "" {
		var seed [8]byte
		_, _ = rand.Read(seed[:])
		_, err := b.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     user.peer(),
			Media:    &tg.InputMediaPhotoExternal{URL: b.Cfg.UPIQR},
			Message:  "Scan to pay with any UPI app",
			RandomID: int64(binary.LittleEndian.Uint64(seed[:])),
		})
		if err != nil {
			slog.Warn("could not send UPI QR", "err", err)
		}
	}
	price := ""
	if b.Cfg.PremiumPrice != "" {
		price = "Price: <b>" + html.EscapeString(b.Cfg.PremiumPrice) + "</b>\n"
	}
	_, _ = b.send(ctx, user.peer(), fmt.Sprintf("💎 <b>Buy Premium</b>\n\n%sUPI ID: <code>%s</code>\n\nAfter paying, send <code>/paid UTR</code> (the 12 digit reference number). Premium starts after the admin verifies it.\n\n👤 Owner: %s",
		price, html.EscapeString(b.Cfg.UPIID), contactAdmin), sendOpts{reply: replyTo, markup: ownerKB()})
}

// cmdPaid sends the payment reference to the admins for manual checking.
func (b *Bot) cmdPaid(ctx context.Context, user usr, replyTo int, args []string) {
	if len(args) != 1 || !utrRe.MatchString(args[0]) {
		b.reply(ctx, user, replyTo, "Usage: <code>/paid 123456789012</code> (12 digit UTR)")
		return
	}
	paidMu.Lock()
	recent := time.Since(paidAt[user.ID]) < 10*time.Minute
	if !recent {
		paidAt[user.ID] = time.Now()
	}
	paidMu.Unlock()
	if recent {
		b.reply(ctx, user, replyTo, "⏳ Already sent. Please wait for the admin.")
		return
	}
	if _, err := b.send(ctx, b.logPeer(), fmt.Sprintf("💰 <b>Payment claim</b>\nUser: %s (<code>%d</code>)\nUTR: <code>%s</code>\n\nCheck your bank app before approving.",
		user.mention(), user.ID, args[0]), sendOpts{markup: payKB(user.ID, args[0])}); err != nil {
		slog.Error("payment claim", "err", err)
		b.reply(ctx, user, replyTo, "❌ Could not send, contact "+contactAdmin)
		return
	}
	b.reply(ctx, user, replyTo, "✅ Sent to the admin for verification.")
}
