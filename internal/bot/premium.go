package bot

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

func (b *Bot) cmdMyFiles(ctx context.Context, user usr, replyTo int, args []string) {
	page := 1
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil && n > 0 && n < 10000 {
			page = n
		}
	}
	text, kb := b.myFiles(ctx, user, page)
	_, _ = b.send(ctx, user.peer(), text, sendOpts{reply: replyTo, markup: kb})
}

// cbMyFiles handles the Prev / Next buttons (data "mf_<page>").
func (b *Bot) cbMyFiles(ctx context.Context, q *tg.UpdateBotCallbackQuery, user usr, data string) {
	page, err := strconv.Atoi(strings.TrimPrefix(data, "mf_"))
	if err != nil || page < 1 || page > 10000 {
		return
	}
	b.answer(ctx, q, "", false)
	text, kb := b.myFiles(ctx, user, page)
	_ = b.edit(ctx, user.peer(), q.MsgID, text, kb)
}

// myFiles renders one page of the user's links with its buttons.
func (b *Bot) myFiles(ctx context.Context, user usr, page int) (string, tg.ReplyMarkupClass) {
	files := b.DB.Files(ctx, user.ID, page)
	var row []tg.KeyboardButtonClass
	if page > 1 {
		row = append(row, markup.Callback("⬅ Prev", []byte(fmt.Sprintf("mf_%d", page-1))))
	}
	if len(files) == 10 && len(b.DB.Files(ctx, user.ID, page+1)) > 0 {
		row = append(row, markup.Callback("Next ➡", []byte(fmt.Sprintf("mf_%d", page+1))))
	}
	var kb tg.ReplyMarkupClass
	if len(row) > 0 {
		kb = markup.InlineRow(row...)
	}
	if len(files) == 0 {
		return "📂 No active files.", kb
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📂 <b>Your files, page %d</b>\n\n", page))
	for _, f := range files {
		name := []rune(f.Name)
		if len(name) > 60 {
			name = name[:60]
		}
		exp := "-"
		if !f.Expires.IsZero() {
			exp = f.Expires.UTC().Format("02 Jan 2006")
		}
		fmt.Fprintf(&sb, "• <a href=\"%s\">%s</a> (%s) 👁 %d ⬇ %d\n#%d  /delete_%d\n", html.EscapeString(f.Link), html.EscapeString(string(name)), exp, f.Views, f.Downloads, f.ID, f.ID)
	}
	sb.WriteString("\nRenew: <code>/renew id</code>\nLock: <code>/lock id password</code>")
	return sb.String(), kb
}

// cmdPremium handles /addpremium <id> <days> and /removepremium <id>.
func (b *Bot) cmdPremium(ctx context.Context, admin usr, msg *tg.Message, args []string, add bool) {
	if !b.requireAdmin(ctx, admin, msg.ID) {
		return
	}
	usage := "Usage: <code>/addpremium user_id days</code> or <code>/removepremium user_id</code>"
	if len(args) < 1 || (add && len(args) < 2) {
		b.reply(ctx, admin, msg.ID, usage)
		return
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		b.reply(ctx, admin, msg.ID, usage)
		return
	}
	until := time.Now()
	if add {
		days, err := strconv.Atoi(args[1])
		if err != nil || days < 1 || days > 3650 {
			b.reply(ctx, admin, msg.ID, usage)
			return
		}
		until = until.AddDate(0, 0, days)
	}
	if !b.DB.Enabled() {
		b.reply(ctx, admin, msg.ID, "❌ Premium needs DATABASE_URI.")
		return
	}
	var err2 error
	if add {
		days, _ := strconv.Atoi(args[1])
		err2 = b.DB.ExtendPremium(ctx, id, days)
	} else {
		err2 = b.DB.SetPremium(ctx, id, until)
	}
	if err2 != nil {
		b.reply(ctx, admin, msg.ID, "❌ DB error.")
		return
	}
	b.reply(ctx, admin, msg.ID, fmt.Sprintf("✅ Done. User <code>%d</code>, premium: %t", id, add))
}
