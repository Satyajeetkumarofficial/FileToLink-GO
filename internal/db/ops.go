package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (d *DB) Maintenance(ctx context.Context) bool {
	if d.users == nil {
		return false
	}
	var r struct {
		On bool `bson:"on"`
	}
	_ = d.users.Database().Collection("settings").FindOne(ctx, bson.M{"_id": "maintenance"}).Decode(&r)
	return r.On
}

func (d *DB) SetMaintenance(ctx context.Context, on bool) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("settings").UpdateOne(ctx, bson.M{"_id": "maintenance"},
		bson.M{"$set": bson.M{"on": on}}, options.Update().SetUpsert(true))
	return err
}

func (d *DB) AddPayment(ctx context.Context, user int64, utr string) {
	if d.users != nil {
		_, _ = d.users.Database().Collection("payments").InsertOne(ctx,
			bson.M{"user": user, "utr": utr, "at": time.Now()})
	}
}

// LastDay returns new links and approved payments of the past 24 hours.
func (d *DB) LastDay(ctx context.Context) (files, payments int64) {
	if d.users == nil {
		return 0, 0
	}
	since := bson.M{"at": bson.M{"$gte": time.Now().Add(-24 * time.Hour)}}
	files, _ = d.users.Database().Collection("files").CountDocuments(ctx, since)
	payments, _ = d.users.Database().Collection("payments").CountDocuments(ctx, since)
	return files, payments
}

// SwapUserCount stores the user total and returns the previous one.
func (d *DB) SwapUserCount(ctx context.Context, total int64) int64 {
	if d.users == nil {
		return total
	}
	var r struct {
		N int64 `bson:"n"`
	}
	err := d.users.Database().Collection("settings").FindOneAndUpdate(ctx, bson.M{"_id": "usercount"},
		bson.M{"$set": bson.M{"n": total}}, options.FindOneAndUpdate().SetUpsert(true)).Decode(&r)
	if err != nil {
		return total
	}
	return r.N
}
