package bot

import (
	"context"
	"fmt"
	"sync"
	"time"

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
	b.reply(ctx, user, replyTo, fmt.Sprintf("🆓 <b>Free plan</b>\nUsed today: %d / %d\nLink validity: %d days", used, b.Cfg.FreeDailyLimit, b.Cfg.FreeLinkDays))
}
