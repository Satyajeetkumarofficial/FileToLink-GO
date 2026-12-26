package db

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func usageKey(id int64) string {
	return strconv.FormatInt(id, 10) + ":" + time.Now().UTC().Add(330*time.Minute).Format("2006-01-02")
}

// ensureIndexes adds lookup indexes and auto-cleanup (TTL) rules.
func (d *DB) ensureIndexes(ctx context.Context) {
	base := d.users.Database()
	ttl := func(key string, seconds int32) mongo.IndexModel {
		return mongo.IndexModel{Keys: bson.D{{Key: key, Value: 1}}, Options: options.Index().SetExpireAfterSeconds(seconds)}
	}
	idx := func(key string) mongo.IndexModel {
		return mongo.IndexModel{Keys: bson.D{{Key: key, Value: 1}}}
	}
	for name, models := range map[string][]mongo.IndexModel{
		"users": {idx("id")},
		"usage": {ttl("at", 3*86400)},
		// file records (and their stats) are kept 90 days after the link expires
		"files":     {idx("id"), idx("user"), idx("bytes"), ttl("expires", 90*86400)},
		"playlists": {ttl("expires", 0)},
		"premium":   {idx("id")},
		"referrals": {idx("by")},
	} {
		if _, err := base.Collection(name).Indexes().CreateMany(ctx, models); err != nil {
			slog.Warn("index creation failed", "collection", name, "err", err)
		}
	}
}

// RefundQuota gives back one file after a failed upload.
func (d *DB) RefundQuota(ctx context.Context, id int64) {
	if d.users != nil {
		_, _ = d.users.Database().Collection("usage").UpdateOne(ctx,
			bson.M{"_id": usageKey(id)}, bson.M{"$inc": bson.M{"n": -1}})
	}
}

// Plan returns when premium ends (zero if not premium) and today's file count.
func (d *DB) Plan(ctx context.Context, id int64) (time.Time, int) {
	if d.users == nil {
		return time.Time{}, 0
	}
	var p struct {
		Until time.Time `bson:"until"`
	}
	_ = d.users.Database().Collection("premium").FindOne(ctx, bson.M{"id": id}).Decode(&p)
	if p.Until.Before(time.Now()) {
		p.Until = time.Time{}
	}
	var u struct {
		N int `bson:"n"`
	}
	_ = d.users.Database().Collection("usage").FindOne(ctx, bson.M{"_id": usageKey(id)}).Decode(&u)
	return p.Until, u.N
}
