package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

// Duplicate returns the user's still valid link for the same Telegram file.
func (d *DB) Duplicate(ctx context.Context, user, media int64) (File, bool) {
	var f File
	if d.users == nil {
		return f, false
	}
	err := d.users.Database().Collection("files").FindOne(ctx,
		bson.M{"user": user, "media": media, "expires": bson.M{"$gt": time.Now()}}).Decode(&f)
	return f, err == nil
}

// OwnedPlaylist returns the items of the user's own playlist.
func (d *DB) OwnedPlaylist(ctx context.Context, token string, user int64) []Quality {
	if d.users == nil {
		return nil
	}
	var r struct {
		Items []Quality `bson:"items"`
	}
	if d.users.Database().Collection("playlists").FindOne(ctx, bson.M{"_id": token, "user": user}).Decode(&r) != nil {
		return nil
	}
	return r.Items
}

func (d *DB) UpdatePlaylist(ctx context.Context, token string, items []Quality, expires time.Time) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("playlists").UpdateOne(ctx, bson.M{"_id": token},
		bson.M{"$set": bson.M{"items": items, "expires": expires}})
	return err
}
