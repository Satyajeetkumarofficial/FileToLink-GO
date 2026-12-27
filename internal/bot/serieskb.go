package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
	"github.com/gotd/td/telegram/message/markup"
	"github.com/gotd/td/tg"
)

func seriesText(it db.Quality) string {
	q := withTags(it.Qual, it)
	if q == "" {
		q = "quality not set"
	}
	return fmt.Sprintf("✅ Added: <b>S%d E%d</b> · %s · %s\nFix with the buttons, then /done.", it.Season, it.Episode, q, it.Size)
}

func srData(id int, field, val string) []byte { return []byte(fmt.Sprintf("sr_%d_%s_%s", id, field, val)) }

// seriesKB returns the four main buttons, or the chooser for one of them.
func seriesKB(id int, user int64, view string) tg.ReplyMarkupClass {
	btn := func(text, field, val string) tg.KeyboardButtonClass { return markup.Callback(text, srData(id, field, val)) }
	back := markup.Row(btn("⬅ Back", "menu", "main"))
	switch view {
	case "e", "s":
		return markup.InlineKeyboard(
			markup.Row(btn("-10", view, "-10"), btn("-1", view, "-1"), btn("+1", view, "1"), btn("+10", view, "10")),
			back,
		)
	case "q":
		return markup.InlineKeyboard(
			markup.Row(btn("144p", "q", "144p"), btn("240p", "q", "240p"), btn("360p", "q", "360p"), btn("480p", "q", "480p")),
			markup.Row(btn("720p", "q", "720p"), btn("1080p", "q", "1080p"), btn("4K", "q", "4K")),
			back,
		)
	}
	return markup.InlineKeyboard(
		markup.Row(btn("📺 Episode", "menu", "e"), btn("🗂 Season", "menu", "s")),
		markup.Row(btn("🎞 Quality", "menu", "q"), markup.Callback("⌫ Delete", []byte(fmt.Sprintf("rv_%d_%d", id, user)))),
	)
}

// cbSeries handles the buttons under a /series file (data "sr_<id>_<field>_<value>").
func (b *Bot) cbSeries(ctx context.Context, q *tg.UpdateBotCallbackQuery, user usr, data string) {
	defer persist(user.ID)
	p := strings.Split(data, "_")
	if len(p) != 4 {
		return
	}
	id, err := strconv.Atoi(p[1])
	if err != nil {
		return
	}
	var item db.Quality
	found := false
	plMu.Lock()
	if s := session(user.ID); s != nil && s.batch {
		for k, it := range s.items {
			if it.Msg != id {
				continue
			}
			n, _ := strconv.Atoi(p[3])
			switch p[2] {
			case "e":
				it.Episode = min(max(it.Episode+n, 1), 9999)
				it.Season = max(it.Season, 1)
			case "s":
				it.Season = min(max(it.Season+n, 1), 99)
			case "q":
				it.Qual = p[3]
			}
			delete(s.items, k)
			s.items[batchKey(it)] = it
			item, found = it, true
			break
		}
	}
	plMu.Unlock()
	if !found {
		b.answer(ctx, q, "Session closed. Use /series or /addep again.", true)
		return
	}
	b.answer(ctx, q, "", false)
	view := ""
	switch {
	case p[2] == "menu":
		view = p[3]
	case p[2] == "e" || p[2] == "s":
		view = p[2] // stay on the stepper
	}
	_ = b.edit(ctx, user.peer(), q.MsgID, seriesText(item), seriesKB(id, user.ID, view))
}
