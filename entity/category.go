package entity

import (
	"time"

	"github.com/oklog/ulid/v2"
)

type Category struct {
	ID             string     `bson:"_id"`
	Name           string     `bson:"name"`
	Slug           string     `bson:"slug"`
	Description    string     `bson:"description,omitempty"`
	SeoTitle       string     `bson:"seo_title,omitempty"`
	SeoDescription string     `bson:"seo_description,omitempty"`
	MediaID        string     `bson:"media_id"`
	ParentID       string     `bson:"parent_id,omitempty"`
	Ancestors      []Ancestor `bson:"ancestors,omitempty"`
	Level          int        `bson:"level"`
	AttributeSetID string     `bson:"attribute_set_id,omitempty"`
	CreatedAt      time.Time  `bson:"created_at"`
	UpdatedAt      time.Time  `bson:"updated_at"`
	DeletedAt      time.Time  `bson:"deleted_at,omitempty"`
	// Written by the SEO platform (adapter/seoplatform): extra schema.org JSON-LD for the page, and whether the page
	// is left out of sitemap.xml.
	SeoSchema       string `bson:"seo_schema,omitempty"`
	SitemapExcluded bool   `bson:"sitemap_excluded,omitempty"`
}

type Ancestor struct {
	ID    string `bson:"_id"`
	Name  string `bson:"name"`
	Slug  string `bson:"slug"`
	Level int    `bson:"level"`
}

func (c *Category) BeforeCreate() {
	c.ID = ulid.Make().String()
	now := time.Now()
	c.CreatedAt = now
	c.UpdatedAt = now
}
