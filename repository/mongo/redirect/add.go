package mongodbredirect

import (
	"context"

	"github.com/abolfazlnorzad/steve/entity"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
)

func (d DB) Create(ctx context.Context, r entity.Redirect) (entity.Redirect, error) {
	const op = "mongodbredirect.Create"
	r.BeforeCreate()
	if _, err := d.collection.InsertOne(ctx, r); err != nil {
		return r, richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
	}
	return r, nil
}
