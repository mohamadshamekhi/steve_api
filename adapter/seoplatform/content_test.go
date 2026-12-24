package seoplatform

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/abolfazlnorzad/steve/entity"
	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestSanitizeDraft(t *testing.T) {
	for in, want := range map[string]string{
		`<h2 onclick="x()" class="a">تیتر</h2><p>متن <strong>مهم</strong></p>`:              `<h2>تیتر</h2><p>متن <strong>مهم</strong></p>`,
		`<p>a<script>alert(1)</script>b<style>p{}</style><iframe src="//x"></iframe></p>`:   `<p>ab</p>`,
		`<svg><svg></svg><a href="/x">in</a></svg><p>out</p>`:                               `<p>out</p>`,
		`<a href="/product/x" onclick="y">ل</a>`:                                            `<a href="/product/x">ل</a>`,
		`<a href=" java&#115;cript:alert(1)">ل</a><a href="java&#10;script:alert(1)">م</a>`: `<a>ل</a><a>م</a>`,
		`<a href="data:text/html,x">ل</a>`:                                                  `<a>ل</a>`,
		`<div><img src=x onerror=alert(1)>متن &lt;b&gt; &amp; <!-- c --></div>`:             `متن &lt;b&gt; &amp;`,
		`<a href="https://x.ir/?a=1&amp;b=&quot;2">ل</a>`:                                   `<a href="https://x.ir/?a=1&amp;b=&#34;2">ل</a>`,
	} {
		if got := sanitizeDraft(in); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestAddsActive(t *testing.T) {
	embed := `<p>متن</p><iframe src="https://www.aparat.com/v/1"></iframe><script>var a=1</script>`
	for _, c := range []struct {
		before, after string
		want          bool
	}{
		{`<p>a</p>`, `<p>a <a href="/b">b</a></p><table><tr><td>x</td></tr></table><img src="https://x/a.webp" alt="">`, false},
		{embed, strings.Replace(embed, "متن", `متن <a href="/x">تازه</a>`, 1), false},
		{embed, `<p>متن</p>`, false},
		{embed, strings.Replace(embed, "/v/1", "/v/2", 1), true},
		{embed, strings.Replace(embed, "a=1", "a=2", 1), true},
		{embed, embed + `<iframe src="https://www.aparat.com/v/1"></iframe>`, true},
		{`<p>a</p>`, `<p>a</p><script>1</script>`, true},
		{`<p>a</p>`, `<p onmouseover="x()">a</p>`, true},
		{`<p>a</p>`, `<p><a href="JaVa&#9;Script:x()">a</a></p>`, true},
		{`<p>a</p>`, `<svg><a href="/x"></a></svg>`, true},
		{`<p>a</p>`, `<form action="https://x"></form>`, true},
		{`<p>a</p>`, `<a href="tel:021">a</a>`, false},
	} {
		if got := addsActive(c.before, c.after); got != c.want {
			t.Errorf("%s -> %s: got %v", c.before, c.after, got)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"راهنمای خرید آیفون ۱۸ (Pro Max)؟": "راهنمای-خرید-آیفون-۱۸-pro-max",
		"  نیم‌فاصله -- تست! ":             "نیم-فاصله-تست",
		"؟!":                               "",
		strings.Repeat("ا", 200):           strings.Repeat("ا", maxSlug),
	} {
		if got := slugify(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestUpdateContent(t *testing.T) {
	s := setup(t)
	ctx := context.Background()
	read := func(path string) (string, map[string]any) {
		_, m := s.do("GET", path, "read_content", "", "")
		return m["version"].(string), m["fields"].(map[string]any)
	}
	const a1 = "/resources/article/A1"
	v, _ := read(a1)
	next := `<p>متن <a href="/product/iphone-16">آیفون ۱۶</a></p>`

	if code, m := s.do("POST", a1+"/changes", "update_metadata", change(true, v, "body_html", &next), ""); code != 403 {
		t.Fatalf("body with another capability: %d %v", code, m)
	}
	if code, m := s.do("POST", "/resources/category/C1/changes", "update_content", change(true, "x", "body_html", &next), ""); code != 501 {
		t.Fatalf("a category's description is plain text: %d %v", code, m)
	}
	for _, bad := range []*string{nil, str("  "), str(strings.Repeat("a", maxBody+1))} {
		if code, m := s.do("POST", a1+"/changes", "update_content", change(true, v, "body_html", bad), ""); code != 422 {
			t.Fatalf("empty or huge body: %d %v", code, m)
		}
	}
	if code, m := s.do("POST", a1+"/changes", "update_content", change(false, v, "body_html", str(next+`<script>1</script>`)), "c-0"); code != 422 {
		t.Fatalf("new script: %d %v", code, m)
	}
	if _, f := read(a1); f["body_html"] != "<p>متن</p>" {
		t.Fatalf("a refused change wrote: %v", f)
	}

	code, m := s.do("POST", a1+"/changes", "update_content", change(false, v, "body_html", &next), "c-1")
	if code != 200 || m["applied"] != true {
		t.Fatalf("apply: %d %v", code, m)
	}
	v2, f := read(a1)
	if f["body_html"] != next || f["title"] != "راهنمای خرید" || v2 != m["new_version"] {
		t.Fatalf("after: %v", f)
	}
	if code, m = s.do("POST", a1+"/changes", "update_content", change(false, v, "body_html", str("<p>کهنه</p>")), "c-2"); code != 409 {
		t.Fatalf("stale version: %d %v", code, m)
	}
	// rollback is the old text sent as a new change
	if code, m = s.do("POST", a1+"/changes", "update_content", change(false, v2, "body_html", str("<p>متن</p>")), "c-3"); code != 200 || m["new_version"] != v {
		t.Fatalf("rollback: %d %v", code, m)
	}

	pv, _ := read("/resources/product/P1")
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_content", change(false, pv, "body_html", &next), "c-4"); code != 200 {
		t.Fatalf("product: %d %v", code, m)
	}
	var p bson.M
	_ = s.dbForTest.Collection("products").FindOne(ctx, bson.M{"_id": "P1"}).Decode(&p)
	if p["description"] != next || p["name"] != "آیفون ۱۶" {
		t.Fatalf("product stored: %v", p)
	}
}

func TestCreateDraft(t *testing.T) {
	s := setup(t)
	ctx := context.Background()
	articles := s.dbForTest.Collection("articles")
	if _, err := articles.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.M{"slug": 1}, Options: options.Index().SetUnique(true)}); err != nil {
		t.Fatal(err)
	}
	draft := func(typ, title, body string) string {
		b, _ := json.Marshal(seo.Draft{Type: seo.ResourceType(typ), Title: title, MetaDescription: str("توضیح"), H1: str("تیتر"), BodyHTML: body})
		return string(b)
	}
	post := func(capability, body, key string) (int, map[string]any) {
		return s.do("POST", "/drafts", capability, body, key)
	}
	good := draft("article", "راهنمای خرید پاوربانک", `<h2>یک</h2><p onclick="x">متن<script>1</script></p>`)

	// No user to file it under: refused, nothing stored.
	if code, _ := post("create_draft", good, "d-0"); code != 500 {
		t.Fatalf("no author: %d", code)
	}
	_, _ = s.dbForTest.Collection("backofficeUsers").InsertOne(ctx, bson.M{"_id": "U1", "name": "ادمین", "is_active": true})

	if code, _ := post("update_content", good, "d-1"); code != 403 {
		t.Fatalf("wrong capability: %d", code)
	}
	if code, _ := post("create_draft", draft("product", "x", "<p>x</p>"), "d-1"); code != 501 {
		t.Fatalf("product draft: %d", code)
	}
	if code, _ := post("create_draft", draft("article", "x", "<script>1</script>"), "d-1"); code != 422 {
		t.Fatalf("nothing left after sanitizing: %d", code)
	}
	if code, _ := post("create_draft", draft("article", strings.Repeat("ب", maxTitle+1), "<p>x</p>"), "d-1"); code != 422 {
		t.Fatalf("long title: %d", code)
	}

	code, m := post("create_draft", good, "d-1")
	id, _ := m["id"].(string)
	if code != 200 || m["status"] != "draft" || len(id) != 26 || m["edit_url"] != "https://admin.stevemobile.test/dashboard/blog/edit/"+id {
		t.Fatalf("draft: %d %v", code, m)
	}
	var a entity.Article
	if err := articles.FindOne(ctx, bson.M{"_id": id}).Decode(&a); err != nil {
		t.Fatal(err)
	}
	if a.IsPublished || a.Body != `<h2>یک</h2><p>متن</p>` || a.Slug != "راهنمای-خرید-پاوربانک" || a.MetaDescription != "توضیح" || a.BackOfficeID != "U1" || a.CreatedAt.IsZero() || !a.DeletedAt.IsZero() {
		t.Fatalf("stored: %+v", a)
	}

	// The key stays with the article: a restarted API (a new handler) and requests at once still give the same one.
	r := NewResources(s.dbForTest, "https://stevemobile.com", "")
	var wg sync.WaitGroup
	d := seo.Draft{Type: seo.Article, Title: "هم‌زمان", BodyHTML: "<p>x</p>"}
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, edit, err := r.CreateDraft(ctx, d, "d-same")
			if err != nil || edit != nil {
				t.Errorf("concurrent: %v %v", edit, err)
			}
			ids[i] = got
		}()
	}
	wg.Wait()
	for _, got := range ids {
		if got != ids[0] {
			t.Fatalf("one key made several drafts: %v", ids)
		}
	}
	if got, _, err := r.CreateDraft(ctx, seo.Draft{Type: seo.Article, Title: "راهنمای خرید پاوربانک", BodyHTML: "<p>x</p>"}, "d-1"); err != nil || got != id {
		t.Fatalf("after restart: %s %v", got, err)
	}
	if n, _ := articles.CountDocuments(ctx, bson.M{}); n != 4 {
		t.Fatalf("articles: %d, want 2 fixtures and 2 drafts", n)
	}
	// Another draft with the same title gets its own slug.
	if got, _, err := r.CreateDraft(ctx, seo.Draft{Type: seo.Article, Title: "راهنمای خرید پاوربانک", BodyHTML: "<p>x</p>"}, "d-2"); err != nil || got == id {
		t.Fatalf("same title: %s %v", got, err)
	}

	// The platform can read its draft by id (to publish it), but it is not one of the site's listed pages.
	if code, m = s.do("GET", "/resources/article/"+id, "read_content", "", ""); code != 200 || m["fields"].(map[string]any)["status"] != "draft" {
		t.Fatalf("draft: %d %v", code, m)
	}
	if _, m = s.do("GET", "/resources?type=article", "read_pages", "", ""); len(m["items"].([]any)) != 1 {
		t.Fatalf("drafts are listed: %v", m)
	}
}
