package db

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

// Quality is one file of a quality playlist.
type Quality struct {
	Q     string `bson:"q"`
	Msg   int    `bson:"msg"`
	Watch string `bson:"watch"`
	Down  string `bson:"down"`
	Size  string `bson:"size"`
	Name  string `bson:"name"`
	Bytes int64  `bson:"bytes"`
	Dur   int    `bson:"dur"`
	Tags    string `bson:"tags"`
	Qual    string `bson:"qual"`
	Season  int    `bson:"season"`
	Episode int    `bson:"episode"`
	List    bool   `bson:"list"`
	Ep    bool   `bson:"ep"` // batch episode, not a quality
}

// SavePlaylist stores a playlist under its token.
func (d *DB) SavePlaylist(ctx context.Context, token string, user int64, items []Quality, expires time.Time) error {
	if d.users == nil {
		return nil
	}
	_, err := d.users.Database().Collection("playlists").InsertOne(ctx,
		bson.M{"_id": token, "user": user, "items": items, "expires": expires})
	return err
}

// Playlist returns the items of a playlist (nil if unknown).
func (d *DB) Playlist(ctx context.Context, token string) []Quality {
	if d.users == nil {
		return nil
	}
	var r struct {
		Items []Quality `bson:"items"`
	}
	if err := d.users.Database().Collection("playlists").FindOne(ctx, bson.M{"_id": token}).Decode(&r); err != nil {
		return nil
	}
	return r.Items
}
