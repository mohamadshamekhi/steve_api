package mongodbarticle

import (
	"context"
	"sort"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
	"github.com/abolfazlnorzad/steve/pkg/fuzzy"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	articleservice "github.com/abolfazlnorzad/steve/service/article"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	searchLimit       = 10
	fuzzyCandidateCap = 3000
	fuzzyMinimumScore = 0.5
)

// fuzzyFill tops up exact (regex) hits with typo-tolerant matches.
func (d DB) fuzzyFill(ctx context.Context, q string, base bson.A, exact []entity.Article) []entity.Article {
	if len(exact) >= searchLimit {
		return exact
	}
	cur, err := d.collection.Find(ctx, bson.M{"is_published": true, "$and": base},
		options.Find().
			SetLimit(fuzzyCandidateCap).
			SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return exact
	}
	defer cur.Close(ctx)
	var all []entity.Article
	if err := cur.All(ctx, &all); err != nil {
		return exact
	}

	seen := make(map[string]struct{}, len(exact))
	for _, a := range exact {
		seen[a.ID] = struct{}{}
	}
	type scored struct {
		a entity.Article
		s float64
	}
	var hits []scored
	for _, a := range all {
		if _, ok := seen[a.ID]; ok {
			continue
		}
		if s := fuzzy.Score(q, a.Title, a.Slug); s >= fuzzyMinimumScore {
			hits = append(hits, scored{a, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].s > hits[j].s })
	for _, h := range hits {
		if len(exact) >= searchLimit {
			break
		}
		exact = append(exact, h.a)
	}
	return exact
}

// fuzzyList serves the paginated title search (blog page): a title matches when it
// contains the query or is within typo distance of it.
func (d DB) fuzzyList(ctx context.Context, filter bson.M, q string, sortValue int, p commonparam.PaginationRequest) (articleservice.ListResult, error) {
	const op = "mongodbarticle.fuzzyList"
	cur, err := d.collection.Find(ctx, filter, options.Find().
		SetLimit(fuzzyListCap).
		SetSort(bson.D{{Key: "created_at", Value: sortValue}, {Key: "_id", Value: sortValue}}))
	if err != nil {
		return articleservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	defer cur.Close(ctx)
	var all []entity.Article
	if err := cur.All(ctx, &all); err != nil {
		return articleservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	lq := strings.ToLower(q)
	matched := all[:0]
	for _, a := range all {
		if strings.Contains(strings.ToLower(a.Title), lq) || fuzzy.Score(q, a.Title) >= fuzzyMinimumScore {
			matched = append(matched, a)
		}
	}
	total := int64(len(matched))
	off, lim := int(p.GetOffset()), int(p.GetPageSize())
	if off > len(matched) {
		off = len(matched)
	}
	end := off + lim
	if end > len(matched) {
		end = len(matched)
	}
	return articleservice.ListResult{Articles: matched[off:end], TotalCount: total}, nil
}

const fuzzyListCap = 3000
