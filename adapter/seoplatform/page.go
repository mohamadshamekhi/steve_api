package seoplatform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	redirectservice "github.com/abolfazlnorzad/steve/service/redirect"
	"github.com/oklog/ulid/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// The protocol v1.1 fields that are not text: a redirect, the sitemap switch and publication.
const (
	schemaField   = "schema_jsonld"
	redirectField = "redirect_to"
	sitemapField  = "sitemap"
	statusField   = "status"

	include, exclude = "include", "exclude"
	published, draft = "published", "draft"

	schemaKey    = "seo_schema"
	excludedKey  = "sitemap_excluded"
	publishedKey = "is_published"
	coverKey     = "media_id"

	maxSchema   = 50_000
	maxRedirect = 500
)

// Every resource type has these; only an article can be published or unpublished here (see kinds).
var pageFields = map[string]bool{schemaField: true, redirectField: true, sitemapField: true}

func invalid(field, why string) error {
	return fmt.Errorf("%s %s: %w", field, why, seo.ErrInvalid)
}

// checkPageField holds Steve's own rules; the SDK checks the protocol's (valid JSON-LD, same host, known values).
func checkPageField(t seo.ResourceType, field string, v *string) error {
	switch field {
	case schemaField:
		if v == nil {
			return nil
		}
		if len(*v) > maxSchema {
			return invalid(field, "is too long")
		}
		// the storefront prints a product's price and stock itself; a stored copy would go stale and contradict it
		if t == seo.Product && hasType(*v, "Product", "ProductGroup") {
			return invalid(field, "must not describe the product itself")
		}
	case redirectField:
		if v == nil {
			return nil
		}
		u, err := url.Parse(*v)
		if err != nil || len(*v) > maxRedirect {
			return invalid(field, "is not a valid address")
		}
		if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return invalid(field, "cannot hold a query or a fragment") // redirects are stored by path
		}
	}
	return nil
}

// hasType reports whether a top-level object, or a member of its @graph, has one of the schema.org types.
func hasType(raw string, types ...string) bool {
	var j any
	if json.Unmarshal([]byte(raw), &j) != nil {
		return false // the SDK refuses it
	}
	var walk func(v any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case []any:
			for _, it := range x {
				if walk(it) {
					return true
				}
			}
		case map[string]any:
			names, ok := x["@type"].([]any)
			if !ok {
				names = []any{x["@type"]}
			}
			for _, n := range names {
				s, _ := n.(string)
				s = s[strings.LastIndexAny(s, "/:#")+1:]
				for _, want := range types {
					if s == want {
						return true
					}
				}
			}
			return walk(x["@graph"])
		}
		return false
	}
	return walk(j)
}

func (r *Resources) redirects() *mongo.Collection { return r.db.Collection("redirects") }

// pagePath is the key a page's redirect is stored under, the way the backoffice stores it.
func (k kind) pagePath(slug string) string {
	return redirectservice.Normalize((&url.URL{Path: k.path + slug}).EscapedPath())
}

func (r *Resources) findRedirect(ctx context.Context, from string) (*entity.Redirect, error) {
	var x entity.Redirect
	err := r.redirects().FindOne(ctx, bson.M{"from_path": from}).Decode(&x)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// redirectTo is the page's permanent redirect as an address path, or nil.
func (d *doc) redirectTo() *string {
	if d.redirect == nil || d.redirect.StatusCode == 302 {
		return nil
	}
	return ptr((&url.URL{Path: d.redirect.ToPath}).EscapedPath())
}

// updateRedirect sets or removes the page's permanent redirect, only if it is still the one that was read.
// The storefront follows it (middleware) from the same collection the backoffice's redirects live in.
func (r *Resources) updateRedirect(ctx context.Context, k kind, d *doc, v *string) error {
	from, old := k.pagePath(d.Slug), d.redirect
	if old != nil && old.StatusCode == 302 {
		return invalid(redirectField, "replaces a temporary redirect made by a person")
	}
	if v == nil {
		if old == nil {
			return nil
		}
		res, err := r.redirects().DeleteOne(ctx, bson.M{"_id": old.ID, "to_path": old.ToPath, "status_code": old.StatusCode})
		if err == nil && res.DeletedCount == 0 {
			err = seo.ErrConflict
		}
		d.redirect = nil
		return err
	}

	target, err := (&url.URL{Path: from}).Parse(*v) // like a browser, and the SDK's own check, resolve it
	if err != nil {
		return invalid(redirectField, "is not a valid address")
	}
	to := redirectservice.Normalize("/" + strings.TrimLeft(target.EscapedPath(), "/"))
	if to == from {
		return invalid(redirectField, "cannot point to the page itself")
	}
	// one hop only: a target that itself moves on would make a chain or a loop
	if next, err := r.findRedirect(ctx, to); err != nil {
		return err
	} else if next != nil {
		return invalid(redirectField, "points to an address that is itself redirected")
	}
	now := r.now()
	if old != nil {
		res, err := r.redirects().UpdateOne(ctx, bson.M{"_id": old.ID, "to_path": old.ToPath, "status_code": old.StatusCode},
			bson.M{"$set": bson.M{"to_path": to, "updated_at": now}})
		if err != nil {
			return err
		}
		if res.MatchedCount == 0 {
			return seo.ErrConflict
		}
		old.ToPath = to
		return nil
	}
	// the id comes from the path, so two writes at once cannot store two redirects for one page
	sum := sha256.Sum256([]byte("seo-redirect:" + from))
	x := entity.Redirect{ID: ulid.ULID(sum[:16]).String(), FromPath: from, ToPath: to, StatusCode: 301, CreatedAt: now, UpdatedAt: now}
	res, err := r.redirects().UpdateOne(ctx, bson.M{"from_path": from}, bson.M{"$setOnInsert": x}, options.Update().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) || (err == nil && res.UpsertedCount == 0) {
		return seo.ErrConflict
	}
	if err != nil {
		return err
	}
	d.redirect = &x
	return nil
}
