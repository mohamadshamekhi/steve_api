// Package fuzzysearch makes Mongo list searches typo-tolerant: it picks the ids of
// the documents whose text fields contain the query or are within typo distance of
// it, so callers only swap their regex condition for an `_id $in` condition and keep
// their own counting, sorting and pagination.
package fuzzysearch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/abolfazlnorzad/steve/pkg/fuzzy"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	candidateCap = 5000
	minScore     = 0.5
)

// Condition returns a filter condition matching documents of col (restricted by base)
// whose given fields match q. If the lookup fails it falls back to a plain regex.
func Condition(ctx context.Context, col *mongo.Collection, base bson.M, q string, fields ...string) bson.M {
	q = strings.TrimSpace(q)
	proj := bson.M{}
	for _, f := range fields {
		proj[f] = 1
	}
	if base == nil {
		base = bson.M{}
	}
	cur, err := col.Find(ctx, base, options.Find().SetProjection(proj).SetLimit(candidateCap))
	if err == nil {
		defer cur.Close(ctx)
		var docs []bson.M
		if err = cur.All(ctx, &docs); err == nil {
			lq := strings.ToLower(q)
			ids := bson.A{}
			for _, d := range docs {
				texts := make([]string, 0, len(fields))
				hit := false
				for _, f := range fields {
					v, ok := d[f]
					if !ok || v == nil {
						continue
					}
					s := fmt.Sprintf("%v", v)
					texts = append(texts, s)
					if strings.Contains(strings.ToLower(s), lq) {
						hit = true
					}
				}
				if hit || fuzzy.Score(q, texts...) >= minScore {
					ids = append(ids, d["_id"])
				}
			}
			return bson.M{"_id": bson.M{"$in": ids}}
		}
	}
	or := make(bson.A, 0, len(fields))
	for _, f := range fields {
		or = append(or, bson.M{f: bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}})
	}
	return bson.M{"$or": or}
}

// AddAnd appends cond to filter["$and"], keeping any conditions already there.
func AddAnd(filter bson.M, cond bson.M) {
	switch v := filter["$and"].(type) {
	case nil:
		filter["$and"] = bson.A{cond}
	case bson.A:
		filter["$and"] = append(v, cond)
	case []bson.M:
		filter["$and"] = append(v, cond)
	default:
		filter["$and"] = bson.A{v, cond}
	}
}
