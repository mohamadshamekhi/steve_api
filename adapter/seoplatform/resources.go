// Package seoplatform connects Steve to the SEO platform (seo.stevemobile.com) through Integration Protocol v1.
//
// The platform reads published products, articles and categories, and, after a person approves a change in the
// platform, may set a product's or category's SEO title and SEO description, an article's meta description, or the
// body of a product or an article. It can also leave an unpublished article draft in the backoffice (drafts.go).
// Nothing else is writable: names, slugs, prices, publishing and anything about customers stay out of reach.
package seoplatform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abolfazlnorzad/steve/entity"
	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Longest values the platform may write, in characters.
const (
	maxTitle = 120
	maxMeta  = 320
	maxBody  = 500_000
)

const bodyField = "body_html"

// kind describes one resource type: its collection, its storefront path and which bson keys hold each field.
type kind struct {
	collection string
	path       string // storefront path before the slug
	title      string // bson key of the title the platform reads ("" = none)
	meta       string
	h1         string
	body       string
	writable   map[string]string // protocol field -> bson key the platform may set
	extra      bson.M            // published-only conditions besides the shared ones
}

var kinds = map[seo.ResourceType]kind{
	seo.Product: {
		collection: "products", path: "/product/", title: "seo_title", meta: "seo_description", h1: "name", body: "description",
		writable: map[string]string{"title": "seo_title", "meta_description": "seo_description", bodyField: "description"},
		extra: bson.M{"$or": bson.A{
			bson.M{"sales_channels": bson.M{"$exists": false}},
			bson.M{"sales_channels": bson.M{"$size": 0}},
			bson.M{"sales_channels": entity.SalesChannelWebsite},
		}},
	},
	seo.Category: {
		collection: "categories", path: "/product/category/", title: "seo_title", meta: "seo_description", h1: "name", body: "description",
		// the storefront shows a category's description as plain text, so HTML must not be written there
		writable: map[string]string{"title": "seo_title", "meta_description": "seo_description"},
	},
	seo.Article: {
		// An article's title is also its heading and its name in every list, so the title is not writable.
		collection: "articles", path: "/blog/", title: "title", meta: "meta_description", h1: "title", body: "body",
		writable: map[string]string{"meta_description": "meta_description", bodyField: "body"},
		extra:    bson.M{"is_published": true},
	},
}

// ResourceTypes are the types Steve exposes.
var ResourceTypes = []seo.ResourceType{seo.Product, seo.Article, seo.Category}

// Resources implements seo.Resources, seo.Updater, seo.FieldPolicy and seo.Drafter over Steve's Mongo database.
type Resources struct {
	db       *mongo.Database
	siteURL  string
	adminURL string
	now      func() time.Time
}

// NewResources reads from db; siteURL is the storefront origin, e.g. https://stevemobile.com, and adminURL the
// backoffice origin ("" = drafts get no edit link).
func NewResources(db *mongo.Database, siteURL, adminURL string) *Resources {
	return &Resources{db: db, siteURL: strings.TrimRight(siteURL, "/"), adminURL: strings.TrimRight(adminURL, "/"), now: time.Now}
}

// doc holds the fields read from any of the three collections.
type doc struct {
	ID        string    `bson:"_id"`
	Slug      string    `bson:"slug"`
	UpdatedAt time.Time `bson:"updated_at"`
	raw       bson.M
}

func (r *Resources) published(k kind, more bson.M) bson.M {
	conds := bson.A{
		bson.M{"$or": bson.A{bson.M{"deleted_at": bson.M{"$exists": false}}, bson.M{"deleted_at": nil}, bson.M{"deleted_at": time.Time{}}}},
	}
	if k.collection == "products" {
		conds = append(conds, bson.M{"is_published": true})
	}
	if k.extra != nil {
		conds = append(conds, k.extra)
	}
	for key, v := range more {
		conds = append(conds, bson.M{key: v})
	}
	return bson.M{"$and": conds}
}

func (k kind) projection() bson.M {
	p := bson.M{"_id": 1, "slug": 1, "updated_at": 1}
	for _, f := range []string{k.title, k.meta, k.h1, k.body, "name"} {
		if f != "" {
			p[f] = 1
		}
	}
	return p
}

func decode(cur interface{ Decode(any) error }) (*doc, error) {
	var m bson.M
	if err := cur.Decode(&m); err != nil {
		return nil, err
	}
	d := &doc{raw: m}
	d.ID, _ = m["_id"].(string)
	d.Slug, _ = m["slug"].(string)
	if dt, ok := m["updated_at"].(interface{ Time() time.Time }); ok {
		d.UpdatedAt = dt.Time()
	}
	return d, nil
}

func (d *doc) str(key string) string {
	if key == "" {
		return ""
	}
	s, _ := d.raw[key].(string)
	return s
}

func ptr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func (r *Resources) summary(t seo.ResourceType, k kind, d *doc) seo.ResourceSummary {
	title := d.str(k.title)
	if title == "" {
		title = d.str("name")
	}
	var updated *string
	if !d.UpdatedAt.IsZero() {
		s := d.UpdatedAt.UTC().Format(time.RFC3339)
		updated = &s
	}
	return seo.ResourceSummary{ID: d.ID, Type: t, URL: r.siteURL + k.path + url.PathEscape(d.Slug), Title: ptr(title), UpdatedAt: updated}
}

