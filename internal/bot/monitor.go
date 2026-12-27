package bot

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// checkBandwidth warns once a month when 80% of the limit is used.
func (b *Bot) checkBandwidth(ctx context.Context) {
	if b.Cfg.BandwidthLimitGB <= 0 {
		return
	}
	month := time.Now().UTC().Format("2006-01")
	var used int64
	for _, d := range b.DB.Bandwidth(ctx) {
		if strings.HasPrefix(d.Date, month) {
			used += d.Bytes
		}
	}
	gb := used / 1_000_000_000
	if gb*100 >= int64(b.Cfg.BandwidthLimitGB)*80 && b.DB.ClaimAlert(ctx, "bw80:"+month) {
		b.Notify(fmt.Sprintf("⚠️ <b>Bandwidth alert</b>\n%d GB of %d GB used this month.", gb, b.Cfg.BandwidthLimitGB))
	}
}
