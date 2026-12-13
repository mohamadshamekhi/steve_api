package entity

import (
	"time"

	"github.com/oklog/ulid/v2"
)

// Redirect is a permanent (301) or temporary (302) redirect from one storefront path to another,
// e.g. when two pages are merged. The storefront resolves unknown paths through it.
type Redirect struct {
	ID         string    `bson:"_id" json:"id"`
	FromPath   string    `bson:"from_path" json:"from_path"`
	ToPath     string    `bson:"to_path" json:"to_path"`
	StatusCode int       `bson:"status_code" json:"status_code"`
	CreatedAt  time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt  time.Time `bson:"updated_at" json:"updated_at"`
}

func (r *Redirect) BeforeCreate() {
	r.ID = ulid.Make().String()
	now := time.Now()
	r.CreatedAt = now
	r.UpdatedAt = now
}
