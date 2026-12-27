package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Totals is a sum over file records.
type Totals struct {
	Files     int64 `bson:"files"`
	Views     int64 `bson:"views"`
	Downloads int64 `bson:"downloads"`
	Bytes     int64 `bson:"bytes"`
}

// AddStats counts traffic against one file.
func (d *DB) AddStats(ctx context.Context, id, views, downloads int, bytes int64) {
	d.AddBandwidth(ctx, bytes)
	if d.users != nil {
		_, _ = d.users.Database().Collection("files").UpdateOne(ctx, bson.M{"id": id},
			bson.M{"$inc": bson.M{"views": views, "downloads": downloads, "bytes": bytes}})
	}
}

// Totals sums one user's files, or every file when user is 0.
func (d *DB) Totals(ctx context.Context, user int64) Totals {
	var t Totals
	if d.users == nil {
		return t
	}
	match := bson.M{}
	if user != 0 {
		match["user"] = user
	}
	cur, err := d.users.Database().Collection("files").Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": nil, "files": bson.M{"$sum": 1}, "views": bson.M{"$sum": "$views"},
			"downloads": bson.M{"$sum": "$downloads"}, "bytes": bson.M{"$sum": "$bytes"}}},
	})
	if err != nil {
		return t
	}
	defer cur.Close(ctx)
	if cur.Next(ctx) {
		_ = cur.Decode(&t)
	}
	return t
}

// TopFiles returns the files that used the most bandwidth.
func (d *DB) TopFiles(ctx context.Context) []File {
	if d.users == nil {
		return nil
	}
	cur, err := d.users.Database().Collection("files").Find(ctx, bson.M{},
		options.Find().SetSort(bson.M{"bytes": -1}).SetLimit(5))
	if err != nil {
		return nil
	}
	var out []File
	_ = cur.All(ctx, &out)
	return out
}

// AddReferral remembers who invited a new user (first inviter wins).
func (d *DB) AddReferral(ctx context.Context, newUser, by int64) {
	if d.users != nil {
		_, _ = d.users.Database().Collection("referrals").InsertOne(ctx,
			bson.M{"_id": newUser, "by": by, "rewarded": false})
	}
}

// ClaimReferral marks the invite as rewarded, once, and returns the inviter (0 if none).
func (d *DB) ClaimReferral(ctx context.Context, newUser int64) int64 {
	if d.users == nil {
		return 0
	}
	var r struct {
		By int64 `bson:"by"`
	}
	err := d.users.Database().Collection("referrals").FindOneAndUpdate(ctx,
		bson.M{"_id": newUser, "rewarded": false}, bson.M{"$set": bson.M{"rewarded": true}}).Decode(&r)
	if err != nil {
		return 0
	}
	return r.By
}

// Referrals counts a user's successful invites.
func (d *DB) Referrals(ctx context.Context, by int64) int64 {
	if d.users == nil {
		return 0
	}
	n, _ := d.users.Database().Collection("referrals").CountDocuments(ctx, bson.M{"by": by, "rewarded": true})
	return n
}

// ExtendPremium adds days on top of any running plan.
func (d *DB) ExtendPremium(ctx context.Context, id int64, days int) error {
	if d.users == nil {
		return nil
	}
	var r struct {
		Until time.Time `bson:"until"`
	}
	_ = d.users.Database().Collection("premium").FindOne(ctx, bson.M{"id": id}).Decode(&r)
	if r.Until.Before(time.Now()) {
		r.Until = time.Now()
	}
	return d.SetPremium(ctx, id, r.Until.AddDate(0, 0, days))
}
