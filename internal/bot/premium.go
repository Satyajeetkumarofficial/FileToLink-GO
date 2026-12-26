package bot

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

func (b *Bot) cmdMyFiles(ctx context.Context, user usr, replyTo int) {
	files := b.DB.Files(ctx, user.ID)
	if len(files) == 0 {
		b.reply(ctx, user, replyTo, "📂 No active files.")
		return
	}
	var sb strings.Builder
	sb.WriteString("📂 <b>Your latest files</b>\n\n")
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
	sb.WriteString("\nLock: <code>/lock id password</code>")
	b.reply(ctx, user, replyTo, sb.String())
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
