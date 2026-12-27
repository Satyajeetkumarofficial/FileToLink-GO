package web

import (
	"fmt"
	"strings"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
)

// Episode is one button of the episode list.
type Episode struct {
	Label, Watch      string
	Name, Size, Down  string
	Num               int
	On                bool
}

// Season groups episode buttons.
type Season struct {
	N    int
	Open bool
	Eps  []Episode
}

// ListFile is one row of a /batch page.
type ListFile struct {
	N                       int
	Name, Size, Watch, Down string
	On                      bool
}

func fileList(data *pageData, items []db.Quality, id int, pl string) {
	for i, q := range items {
		data.Files = append(data.Files, ListFile{N: i + 1, Name: q.Name, Size: q.Size,
			Watch: q.Watch + "&pl=" + pl, Down: q.Down, On: q.Msg == id})
		if q.Msg == id && i+1 < len(items) {
			data.Next = items[i+1].Watch + "&pl=" + pl + "&auto=1"
		}
	}
}

// series fills the episode list and returns the qualities of the current episode.
func series(data *pageData, items []db.Quality, id int, pl string) []db.Quality {
	key := func(q db.Quality) string {
		if q.Episode == 0 {
			return fmt.Sprintf("m%d", q.Msg)
		}
		return fmt.Sprintf("%d-%d", q.Season, q.Episode)
	}
	cur := ""
	for _, q := range items {
		if q.Msg == id {
			cur = key(q)
		}
	}
	// one button per episode, 720p preferred
	var order []string
	pick := map[string]db.Quality{}
	for _, q := range items {
		k := key(q)
		old, seen := pick[k]
		if !seen {
			order = append(order, k)
		}
		if !seen || (strings.HasPrefix(q.Qual, "720p") && !strings.HasPrefix(old.Qual, "720p")) {
			pick[k] = q
		}
	}
	for i, k := range order {
		q := pick[k]
		if len(data.Seasons) == 0 || data.Seasons[len(data.Seasons)-1].N != q.Season {
			data.Seasons = append(data.Seasons, Season{N: q.Season})
		}
		s := &data.Seasons[len(data.Seasons)-1]
		link := q.Watch + "&pl=" + pl
		down := q.Down
		if q.Msg == id {
			down = data.FileURL // carries the unlock key
		}
		s.Eps = append(s.Eps, Episode{Label: q.Q, Watch: link, On: k == cur,
			Name: q.Name, Size: q.Size, Down: down, Num: q.Episode})
		if k == cur {
			s.Open = true
			if i+1 < len(order) {
				data.Next = pick[order[i+1]].Watch + "&pl=" + pl + "&auto=1"
			}
		}
	}
	var out []db.Quality
	for _, q := range items {
		if key(q) == cur {
			q.Ep = false
			q.Q = strings.TrimSpace(q.Qual + " " + q.Tags)
			if q.Q == "" {
				q.Q = "Original"
			}
			out = append(out, q)
		}
	}
	return out
}
