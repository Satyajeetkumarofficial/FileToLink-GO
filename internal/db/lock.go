package db

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// SetPass sets or clears (empty) the password of the user's own file.
func (d *DB) SetPass(ctx context.Context, id int, user int64, passHash string) bool {
	if d.users == nil {
		return false
	}
	r, err := d.users.Database().Collection("files").UpdateOne(ctx,
		bson.M{"id": id, "user": user}, bson.M{"$set": bson.M{"pass": passHash}})
	return err == nil && r.MatchedCount > 0
}

// FilePass returns the stored password hash ("" = not locked).
func (d *DB) FilePass(ctx context.Context, id int) (string, error) {
	if d.users == nil {
		return "", nil
	}
	var r struct {
		Pass string `bson:"pass"`
	}
	err := d.users.Database().Collection("files").FindOne(ctx, bson.M{"id": id}).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return r.Pass, err
}

// OwnsFile reports whether the file belongs to the user.
func (d *DB) OwnsFile(ctx context.Context, id int, user int64) bool {
	if d.users == nil {
		return false
	}
	n, err := d.users.Database().Collection("files").CountDocuments(ctx, bson.M{"id": id, "user": user})
	return err == nil && n > 0
}
