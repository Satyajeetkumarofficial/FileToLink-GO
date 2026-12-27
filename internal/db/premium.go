package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// File is one generated link, listed by /myfiles.
type File struct {
	ID      int       `bson:"id"`
	User    int64     `bson:"user"`
	Name    string    `bson:"name"`
	Link    string    `bson:"link"`
	At      time.Time `bson:"at"`
	Expires   time.Time `bson:"expires"`
	Media     int64     `bson:"media"`
	Views     int64     `bson:"views"`
	Downloads int64     `bson:"downloads"`
	Bytes     int64     `bson:"bytes"`
}

// IsPremium reports whether the user has an unexpired plan.
func (d *DB) IsPremium(ctx context.Context, id int64) bool {
	if d.users == nil {
		return false
	}
	n, err := d.users.Database().Collection("premium").CountDocuments(ctx,
		bson.M{"id": id, "until": bson.M{"$gt": time.Now()}})
	return err == nil && n > 0
}

// SetPremium grants a plan until the given time.
func (d *DB) SetPremium(ctx context.Context, id int64, until time.Time) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("premium").UpdateOne(ctx, bson.M{"id": id},
		bson.M{"$set": bson.M{"id": id, "until": until}}, options.Update().SetUpsert(true))
	return err
}

// UseQuota counts one file for today and reports whether it is within limit.
func (d *DB) UseQuota(ctx context.Context, id int64, limit int) bool {
	if d.users == nil {
		return true
	}
	var r struct {
		N int `bson:"n"`
	}
	err := d.users.Database().Collection("usage").FindOneAndUpdate(ctx,
		bson.M{"_id": usageKey(id)},
		bson.M{"$inc": bson.M{"n": 1}, "$setOnInsert": bson.M{"at": time.Now()}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&r)
	return err != nil || r.N <= limit
}

// SaveFile records a generated link.
func (d *DB) SaveFile(ctx context.Context, f File) {
	if d.users != nil {
		_, _ = d.users.Database().Collection("files").InsertOne(ctx, f)
	}
}

// DeleteFile removes a revoked link from the list.
func (d *DB) DeleteFile(ctx context.Context, id int) {
	if d.users != nil {
		_, _ = d.users.Database().Collection("files").DeleteMany(ctx, bson.M{"id": id})
		_, _ = d.users.Database().Collection("playlists").UpdateMany(ctx, bson.M{"items.msg": id},
			bson.M{"$pull": bson.M{"items": bson.M{"msg": id}}})
	}
}

// Files returns the user's latest unexpired links.
func (d *DB) Files(ctx context.Context, user int64, page int) []File {
	if d.users == nil {
		return nil
	}
	filter := bson.M{"user": user, "$or": []bson.M{
		{"expires": time.Time{}},
		{"expires": bson.M{"$gt": time.Now()}},
	}}
	cur, err := d.users.Database().Collection("files").Find(ctx, filter,
		options.Find().SetSort(bson.M{"at": -1}).SetSkip(int64(page-1)*10).SetLimit(10))
	if err != nil {
		return nil
	}
	var out []File
	_ = cur.All(ctx, &out)
	return out
}
