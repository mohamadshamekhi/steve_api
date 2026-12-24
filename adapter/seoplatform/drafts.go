package seoplatform

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/abolfazlnorzad/steve/entity"
	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	"github.com/oklog/ulid/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const maxSlug = 80

// CreateDraft stores an unpublished article for a person to finish and publish in the backoffice.
//
// The article's id is derived from the idempotency key, so the same key can never make a second article, not even
// after a restart or from two requests at once. An article has one title that is also its heading, so d.H1 is not used.
func (r *Resources) CreateDraft(ctx context.Context, d seo.Draft, idempotencyKey string) (string, *string, error) {
	if d.Type != seo.Article {
		return "", nil, fmt.Errorf("draft of a %s: %w", d.Type, seo.ErrUnsupported)
	}
	title, meta := strings.TrimSpace(d.Title), ""
	if d.MetaDescription != nil {
		meta = strings.TrimSpace(*d.MetaDescription)
	}
	body := sanitizeDraft(d.BodyHTML)
	if !plainText(title, maxTitle) || !plainText(meta, maxMeta) || !utf8.ValidString(d.BodyHTML) || body == "" {
		return "", nil, fmt.Errorf("draft: %w", seo.ErrInvalid)
	}

	sum := sha256.Sum256([]byte("seo-draft:" + idempotencyKey))
	id := ulid.ULID(sum[:16]).String()
	articles := r.db.Collection(kinds[seo.Article].collection)
	exists := func() (bool, error) {
		n, err := articles.CountDocuments(ctx, bson.M{"_id": id})
		return n > 0, err
	}
	if ok, err := exists(); err != nil || ok {
		return id, r.editURL(id), err
	}

	author, err := r.author(ctx)
	if err != nil {
		return "", nil, err
	}
	now := r.now()
	a := entity.Article{ID: id, Title: title, Slug: slugify(title), Body: body, MetaDescription: meta, Tags: []string{},
		BackOfficeID: author, CreatedAt: now, UpdatedAt: now}
	if a.Slug == "" {
		a.Slug = "draft-" + strings.ToLower(id[:8])
	}
	_, err = articles.InsertOne(ctx, a)
	if mongo.IsDuplicateKeyError(err) {
		// the same key at the same moment, or another article already has this slug
		if ok, xErr := exists(); xErr != nil || ok {
			return id, r.editURL(id), xErr
		}
		a.Slug += "-" + strings.ToLower(id[:8])
		_, err = articles.InsertOne(ctx, a)
	}
	if err != nil {
		return "", nil, err
	}
	return id, r.editURL(id), nil
}

func (r *Resources) editURL(id string) *string {
	if r.adminURL == "" {
		return nil
	}
	s := r.adminURL + "/dashboard/blog/edit/" + id
	return &s
}

// author is the backoffice user the draft is filed under. Every article needs an existing one: the backoffice list
// fails as a whole when it cannot load an author. The newest article's author is used, or else any active user.
func (r *Resources) author(ctx context.Context) (string, error) {
	users := r.db.Collection("backofficeUsers")
	var last struct {
		Author string `bson:"back_office_id"`
	}
	err := r.db.Collection("articles").FindOne(ctx, bson.M{"back_office_id": bson.M{"$nin": bson.A{nil, ""}}},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetProjection(bson.M{"back_office_id": 1})).Decode(&last)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return "", err
	}
	if last.Author != "" {
		n, err := users.CountDocuments(ctx, bson.M{"_id": last.Author})
		if err != nil {
			return "", err
		}
		if n > 0 {
			return last.Author, nil
		}
	}
	var u struct {
		ID string `bson:"_id"`
	}
	if err := users.FindOne(ctx, bson.M{"is_active": true}, options.FindOne().SetSort(bson.D{{Key: "_id", Value: 1}})).Decode(&u); err != nil {
		return "", fmt.Errorf("seoplatform: no backoffice user to file the draft under: %w", err)
	}
	return u.ID, nil
}

// slugify makes a storefront slug the way Steve's articles have them: Persian or Latin words joined by hyphens.
func slugify(s string) string {
	var b strings.Builder
	n, gap := 0, false
	for _, c := range strings.ToLower(s) {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			gap = !unicode.IsMark(c) && n > 0 || gap
			continue
		}
		if gap {
			if n >= maxSlug-1 {
				break
			}
			b.WriteByte('-')
			n, gap = n+1, false
		}
		if n >= maxSlug {
			break
		}
		b.WriteRune(c)
		n++
	}
	return b.String()
}

// plainText: valid, within limit characters, and without control characters.
func plainText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}
