package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// PlState is an unfinished playlist, kept so a restart does not lose it.
type PlState struct {
	Items   []PlItem  `bson:"items"`
	Pending []Quality `bson:"pending"`
	Started time.Time `bson:"started"`
	Batch   bool      `bson:"batch"`
	AddTo   string    `bson:"addto"`
	List    bool      `bson:"list"`
}

type PlItem struct {
	Key  string  `bson:"key"`
	Item Quality `bson:"item"`
}

// SaveState stores or (nil) removes a user's unfinished playlist.
func (d *DB) SaveState(ctx context.Context, user int64, s *PlState) {
	if d.users == nil {
		return
	}
	c := d.users.Database().Collection("sessions")
	if s == nil {
		_, _ = c.DeleteOne(ctx, bson.M{"_id": user})
		return
	}
	_, _ = c.ReplaceOne(ctx, bson.M{"_id": user}, s, options.Replace().SetUpsert(true))
}

func (d *DB) LoadState(ctx context.Context, user int64) *PlState {
	if d.users == nil {
		return nil
	}
	var s PlState
	if d.users.Database().Collection("sessions").FindOne(ctx, bson.M{"_id": user}).Decode(&s) != nil {
		return nil
	}
	return &s
}

func (d *DB) AddCode(ctx context.Context, code string, days int) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("codes").InsertOne(ctx, bson.M{"_id": code, "days": days, "used": false})
	return err
}

// UseCode consumes a code once and returns its days (0 = invalid).
func (d *DB) UseCode(ctx context.Context, code string, user int64) int {
	if d.users == nil {
		return 0
	}
	var r struct {
		Days int `bson:"days"`
	}
	if d.users.Database().Collection("codes").FindOneAndUpdate(ctx, bson.M{"_id": code, "used": false},
		bson.M{"$set": bson.M{"used": true, "by": user}}).Decode(&r) != nil {
		return 0
	}
	return r.Days
}

// GetFile returns one of the user's own file records.
func (d *DB) GetFile(ctx context.Context, id int, user int64) (File, bool) {
	var f File
	if d.users == nil {
		return f, false
	}
	err := d.users.Database().Collection("files").FindOne(ctx, bson.M{"id": id, "user": user}).Decode(&f)
	return f, err == nil
}

func (d *DB) RenewFile(ctx context.Context, id int, link string, expires time.Time) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("files").UpdateOne(ctx, bson.M{"id": id},
		bson.M{"$set": bson.M{"link": link, "expires": expires, "reminded": false}})
	return err
}

// DuePremium returns plans ending within 24h that were not reminded, and marks them.
func (d *DB) DuePremium(ctx context.Context) []int64 {
	if d.users == nil {
		return nil
	}
	c := d.users.Database().Collection("premium")
	var out []int64
	for len(out) < 100 {
		var r struct {
			ID int64 `bson:"id"`
		}
		err := c.FindOneAndUpdate(ctx, bson.M{
			"until": bson.M{"$gt": time.Now(), "$lt": time.Now().Add(24 * time.Hour)},
			"$expr": bson.M{"$ne": bson.A{"$remindedFor", "$until"}},
		}, bson.A{bson.M{"$set": bson.M{"remindedFor": "$until"}}}).Decode(&r)
		if err != nil {
			break
		}
		out = append(out, r.ID)
	}
	return out
}

// DueFiles returns links ending within 24h that were not reminded, and marks them.
func (d *DB) DueFiles(ctx context.Context) []File {
	if d.users == nil {
		return nil
	}
	c := d.users.Database().Collection("files")
	var out []File
	for len(out) < 200 {
		var f File
		err := c.FindOneAndUpdate(ctx, bson.M{
			"expires":  bson.M{"$gt": time.Now(), "$lt": time.Now().Add(24 * time.Hour)},
			"reminded": bson.M{"$ne": true},
		}, bson.M{"$set": bson.M{"reminded": true}}).Decode(&f)
		if err != nil {
			break
		}
		out = append(out, f)
	}
	return out
}
