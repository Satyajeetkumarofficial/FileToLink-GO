package bot

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
)

const maxBatch = 150

var (
	seRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]*e(\d{1,4})(?:[^0-9]|$)`)
	epRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:episode|ep|e)[ ._-]*(\d{1,4})(?:[^0-9]|$)`)
)

// parseEpisode returns season and episode (episode 0 = not found).
func parseEpisode(name string) (int, int) {
	if m := seRe.FindStringSubmatch(name); m != nil {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e
	}
	if m := epRe.FindStringSubmatch(name); m != nil {
		e, _ := strconv.Atoi(m[1])
		return 1, e
	}
	return 0, 0
}

// batchKey orders by season, episode, quality. Unnumbered files go last, by name.
func batchKey(it db.Quality) string {
	if it.Episode == 0 {
		return "999|" + strings.ToLower(it.Name) + fmt.Sprintf("|%d", it.Msg)
	}
	return fmt.Sprintf("%03d|%04d|%02d|%d", it.Season, it.Episode, slices.Index(qualities, it.Qual)+1, it.Msg)
}

var digitsRe = regexp.MustCompile(`\d+`)

// listKey sorts file names naturally (2 before 10).
func listKey(it db.Quality) string {
	name := digitsRe.ReplaceAllStringFunc(strings.ToLower(it.Name), func(n string) string {
		return strings.Repeat("0", max(0, 12-len(n))) + n
	})
	return name + fmt.Sprintf("|%d", it.Msg)
}

// labelEpisodes sets the labels and reports gaps in the numbering.
func labelEpisodes(items []db.Quality) string {
	var missing []string
	season, last, unnumbered := 0, 0, 0
	for i := range items {
		it := &items[i]
		if it.Episode == 0 {
			unnumbered++
			it.Q = fmt.Sprintf("Extra %d", unnumbered)
			continue
		}
		it.Q = fmt.Sprintf("EP %d", it.Episode)
		if it.Season != season {
			season, last = it.Season, 0
		}
		for n := last + 1; last > 0 && n < it.Episode && len(missing) < 20; n++ {
			missing = append(missing, fmt.Sprintf("S%d E%d", season, n))
		}
		last = it.Episode
	}
	if len(missing) == 0 {
		return ""
	}
	return "\n\n⚠️ Missing: " + strings.Join(missing, ", ")
}

// cmdAddEp handles /addep <playlist link or token>.
func (b *Bot) cmdAddEp(ctx context.Context, user usr, replyTo int, args []string) {
	token := ""
	if len(args) == 1 {
		token = args[0]
		if _, after, ok := strings.Cut(token, "pl="); ok {
			token, _, _ = strings.Cut(after, "&")
		}
	}
	items := b.DB.OwnedPlaylist(ctx, token, user.ID)
	if len(items) == 0 || !items[0].Ep || items[0].List {
		b.reply(ctx, user, replyTo, "Usage: <code>/addep your_series_link</code> (the full link, not a short link)")
		return
	}
	p := &playlist{items: map[string]db.Quality{}, pending: map[int]db.Quality{}, started: time.Now(), batch: true, addTo: token}
	for _, it := range items {
		p.items[batchKey(it)] = it
	}
	plMu.Lock()
	playlists[user.ID] = p
	plMu.Unlock()
	persist(user.ID)
	b.reply(ctx, user, replyTo, "➕ Send the new episodes, then /done. The link stays the same.")
}
