package seoplatform

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var scriptish = regexp.MustCompile(`(?i)</?script|<!--`)

// checkValue holds the rules of the four v1.1 fields (the same ones the platform applies before it sends a change).
// It returns ErrInvalid (wrapped) for a value the site must not store. Other fields are the site's own business.
func checkValue(field string, v *string, pageURL string) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s %s", ErrInvalid, field, why) }
	switch field {
	case "schema_jsonld":
		if v == nil {
			return nil // removes the structured data
		}
		var j any
		if err := json.Unmarshal([]byte(*v), &j); err != nil {
			return bad("is not valid JSON")
		}
		items, ok := j.([]any)
		if !ok {
			items = []any{j}
		}
		if len(items) == 0 || len(items) > 10 || scriptish.MatchString(*v) {
			return bad("is not acceptable structured data")
		}
		for _, it := range items {
			o, ok := it.(map[string]any)
			if !ok {
				return bad("must be a JSON-LD object")
			}
			_, typed := o["@type"]
			_, graph := o["@graph"].([]any)
			ctx, _ := json.Marshal(o["@context"])
			if (!typed && !graph) || !strings.Contains(string(ctx), "schema.org") {
				return bad("needs @context (schema.org) and @type")
			}
		}
	case "redirect_to":
		if v == nil {
			return nil // removes the redirect
		}
		page, err := url.Parse(pageURL)
		if err != nil || strings.HasPrefix(*v, "//") {
			return bad("is not a valid address")
		}
		target, err := page.Parse(*v)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
			return bad("is not a valid address")
		}
		if !strings.EqualFold(target.Hostname(), page.Hostname()) {
			return bad("must stay on this site")
		}
		if strings.EqualFold(strings.TrimRight(target.Path, "/"), strings.TrimRight(page.Path, "/")) && target.RawQuery == page.RawQuery {
			return bad("cannot point to the page itself")
		}
	case "sitemap":
		if v == nil || (*v != "include" && *v != "exclude") {
			return bad("must be include or exclude")
		}
	case "status":
		if v == nil || (*v != "published" && *v != "draft") {
			return bad("must be published or draft")
		}
	}
	return nil
}
