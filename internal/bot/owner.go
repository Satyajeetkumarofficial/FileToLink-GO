package bot

import (
	"context"
	"log/slog"

	"github.com/gotd/td/tg"
)

// toOwner delivers a message to every admin's private chat. If none can be
// reached it falls back to the log channel, so nothing gets lost.
func (b *Bot) toOwner(ctx context.Context, deliver func(peer tg.InputPeerClass) error) error {
	sent := false
	for _, id := range b.Cfg.AdminIDs() {
		hash := b.DB.AccessHash(ctx, id)
		if hash == 0 {
			slog.Warn("owner has not started the bot", "admin", id)
			continue
		}
		if err := deliver(&tg.InputPeerUser{UserID: id, AccessHash: hash}); err != nil {
			slog.Warn("owner message failed", "admin", id, "err", err)
			continue
		}
		sent = true
	}
	if sent {
		return nil
	}
	return deliver(b.logPeer())
}
