package mongodbredirect

import (
	"context"
	"errors"

	"github.com/abolfazlnorzad/steve/entity"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// FindByFrom returns the redirect for a source path; found=false (no error) when there is none.
func (d DB) FindByFrom(ctx context.Context, from string) (entity.Redirect, bool, error) {
	const op = "mongodbredirect.FindByFrom"
	var r entity.Redirect
	err := d.collection.FindOne(ctx, bson.M{"from_path": from}).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return r, false, nil
	}
	if err != nil {
		return r, false, richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	return r, true, nil
}
