package mongodbshipping

import (
	"context"

	"github.com/abolfazlnorzad/steve/entity"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	"go.mongodb.org/mongo-driver/bson"
)

// BackfillPricing gives methods created before is_free / is_post_pay existed
// the meaning the storefront used to derive from their name and price: names
// with «پس کرایه» or «باربری» are post-pay, and the other zero-cost ones were
// free for Sari only. Methods that already have the fields are left alone.
func (d DB) BackfillPricing(ctx context.Context) error {
	const op = "mongodbshipping.BackfillPricing"
	legacy := func(extra bson.M) bson.M {
		extra["is_free"] = bson.M{"$exists": false}
		return extra
	}
	steps := []struct{ filter, set bson.M }{
		{
			legacy(bson.M{"name": bson.M{"$regex": "پس[\\s‌]*کرایه|" + entity.FreightKeyword}}),
			bson.M{"is_free": false, "is_post_pay": true},
		},
		{
			legacy(bson.M{"cost": 0}),
			bson.M{
				"is_free": true, "is_post_pay": false,
				"free_scope":  entity.ShippingFreeScopeCities,
				"free_cities": []entity.ShippingCity{{Province: "مازندران", City: "ساری"}},
			},
		},
		{legacy(bson.M{}), bson.M{"is_free": false, "is_post_pay": false}},
	}
	for _, s := range steps {
		if _, err := d.collection.UpdateMany(ctx, s.filter, bson.M{"$set": s.set}); err != nil {
			return richerror.New(op).WithWarpError(err).WithKind(richerror.KindUnexpected)
		}
	}
	return nil
}
