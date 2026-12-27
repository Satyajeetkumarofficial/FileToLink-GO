package bot

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Satyajeetkumarofficial/FileToLink-GO/internal/db"
)

var tagRes = []struct {
	tag string
	re  *regexp.Regexp
}{}

func init() {
	for _, t := range [][2]string{
		{"HEVC", `hevc|x265|h\.?265`}, {"10bit", `10[ -]?bit`}, {"HDR", `hdr`},
		{"Hindi", `hindi|hin`}, {"English", `english|eng`}, {"Tamil", `tamil|tam`},
		{"Telugu", `telugu|tel`}, {"Dual", `dual`}, {"Multi", `multi`},
	} {
		tagRes = append(tagRes, struct {
			tag string
			re  *regexp.Regexp
		}{t[0], regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:` + t[1] + `)(?:[^a-z0-9]|$)`)})
	}
}

// fileTags reads codec and language words from the file name.
func fileTags(name string) string {
	var tags []string
	for _, t := range tagRes {
		if t.re.MatchString(name) {
			tags = append(tags, t.tag)
		}
	}
	return strings.Join(tags, " ")
}

// qualityFromSize guesses the quality from the video's real resolution.
func qualityFromSize(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	// width matters too: wide movies are cropped, e.g. 1920x800 is still 1080p
	steps := []struct {
		w, h int
		q    string
	}{{3200, 1800, "4K"}, {1700, 1000, "1080p"}, {1100, 700, "720p"}, {800, 460, "480p"}, {560, 340, "360p"}, {380, 220, "240p"}}
	for _, s := range steps {
		if w >= s.w || h >= s.h {
			return s.q
		}
	}
	return "144p"
}

// plKey sorts by quality then size; the same file sent twice replaces itself.
func plKey(q string, it db.Quality) string {
	return fmt.Sprintf("%02d|%015d|%s", slices.Index(qualities, q), it.Bytes, it.Tags)
}

func withTags(q string, it db.Quality) string {
	return strings.TrimSpace(q + " " + it.Tags)
}

func clock(sec int) string {
	if sec <= 0 {
		return ""
	}
	return fmt.Sprintf(" · %dh %02dm", sec/3600, sec%3600/60)
}