func (r *Resources) resource(t seo.ResourceType, k kind, d *doc) *seo.Resource {
	f := seo.Fields{
		Title: ptr(d.str(k.title)), MetaDescription: ptr(d.str(k.meta)), H1: ptr(d.str(k.h1)), BodyHTML: ptr(d.str(k.body)),
		Status: "published",
	}
	return &seo.Resource{ResourceSummary: r.summary(t, k, d), Version: version(f), Fields: f}
}

// version changes whenever a field the platform reads changes, and only then: stock and price edits also move
// updated_at, and must not make an approved SEO change fail as a conflict.
func version(f seo.Fields) string {
	b, _ := json.Marshal([]*string{f.Title, f.MetaDescription, f.H1, f.BodyHTML})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

func (r *Resources) List(ctx context.Context, t seo.ResourceType, cursor string, limit int) (seo.ResourceList, error) {
	k, ok := kinds[t]
	if !ok {
		return seo.ResourceList{Items: []seo.ResourceSummary{}}, nil
	}
	more := bson.M{}
	if cursor != "" {
		more["_id"] = bson.M{"$gt": cursor}
	}
	opts := options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(limit) + 1).
		SetProjection(bson.M{"_id": 1, "slug": 1, "updated_at": 1, "name": 1, k.title: 1})
	cur, err := r.db.Collection(k.collection).Find(ctx, r.published(k, more), opts)
	if err != nil {
		return seo.ResourceList{}, err
	}
	defer cur.Close(ctx)
	out := seo.ResourceList{Items: []seo.ResourceSummary{}}
	for cur.Next(ctx) {
		d, err := decode(cur)
		if err != nil {
			return seo.ResourceList{}, err
		}
		if len(out.Items) == limit {
			next := out.Items[len(out.Items)-1].ID
			out.NextCursor = &next
			break
		}
		out.Items = append(out.Items, r.summary(t, k, d))
	}
	return out, cur.Err()
}

func (r *Resources) load(ctx context.Context, k kind, id string) (*doc, error) {
	res := r.db.Collection(k.collection).FindOne(ctx, r.published(k, bson.M{"_id": id}), options.FindOne().SetProjection(k.projection()))
	if errors.Is(res.Err(), mongo.ErrNoDocuments) {
		return nil, nil
	}
	if res.Err() != nil {
		return nil, res.Err()
	}
	return decode(res)
}

func (r *Resources) Get(ctx context.Context, t seo.ResourceType, id string) (*seo.Resource, error) {
	k, ok := kinds[t]
	if !ok {
		return nil, nil
	}
	d, err := r.load(ctx, k, id)
	if err != nil || d == nil {
		return nil, err
	}
	return r.resource(t, k, d), nil
}

// CheckChange refuses fields Steve does not let the platform write and values the storefront should not show.
func (r *Resources) CheckChange(t seo.ResourceType, fields seo.ChangeFields) error {
	k, ok := kinds[t]
	if !ok {
		return seo.ErrUnsupported
	}
	for name, v := range fields {
		if _, ok := k.writable[name]; !ok {
			return fmt.Errorf("%s on %s: %w", name, t, seo.ErrUnsupported)
		}
		if name == bodyField {
			// a page's text is replaced, never emptied; Update also refuses new scripts and embeds
			if v == nil || strings.TrimSpace(*v) == "" || !utf8.ValidString(*v) || len(*v) > maxBody {
				return fmt.Errorf("%s: %w", name, seo.ErrInvalid)
			}
			continue
		}
		if v == nil {
			continue
		}
		limit := maxMeta
		if name == "title" {
			limit = maxTitle
		}
		if !plainText(*v, limit) {
			return fmt.Errorf("%s: %w", name, seo.ErrInvalid)
		}
	}
	return nil
}

// Update writes the approved values only if the fields still hold what the platform saw (baseVersion), in one
// conditional update, and moves updated_at so the storefront and the sitemap pick the change up.
func (r *Resources) Update(ctx context.Context, t seo.ResourceType, id string, fields seo.ChangeFields, baseVersion string) (string, error) {
	if err := r.CheckChange(t, fields); err != nil {
		return "", err
	}
	k := kinds[t]
	d, err := r.load(ctx, k, id)
	if err != nil {
		return "", err
	}
	if d == nil {
		return "", seo.ErrNotFound
	}
	if r.resource(t, k, d).Version != baseVersion {
		return "", seo.ErrConflict
	}
	if v := fields[bodyField]; v != nil && addsActive(d.str(k.body), *v) {
		return "", fmt.Errorf("%s adds a script, an embed or an event handler: %w", bodyField, seo.ErrInvalid)
	}
	match := bson.M{"_id": id}
	set := bson.M{"updated_at": r.now()}
	unset := bson.M{}
	for name, v := range fields {
		key := k.writable[name]
		if old := d.str(key); old == "" {
			match[key] = bson.M{"$in": bson.A{nil, ""}}
		} else {
			match[key] = old
		}
		if v == nil || strings.TrimSpace(*v) == "" {
			unset[key] = ""
			d.raw[key] = ""
		} else {
			set[key] = strings.TrimSpace(*v)
			d.raw[key] = strings.TrimSpace(*v)
		}
	}
	upd := bson.M{"$set": set}
	if len(unset) > 0 {
		upd["$unset"] = unset
	}
	res, err := r.db.Collection(k.collection).UpdateOne(ctx, r.published(k, match), upd)
	if err != nil {
		return "", err
	}
	if res.MatchedCount == 0 {
		return "", seo.ErrConflict
	}
	return r.resource(t, k, d).Version, nil
}
