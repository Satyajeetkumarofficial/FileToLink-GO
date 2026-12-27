package db

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Day is one day of traffic.
type Day struct {
	Date  string `bson:"_id"`
	Bytes int64  `bson:"bytes"`
}

// AddBandwidth adds to today's (UTC) total.
func (d *DB) AddBandwidth(ctx context.Context, bytes int64) {
	if d.users != nil && bytes > 0 {
		_, _ = d.users.Database().Collection("bandwidth").UpdateOne(ctx,
			bson.M{"_id": time.Now().UTC().Format("2006-01-02")},
			bson.M{"$inc": bson.M{"bytes": bytes}}, options.Update().SetUpsert(true))
	}
}

// Bandwidth returns up to 31 latest days, oldest first.
func (d *DB) Bandwidth(ctx context.Context) []Day {
	if d.users == nil {
		return nil
	}
	cur, err := d.users.Database().Collection("bandwidth").Find(ctx, bson.M{},
		options.Find().SetSort(bson.M{"_id": -1}).SetLimit(31))
	if err != nil {
		return nil
	}
	var days []Day
	_ = cur.All(ctx, &days)
	for i, j := 0, len(days)-1; i < j; i, j = i+1, j-1 {
		days[i], days[j] = days[j], days[i]
	}
	return days
}

// ClaimAlert returns true only the first time for a key.
func (d *DB) ClaimAlert(ctx context.Context, key string) bool {
	if d.users == nil {
		return false
	}
	_, err := d.users.Database().Collection("alerts").InsertOne(ctx, bson.M{"_id": key})
	return err == nil
}

// SearchUsers finds users by exact ID or part of the name.
func (d *DB) SearchUsers(ctx context.Context, q string) []User {
	if d.users == nil || q == "" {
		return nil
	}
	filter := bson.M{"name": bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}}
	if id, err := strconv.ParseInt(q, 10, 64); err == nil {
		filter = bson.M{"id": id}
	}
	cur, err := d.users.Find(ctx, filter, options.Find().SetLimit(20))
	if err != nil {
		return nil
	}
	var out []User
	_ = cur.All(ctx, &out)
	return out
}
