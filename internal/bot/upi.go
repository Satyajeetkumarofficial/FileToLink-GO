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

// proof is a /paid claim waiting for its screenshot.
type proof struct {
	utr string
	at  time.Time
}

var (
	utrRe  = regexp.MustCompile(`^[0-9]{12}$`)
	paidMu sync.Mutex
	paidAt = map[int64]time.Time{}
	proofs = map[int64]proof{}
)

func ownerKB() tg.ReplyMarkupClass {
	return markup.InlineRow(markup.URL("💬 Contact Owner", "https://t.me/"+strings.TrimPrefix(contactAdmin, "@")))
}

// cmdBuy shows the QR image and UPI ID from the config.
func (b *Bot) cmdBuy(ctx context.Context, user usr, replyTo int) {
	if b.Cfg.UPIID == "" {
		_, _ = b.send(ctx, user.peer(), b.premiumBenefits()+"\n\nTo buy, contact "+contactAdmin, sendOpts{reply: replyTo, markup: ownerKB()})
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
	_, _ = b.send(ctx, user.peer(), fmt.Sprintf("%s\n\n<b>How to buy</b>\nUPI ID: <code>%s</code>\n\nAfter paying, send <code>/paid UTR</code> (the 12 digit reference number), then send the payment screenshot. Premium starts after the admin verifies it.\n\n👤 Owner: %s",
		b.premiumBenefits(), html.EscapeString(b.Cfg.UPIID), contactAdmin), sendOpts{reply: replyTo, markup: ownerKB()})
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
		proofs[user.ID] = proof{utr: args[0], at: time.Now()}
	}
	paidMu.Unlock()
	if recent {
		b.reply(ctx, user, replyTo, "⏳ Already sent. Please wait for the admin.")
		return
	}
	b.reply(ctx, user, replyTo, "📸 Now send the payment <b>screenshot</b> as a photo (within 10 minutes).")
}

// takeProof handles the photo sent after /paid. It returns false for other media.
func (b *Bot) takeProof(ctx context.Context, user usr, msg *tg.Message) bool {
	media, ok := msg.Media.(*tg.MessageMediaPhoto)
	if !ok {
		return false
	}
	photo, ok := media.Photo.(*tg.Photo)
	if !ok {
		return false
	}
	paidMu.Lock()
	p, waiting := proofs[user.ID]
	delete(proofs, user.ID)
	paidMu.Unlock()
	if !waiting || time.Since(p.at) > 10*time.Minute {
		return false
	}

	err := b.toOwner(ctx, func(peer tg.InputPeerClass) error {
		var seed [8]byte
		_, _ = rand.Read(seed[:])
		_, err := b.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer: peer,
			Media: &tg.InputMediaPhoto{ID: &tg.InputPhoto{
				ID: photo.ID, AccessHash: photo.AccessHash, FileReference: photo.FileReference,
			}},
			Message:     fmt.Sprintf("💰 Payment claim\nUser: %s (%d)\nUTR: %s\n\nCheck your bank app before approving.", user.Name, user.ID, p.utr),
			RandomID:    int64(binary.LittleEndian.Uint64(seed[:])),
			ReplyMarkup: payKB(user.ID, p.utr),
		})
		return err
	})
	if err != nil {
		slog.Error("payment proof", "err", err)
		b.reply(ctx, user, msg.ID, "❌ Could not send, contact "+contactAdmin)
		return true
	}
	paidMu.Lock()
	paidAt[user.ID] = time.Now()
	paidMu.Unlock()
	b.reply(ctx, user, msg.ID, "✅ Sent to the admin for verification.")
	return true
}
