package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/media"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

var inflight = map[int64]int{} // files still processing, guarded by plMu

func trackUpload(user int64) func() {
	plMu.Lock()
	inflight[user]++
	plMu.Unlock()
	return func() {
		plMu.Lock()
		if inflight[user]--; inflight[user] <= 0 {
			delete(inflight, user)
		}
		plMu.Unlock()
	}
}

func deleteKB(logID int, user int64) tg.ReplyMarkupClass {
	return markup.InlineRow(markup.Callback("⌫ Delete", []byte(fmt.Sprintf("rv_%d_%d", logID, user))))
}

// cmdDelete handles /delete_<id>; the button keeps the two-tap confirmation.
func (b *Bot) cmdDelete(ctx context.Context, user usr, replyTo int, idText string) {
	id, err := strconv.Atoi(idText)
	if err != nil || !b.DB.OwnsFile(ctx, id, user.ID) {
		b.reply(ctx, user, replyTo, "❌ File not found.")
		return
	}
	_, _ = b.send(ctx, user.peer(), fmt.Sprintf("Delete file #%d? Tap twice.", id), sendOpts{reply: replyTo, markup: deleteKB(id, user.ID)})
}

// cmdLock handles /lock <id> <password> and /unlock <id>.
func (b *Bot) cmdLock(ctx context.Context, user usr, msg *tg.Message, args []string, lock bool) {
	pass := ""
	if lock && len(args) >= 2 {
		pass = strings.Join(args[1:], " ")
		// do not leave the password in the chat
		_, _ = b.api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{Revoke: true, ID: []int{msg.ID}})
	}
	if len(args) == 0 || (lock && len([]rune(pass)) < 4) {
		b.reply(ctx, user, 0, "Usage: <code>/lock id password</code> (min 4 characters) or <code>/unlock id</code>. IDs are in /myfiles.")
		return
	}
	id, err := strconv.Atoi(args[0])
	hash := ""
	if lock {
		hash = media.PassHash(b.Cfg.HashSecret, pass)
	}
	if err != nil || !b.DB.SetPass(ctx, id, user.ID, hash) {
		b.reply(ctx, user, 0, "❌ File not found.")
		return
	}
	if lock {
		b.reply(ctx, user, 0, fmt.Sprintf("🔒 File #%d locked.", id))
	} else {
		b.reply(ctx, user, 0, fmt.Sprintf("🔓 File #%d unlocked.", id))
	}
}
