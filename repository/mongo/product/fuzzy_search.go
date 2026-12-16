package mongodbproduct

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
	"github.com/abolfazlnorzad/steve/pkg/fuzzy"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	productservice "github.com/abolfazlnorzad/steve/service/product"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	searchLimit       = 10
	fuzzyCandidateCap = 5000
	fuzzyMinimumScore = 0.5
)

// fuzzyFill tops up exact (regex) search hits with typo-tolerant matches so that a
// misspelled query still finds the product. Exact hits always come first.
func (d DB) fuzzyFill(ctx context.Context, q string, base bson.A, exact []entity.Product) []entity.Product {
	if len(exact) >= searchLimit {
		return exact
	}
	cur, err := d.collection.Find(ctx, bson.M{"is_published": true, "$and": base},
		options.Find().
			SetLimit(fuzzyCandidateCap).
			SetSort(bson.D{{Key: "created_at", Value: -1}}).
			SetProjection(bson.M{"name": 1, "en_title": 1, "slug": 1, "gallery": 1, "rating": 1, "is_published": 1, "is_second_hand": 1}))
	if err != nil {
		return exact
	}
	defer cur.Close(ctx)
	var all []entity.Product
	if err := cur.All(ctx, &all); err != nil {
		return exact
	}

	seen := make(map[string]struct{}, len(exact))
	for _, p := range exact {
		seen[p.ID] = struct{}{}
	}
	type scored struct {
		p entity.Product
		s float64
	}
	var hits []scored
	for _, p := range all {
		if _, ok := seen[p.ID]; ok {
			continue
		}
		if s := fuzzy.Score(q, p.Name, p.ENTitle, p.Slug); s >= fuzzyMinimumScore {
			hits = append(hits, scored{p, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].s > hits[j].s })
	for _, h := range hits {
		if len(exact) >= searchLimit {
			break
		}
		exact = append(exact, h.p)
	}
	return exact
}

// splitNameQuery removes the free-text "name" filter from f and returns it, so the
// list can be searched typo-tolerantly instead of with a plain regex.
func splitNameQuery(f commonparam.FilterRequest) (commonparam.FilterRequest, string) {
	q := ""
	out := commonparam.FilterRequest{}
	for _, item := range f.Filter {
		cp := make(map[string]any, len(item))
		for k, v := range item {
			if k == "name" {
				q = strings.TrimSpace(fmt.Sprintf("%v", v))
				continue
			}
			cp[k] = v
		}
		out.Filter = append(out.Filter, cp)
	}
	return out, q
}

const fuzzyListCap = 5000

// fuzzyList serves the paginated name search: a product matches when its name,
// English title or slug contains the query or is within typo distance of it.
func (d DB) fuzzyList(ctx context.Context, filter bson.M, q string, p commonparam.PaginationRequest) (productservice.ListResult, error) {
	const op = "mongodbproduct.fuzzyList"
	cur, err := d.collection.Find(ctx, filter, options.Find().
		SetLimit(fuzzyListCap).
		SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return productservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	defer cur.Close(ctx)
	var all []entity.Product
	if err := cur.All(ctx, &all); err != nil {
		return productservice.ListResult{}, richerror.New(op).WithWarpError(err).
			WithMessageKey("global.something_wrong").WithKind(richerror.KindUnexpected)
	}
	lq := strings.ToLower(q)
	matched := all[:0]
	for _, pr := range all {
		if strings.Contains(strings.ToLower(pr.Name), lq) || strings.Contains(strings.ToLower(pr.ENTitle), lq) ||
			strings.Contains(strings.ToLower(pr.Slug), lq) || fuzzy.Score(q, pr.Name, pr.ENTitle, pr.Slug) >= fuzzyMinimumScore {
			matched = append(matched, pr)
		}
	}
	total := int64(len(matched))
	off, end := int(p.GetOffset()), int(p.GetOffset()+p.GetPageSize())
	if off > len(matched) {
		off = len(matched)
	}
	if end > len(matched) {
		end = len(matched)
	}
	return productservice.ListResult{Products: matched[off:end], TotalCount: total}, nil
}

func filterByName(all []entity.Product, q string) []entity.Product {
	lq := strings.ToLower(q)
	out := all[:0]
	for _, pr := range all {
		if strings.Contains(strings.ToLower(pr.Name), lq) || strings.Contains(strings.ToLower(pr.ENTitle), lq) ||
			strings.Contains(strings.ToLower(pr.Slug), lq) || fuzzy.Score(q, pr.Name, pr.ENTitle, pr.Slug) >= fuzzyMinimumScore {
			out = append(out, pr)
		}
	}
	return out
}
