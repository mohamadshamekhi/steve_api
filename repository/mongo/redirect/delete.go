package mongodbredirect

import (
	"context"

	"github.com/abolfazlnorzad/steve/pkg/richerror"
	"go.mongodb.org/mongo-driver/bson"
)

func (d DB) Delete(ctx context.Context, id string) error {
	const op = "mongodbredirect.Delete"
	res, err := d.collection.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	if res.DeletedCount == 0 {
		return richerror.New(op).WithKind(richerror.KindNotFound).WithMessageKey("global.not-found")
	}
	return nil
}
