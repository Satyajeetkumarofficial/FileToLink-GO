package bot

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

var (
	inviteMu   sync.Mutex
	inviteLink string
	inviteAt   time.Time
)

// fsubLink creates the invite link once and reuses it for 6 hours.
func (b *Bot) fsubLink(ctx context.Context) string {
	inviteMu.Lock()
	defer inviteMu.Unlock()
	if inviteLink != "" && time.Since(inviteAt) < 6*time.Hour {
		return inviteLink
	}
	if b.fsubCh != nil {
		if inv, err := b.api.MessagesExportChatInvite(ctx, &tg.MessagesExportChatInviteRequest{
			Peer: &tg.InputPeerChannel{ChannelID: b.fsubCh.ChannelID, AccessHash: b.fsubCh.AccessHash},
		}); err == nil {
			if ex, ok := inv.(*tg.ChatInviteExported); ok {
				inviteLink, inviteAt = ex.Link, time.Now()
				return inviteLink
			}
		}
	}
	return b.Cfg.FsubLink
}

// premiumBenefits compares the plans using the configured values.
func (b *Bot) premiumBenefits() string {
	price := "Ask the owner"
	if b.Cfg.PremiumPrice != "" {
		price = html.EscapeString(b.Cfg.PremiumPrice)
	}
	return fmt.Sprintf("💎 <b>Why go Premium?</b>\n\n"+
		"💰 Price (1 month): <b>%s</b>\n"+
		"📁 Files: <b>Unlimited</b> (Free: %d per day)\n"+
		"⏳ Link validity: <b>%d days</b> (Free: %d days)\n"+
		"🚀 Direct links, no shortlink ads\n"+
		"♻️ Renew your links with /renew",
		price, b.Cfg.FreeDailyLimit, b.Cfg.PremiumLinkDays, b.Cfg.FreeLinkDays)
}

func (b *Bot) cmdMyPlan(ctx context.Context, user usr, replyTo int) {
	until, used := b.DB.Plan(ctx, user.ID)
	if b.isAdmin(user) || !until.IsZero() {
		end := "Admin"
		if !until.IsZero() {
			end = until.UTC().Format("02 Jan 2006")
		}
		b.reply(ctx, user, replyTo, fmt.Sprintf("💎 <b>Premium</b>\nValid till: %s\nFiles: Unlimited\nLink validity: %d days", end, b.Cfg.PremiumLinkDays))
		return
	}
	used = max(0, min(used, b.Cfg.FreeDailyLimit))
	price := b.Cfg.PremiumPrice
	if price == "" {
		price = "ask " + contactAdmin
	}
	text := fmt.Sprintf("🆓 <b>Free plan</b>\nUsed today: %d / %d\nLink validity: %d days\n\n"+
		"💎 <b>Why go Premium?</b>\n"+
		"✅ Unlimited files (free: %d per day)\n"+
		"✅ Links valid %d days (free: %d days)\n"+
		"✅ Direct links, no shortlink\n"+
		"✅ Renew links with /renew\n\n"+
		"💰 <b>1 month (30 days):</b> %s",
		used, b.Cfg.FreeDailyLimit, b.Cfg.FreeLinkDays, b.Cfg.FreeDailyLimit,
		b.Cfg.PremiumLinkDays, b.Cfg.FreeLinkDays, html.EscapeString(price))
	kb := markup.InlineRow(
		markup.Callback("💳 Buy Premium", []byte("m_buy")),
		markup.URL("💬 Contact Owner", "https://t.me/"+strings.TrimPrefix(contactAdmin, "@")),
	)
	_, _ = b.send(ctx, user.peer(), text, sendOpts{reply: replyTo, markup: kb})
}
