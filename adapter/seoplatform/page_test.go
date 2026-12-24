package seoplatform

import (
	"context"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestHasType(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"@type":"Product"}`: true,
		`[{"@type":"FAQPage"},{"@type":["Thing","Product"]}]`: true,
		`{"@graph":[{"@type":"https://schema.org/Product"}]}`: true,
		`{"@type":"schema:ProductGroup"}`:                     true,
		`{"@type":"FAQPage","about":{"@type":"Product"}}`:     false,
		`{"@type":"ProductCollection"}`:                       false,
		`{"name":"Product"}`:                                  false,
	} {
		if got := hasType(raw, "Product", "ProductGroup"); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}

func TestPageFields(t *testing.T) {
	s := setup(t)
	ctx := context.Background()
	n := 0
	read := func(path string) (string, map[string]any) {
		t.Helper()
		code, m := s.do("GET", path, "read_content", "", "")
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, m)
		}
		return m["version"].(string), m["fields"].(map[string]any)
	}
	// write sends one field on the page's current version and checks that the page then holds it.
	write := func(path, capability, field string, v *string, want int) {
		t.Helper()
		n++
		base, before := read(path)
		code, m := s.do("POST", path+"/changes", capability, change(false, base, field, v), "p-"+strings.Repeat("x", n))
		if code != want {
			t.Fatalf("%s %s: %d %v, want %d", path, field, code, m, want)
		}
		now, after := read(path)
		if want != 200 {
			if now != base || after[field] != before[field] {
				t.Fatalf("a refused change wrote %s: %v", field, after[field])
			}
			return
		}
		if m["new_version"] != now || (v == nil && after[field] != nil) || (v != nil && after[field] != *v) {
			t.Fatalf("%s %s: %v, versions %v %s", path, field, after[field], m["new_version"], now)
		}
	}
	const p1, a1, c1 = "/resources/product/P1", "/resources/article/A1", "/resources/category/C1"
	faq := `{"@context":"https://schema.org","@type":"FAQPage","mainEntity":[]}`

	// Every kind: the three page fields, there and back to the first version.
	for _, page := range []string{p1, a1, c1} {
		v0, f := read(page)
		if f["schema_jsonld"] != nil || f["redirect_to"] != nil || f["sitemap"] != "include" || f["status"] != "published" {
			t.Fatalf("%s defaults: %v", page, f)
		}
		write(page, "manage_schema", "schema_jsonld", &faq, 200)
		write(page, "manage_schema", "schema_jsonld", nil, 200)
		write(page, "manage_redirects", "redirect_to", str("/new-home"), 200)
		write(page, "manage_redirects", "redirect_to", str("/blog/%D9%85%D8%AA%D9%86"), 200)
		write(page, "manage_redirects", "redirect_to", nil, 200)
		write(page, "manage_sitemap", "sitemap", str("exclude"), 200)
		write(page, "manage_sitemap", "sitemap", str("include"), 200)
		if v, _ := read(page); v != v0 {
			t.Fatalf("%s: undone changes must give the first version again", page)
		}
	}

	// Refused values.
	product := `{"@context":"https://schema.org","@type":"Product","offers":{"price":"1"}}`
	write(p1, "manage_schema", "schema_jsonld", &product, 422)
	write(p1, "manage_schema", "schema_jsonld", str("not json"), 422)
	write(p1, "manage_schema", "schema_jsonld", str(`{"@context":"https://schema.org","@type":"Thing","name":"`+strings.Repeat("a", maxSchema)+`"}`), 422)
	for _, bad := range []string{"https://evil.example/x", "//evil.example", "/product/iphone-16", "/product/iphone-16/", "/product?brand=1", "/faq#one"} {
		write(p1, "manage_redirects", "redirect_to", str(bad), 422)
	}
	write(p1, "manage_sitemap", "sitemap", nil, 422)
	write(a1, "publish_content", "status", str("archived"), 422)

	// Redirects: stored the way the storefront reads them; no chain, no loop; a person's 302 stays.
	redirects := s.dbForTest.Collection("redirects")
	write(p1, "manage_redirects", "redirect_to", str("/product/galaxy"), 200)
	var x bson.M
	if err := redirects.FindOne(ctx, bson.M{"from_path": "/product/iphone-16"}).Decode(&x); err != nil || x["to_path"] != "/product/galaxy" || x["status_code"] != int32(301) || len(x["_id"].(string)) != 26 {
		t.Fatalf("stored redirect: %v %v", x, err)
	}
	write("/resources/product/P2", "manage_redirects", "redirect_to", str("/product/iphone-16"), 422)
	stale, _ := read(p1)
	_, _ = redirects.UpdateOne(ctx, bson.M{"from_path": "/product/iphone-16"}, bson.M{"$set": bson.M{"to_path": "/faq"}})
	if code, _ := s.do("POST", p1+"/changes", "manage_redirects", change(false, stale, "redirect_to", nil), "stale"); code != 409 {
		t.Fatalf("a redirect changed by a person: %d", code)
	}
	_, _ = redirects.InsertOne(ctx, bson.M{"_id": "R302", "from_path": "/blog/guide", "to_path": "/faq", "status_code": 302})
	write(a1, "manage_redirects", "redirect_to", str("/contact-us"), 422)
	_, _ = redirects.DeleteOne(ctx, bson.M{"_id": "R302"})

	// Publishing: articles both ways, by id even while a draft; never products or categories.
	write(a1, "publish_content", "status", str("draft"), 200)
	write(a1, "publish_content", "status", str("published"), 200)
	write("/resources/article/A2", "publish_content", "status", str("published"), 422) // no cover yet
	_, _ = s.dbForTest.Collection("articles").UpdateByID(ctx, "A2", bson.M{"$set": bson.M{"media_id": "M1"}})
	write("/resources/article/A2", "publish_content", "status", str("published"), 200)
	write(p1, "publish_content", "status", str("draft"), 501)
	write(c1, "publish_content", "status", str("draft"), 501)
	if code, _ := s.do("GET", "/resources/product/P3", "read_content", "", ""); code != 404 {
		t.Fatalf("a draft product is readable: %d", code)
	}
}
