package mongodbshipping

import (
	"context"
	"regexp"

	"github.com/abolfazlnorzad/steve/pkg/errmsg"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	"go.mongodb.org/mongo-driver/bson"
)

// ExistsWithNameContaining reports whether any shipping method (active or not)
// has the given text in its name.
func (d DB) ExistsWithNameContaining(ctx context.Context, text string) (bool, error) {
	const op = "mongodbshipping.ExistsWithNameContaining"

	count, err := d.collection.CountDocuments(ctx, bson.M{"name": bson.M{"$regex": regexp.QuoteMeta(text)}})
	if err != nil {
		return false, richerror.New(op).WithWarpError(err).
			WithMessageKey(errmsg.ErrorMsgSomethingWentWrong).WithKind(richerror.KindUnexpected)
	}
	return count > 0, nil
}
