package mongodbredirect

import (
	"context"

	"github.com/abolfazlnorzad/steve/entity"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (d DB) All(ctx context.Context) ([]entity.Redirect, error) {
	const op = "mongodbredirect.All"
	cur, err := d.collection.Find(ctx, bson.M{}, options.Find().SetSort(bson.M{"created_at": -1}).SetLimit(5000))
	if err != nil {
		return nil, richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	out := []entity.Redirect{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	return out, nil
}

// RetargetTo points every redirect that ends at `oldTo` to `newTo`, so chains never form.
func (d DB) RetargetTo(ctx context.Context, oldTo, newTo string) error {
	const op = "mongodbredirect.RetargetTo"
	if _, err := d.collection.UpdateMany(ctx, bson.M{"to_path": oldTo}, bson.M{"$set": bson.M{"to_path": newTo}}); err != nil {
		return richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	return nil
}
