package mongodbbackoffice

import (
	"context"
	"fmt"
	"github.com/abolfazlnorzad/steve/pkg/fuzzysearch"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	backofficeservice "github.com/abolfazlnorzad/steve/service/backoffice"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (d DB) AllBackoffice(ctx context.Context, f commonparam.FilterRequest, p commonparam.PaginationRequest) (backofficeservice.ListResult, error) {
	const op = "mongodbbackoffice.AllBackoffice"
	filter := bson.M{
		"deleted_at": bson.M{"$exists": false},
	}
	searches := map[string]string{}
	for _, f := range f.Filter {
		for key, value := range f {
			if key == "phone_number" {
				searches[key] = fmt.Sprintf("%v", value)
			} else {
				filter[key] = value
			}
		}
	}
	for field, q := range searches {
		if strings.TrimSpace(q) != "" {
			fuzzysearch.AddAnd(filter, fuzzysearch.Condition(ctx, d.collection, bson.M{"deleted_at": bson.M{"$exists": false}}, q, field))
		}
	}
	totalCount, err := d.collection.CountDocuments(ctx, filter)
	if err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}

	offset := p.GetOffset()
	limit := p.GetPageSize()
	findOptions := options.Find().
		SetSkip(int64(offset)).
		SetLimit(int64(limit)).
		SetSort(bson.D{{Key: "created_at", Value: -1}})

	cursor, err := d.collection.Find(ctx, filter, findOptions)
	if err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	defer cursor.Close(ctx)
	var backoffice []entity.BackOffice
	if err := cursor.All(ctx, &backoffice); err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	return backofficeservice.ListResult{
		Backoffice: backoffice,
		TotalCount: totalCount,
	}, nil
}

func (d DB) AllSuperUserBackOffices(ctx context.Context) (backofficeservice.ListResult, error) {
	const op = "mongodbbackoffice.AllSuperUserBackOffices"

	filter := bson.M{
		"roles":      "super_admin",
		"deleted_at": bson.M{"$exists": false},
	}

	findOptions := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}})

	totalCount, err := d.collection.CountDocuments(ctx, filter)
	if err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).
			WithWarpError(err).
			WithMessageKey("global.something_wrong").
			WithKind(richerror.KindUnexpected)
	}

	cursor, err := d.collection.Find(ctx, filter, findOptions)
	if err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).
			WithWarpError(err).
			WithMessageKey("global.something_wrong").
			WithKind(richerror.KindUnexpected)
	}
	defer cursor.Close(ctx)

	var backoffice []entity.BackOffice
	if err := cursor.All(ctx, &backoffice); err != nil {
		return backofficeservice.ListResult{}, richerror.New(op).
			WithWarpError(err).
			WithMessageKey("global.something_wrong").
			WithKind(richerror.KindUnexpected)
	}

	return backofficeservice.ListResult{
		Backoffice: backoffice,
		TotalCount: totalCount,
	}, nil
}
