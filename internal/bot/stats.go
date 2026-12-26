package bot

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/util"
	"github.com/gotd/td/tg"
)

// maxReferralRewards limits fake-account farming.
const maxReferralRewards = 30

func (b *Bot) cmdMyStats(ctx context.Context, user usr, replyTo int) {
	t := b.DB.Totals(ctx, user.ID)
	b.reply(ctx, user, replyTo, fmt.Sprintf("📊 <b>Your stats</b>\n\nFiles: %d\nViews: %d\nDownloads: %d\nBandwidth: %s",
		t.Files, t.Views, t.Downloads, util.HumanBytes(t.Bytes)))
}

func (b *Bot) cmdAnalytics(ctx context.Context, admin usr, replyTo int) {
	if !b.requireAdmin(ctx, admin, replyTo) {
		return
	}
	t := b.DB.Totals(ctx, 0)
	var sb strings.Builder
	fmt.Fprintf(&sb, "📊 <b>Analytics</b>\n\nFiles: %d\nViews: %d\nDownloads: %d\nBandwidth: %s\n\n<b>Top 5</b>\n",
		t.Files, t.Views, t.Downloads, util.HumanBytes(t.Bytes))
	for i, f := range b.DB.TopFiles(ctx) {
		name := []rune(f.Name)
		if len(name) > 50 {
			name = name[:50]
		}
		fmt.Fprintf(&sb, "%d. %s: %s, %d downloads\n", i+1, html.EscapeString(string(name)), util.HumanBytes(f.Bytes), f.Downloads)
	}
	b.reply(ctx, admin, replyTo, sb.String())
}

func (b *Bot) cmdRefer(ctx context.Context, user usr, replyTo int) {
	if !b.DB.Enabled() {
		b.reply(ctx, user, replyTo, "❌ Referral is not available.")
		return
	}
	b.reply(ctx, user, replyTo, fmt.Sprintf("🎁 Invite friends and get %d day(s) Premium for each friend who creates a first link (max %d friends).\n\n<code>https://t.me/%s?start=ref_%d</code>\n\nSuccessful invites: %d",
		b.Cfg.ReferralDays, maxReferralRewards, b.me.Username, user.ID, b.DB.Referrals(ctx, user.ID)))
}

// trackReferral runs before the force-subscribe gate so the inviter is not lost.
func (b *Bot) trackReferral(ctx context.Context, user usr, args []string) {
	if len(args) == 0 || !strings.HasPrefix(args[0], "ref_") {
		return
	}
	by, err := strconv.ParseInt(strings.TrimPrefix(args[0], "ref_"), 10, 64)
	if err != nil || by <= 0 || by == user.ID {
		return
	}
	if isNew, err := b.DB.EnsureUser(ctx, user.ID, user.Name, user.Hash); err == nil && isNew {
		b.DB.AddReferral(ctx, user.ID, by)
		b.Notify(fmt.Sprintf(logNewUserText, user.ID, user.mention()))
	}
}

// rewardReferrer is called after a user's link is created.
func (b *Bot) rewardReferrer(ctx context.Context, user usr) {
	by := b.DB.ClaimReferral(ctx, user.ID)
	if by == 0 || b.DB.Referrals(ctx, by) > maxReferralRewards {
		return
	}
	if err := b.DB.ExtendPremium(ctx, by, b.Cfg.ReferralDays); err != nil {
		return
	}
	_, _ = b.send(ctx, &tg.InputPeerUser{UserID: by, AccessHash: b.DB.AccessHash(ctx, by)},
		fmt.Sprintf("🎉 Your invite worked. %d day(s) Premium added.", b.Cfg.ReferralDays), sendOpts{})
}
