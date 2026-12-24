package seoplatform

// Runs against a real MongoDB: STEVE_TEST_MONGO_URI=mongodb://127.0.0.1:27019 go test ./adapter/seoplatform
// It creates and drops its own database; without the variable the test is skipped.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	"github.com/labstack/echo/v4"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type signer struct {
	priv      ed25519.PrivateKey
	pub, kid  string
	n         int
	e         *echo.Echo
	t         *testing.T
	dbForTest *mongo.Database
}

func (s *signer) do(method, path, capability, body, idem string) (int, map[string]any) {
	s.n++
	nonce := "nonce-" + strconv.Itoa(1_000_000_000+s.n) + "xx"
	ts := time.Now().Unix()
	full := seo.MountPath + path
	sum := sha256.Sum256([]byte(body))
	msg := strings.Join([]string{"seo-platform-v1", method, full, "site-1", s.kid, strconv.FormatInt(ts, 10), nonce, idem, capability, hex.EncodeToString(sum[:])}, "\n")
	r := httptest.NewRequest(method, "https://api.stevemobile.test"+full, strings.NewReader(body))
	for k, v := range map[string]string{"X-Seo-Site": "site-1", "X-Seo-Key-Id": s.kid, "X-Seo-Timestamp": strconv.FormatInt(ts, 10), "X-Seo-Nonce": nonce,
		"X-Seo-Idempotency-Key": idem, "X-Seo-Capability": capability, "X-Seo-Signature": base64.RawURLEncoding.EncodeToString(ed25519.Sign(s.priv, []byte(msg)))} {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.e.ServeHTTP(w, r)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func setup(t *testing.T) *signer {
	uri := os.Getenv("STEVE_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("STEVE_TEST_MONGO_URI not set")
	}
	ctx := context.Background()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("seoplatform_test_" + strconv.FormatInt(time.Now().UnixNano(), 36))
	t.Cleanup(func() { _ = db.Drop(ctx); _ = client.Disconnect(ctx) })

	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	docs := map[string][]any{
		"products": {
			bson.M{"_id": "P1", "name": "آیفون ۱۶", "slug": "iphone-16", "is_published": true, "description": "<p>گوشی</p>", "seo_title": "خرید آیفون ۱۶", "updated_at": old},
			bson.M{"_id": "P2", "name": "سامسونگ", "slug": "galaxy", "is_published": true, "sales_channels": bson.A{"website", "in_person"}, "updated_at": old},
			bson.M{"_id": "P3", "name": "پیش‌نویس", "slug": "draft", "is_published": false, "updated_at": old},
			bson.M{"_id": "P4", "name": "فقط حضوری", "slug": "shop-only", "is_published": true, "sales_channels": bson.A{"in_person"}, "updated_at": old},
			bson.M{"_id": "P5", "name": "حذف‌شده", "slug": "gone", "is_published": true, "deleted_at": old, "updated_at": old},
		},
		"categories": {bson.M{"_id": "C1", "name": "موبایل", "slug": "mobile", "updated_at": old}},
		"articles": {
			bson.M{"_id": "A1", "title": "راهنمای خرید", "slug": "guide", "media_id": "M1", "is_published": true, "body": "<p>متن</p>", "meta_description": "خلاصه", "updated_at": old},
			bson.M{"_id": "A2", "title": "پیش‌نویس", "slug": "wip", "is_published": false, "updated_at": old},
		},
	}
	for coll, ds := range docs {
		if _, err := db.Collection(coll).InsertMany(ctx, ds); err != nil {
			t.Fatal(err)
		}
	}

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	sum := sha256.Sum256(der)
	s := &signer{priv: priv, pub: base64.RawURLEncoding.EncodeToString(der), kid: base64.RawURLEncoding.EncodeToString(sum[:])[:16], t: t, dbForTest: db}
	st := seo.MemoryStorage()
	_ = st.Save(seo.Registration{SiteID: "site-1", KeyID: s.kid, PlatformPublicKey: s.pub})
	p, err := seo.New(seo.Options{PlatformURL: "https://seo.stevemobile.com", Storage: st, Capabilities: Capabilities, Resources: NewResources(db, "https://stevemobile.com", "https://admin.stevemobile.test/"), ResourceTypes: ResourceTypes})
	if err != nil {
		t.Fatal(err)
	}
	s.e = echo.New()
	Mount(s.e, p)
	return s
}

func change(dry bool, base, field string, value *string) string {
	b, _ := json.Marshal(map[string]any{"dry_run": dry, "base_version": base, "fields": map[string]*string{field: value}})
	return string(b)
}

func str(s string) *string { return &s }

func TestSteveResources(t *testing.T) {
	s := setup(t)
	ctx := context.Background()

	// Lists: published, on the website, not deleted; paged by id.
	code, m := s.do("GET", "/resources?type=product&limit=1", "read_pages", "", "")
	if code != 200 {
		t.Fatalf("list: %d %v", code, m)
	}
	items := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["url"] != "https://stevemobile.com/product/iphone-16" || m["next_cursor"] != "P1" {
		t.Fatalf("page 1: %v", m)
	}
	_, m = s.do("GET", "/resources?type=product&limit=10&cursor=P1", "read_pages", "", "")
	if items = m["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != "P2" || m["next_cursor"] != nil {
		t.Fatalf("page 2 (drafts, shop-only and deleted products must be hidden): %v", m)
	}
	_, m = s.do("GET", "/resources?type=article", "read_pages", "", "")
	if items = m["items"].([]any); len(items) != 1 || items[0].(map[string]any)["url"] != "https://stevemobile.com/blog/guide" {
		t.Fatalf("articles: %v", m)
	}
	if code, _ = s.do("GET", "/resources/product/P3", "read_content", "", ""); code != 404 {
		t.Fatalf("draft product must be 404, got %d", code)
	}

	// Reads the fields.
	code, m = s.do("GET", "/resources/product/P1", "read_content", "", "")
	f := m["fields"].(map[string]any)
	if code != 200 || f["title"] != "خرید آیفون ۱۶" || f["meta_description"] != nil || f["h1"] != "آیفون ۱۶" || f["body_html"] != "<p>گوشی</p>" {
		t.Fatalf("get: %d %v", code, m)
	}
	v1 := m["version"].(string)

	// Stock or price edits move updated_at but not the version.
	_, _ = s.dbForTest.Collection("products").UpdateByID(ctx, "P1", bson.M{"$set": bson.M{"updated_at": time.Now(), "sales_count": 9}})
	if _, m = s.do("GET", "/resources/product/P1", "read_content", "", ""); m["version"] != v1 {
		t.Fatalf("version moved on a non-SEO edit")
	}

	// Refusals before any dry run.
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", change(true, v1, "h1", str("x")), ""); code != 501 || errCode(m) != "not_supported" {
		t.Fatalf("h1: %d %v", code, m)
	}
	if code, m = s.do("POST", "/resources/article/A1/changes", "update_metadata", change(true, "x", "title", str("x")), ""); code != 501 {
		t.Fatalf("article title: %d %v", code, m)
	}
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", change(true, v1, "title", str(strings.Repeat("ب", 121))), ""); code != 422 || errCode(m) != "invalid_value" {
		t.Fatalf("long title: %d %v", code, m)
	}
	if code, m = s.do("POST", "/resources/product/P1/changes", "manage_robots", change(true, v1, "robots", str("noindex")), ""); code != 403 {
		t.Fatalf("manage_robots must not be allowed: %d %v", code, m)
	}

	// Dry run, then the change, idempotent per key.
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", change(true, v1, "meta_description", str("بهترین قیمت آیفون ۱۶")), ""); code != 200 || m["applied"] != false {
		t.Fatalf("dry run: %d %v", code, m)
	}
	body := change(false, v1, "meta_description", str("بهترین قیمت آیفون ۱۶"))
	code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", body, "idem-1")
	if code != 200 || m["applied"] != true {
		t.Fatalf("apply: %d %v", code, m)
	}
	v2 := m["new_version"].(string)
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", body, "idem-1"); code != 200 || m["new_version"] != v2 {
		t.Fatalf("replay must return the same result: %d %v", code, m)
	}
	var p struct {
		SeoDescription string    `bson:"seo_description"`
		SeoTitle       string    `bson:"seo_title"`
		UpdatedAt      time.Time `bson:"updated_at"`
	}
	_ = s.dbForTest.Collection("products").FindOne(ctx, bson.M{"_id": "P1"}).Decode(&p)
	if p.SeoDescription != "بهترین قیمت آیفون ۱۶" || p.SeoTitle != "خرید آیفون ۱۶" || time.Since(p.UpdatedAt) > time.Minute {
		t.Fatalf("stored: %+v", p)
	}
	if _, m = s.do("GET", "/resources/product/P1", "read_content", "", ""); m["version"] != v2 {
		t.Fatalf("version after write: %v want %s", m["version"], v2)
	}

	// Someone edits the SEO title in the backoffice: an old version is a conflict and nothing is written.
	_, _ = s.dbForTest.Collection("products").UpdateByID(ctx, "P1", bson.M{"$set": bson.M{"seo_title": "ویرایش ادمین"}})
	if code, m = s.do("POST", "/resources/product/P1/changes", "update_metadata", change(false, v2, "title", str("عنوان پلتفرم")), "idem-2"); code != 409 || errCode(m) != "conflict" {
		t.Fatalf("conflict: %d %v", code, m)
	}
	_ = s.dbForTest.Collection("products").FindOne(ctx, bson.M{"_id": "P1"}).Decode(&p)
	if p.SeoTitle != "ویرایش ادمین" {
		t.Fatalf("conflict must not write: %+v", p)
	}

	// Rollback to "none": a null value removes the field, so the storefront falls back to its default.
	_, m = s.do("GET", "/resources/category/C1", "read_content", "", "")
	cv := m["version"].(string)
	code, m = s.do("POST", "/resources/category/C1/changes", "update_metadata", change(false, cv, "title", str("خرید موبایل")), "idem-3")
	if code != 200 {
		t.Fatalf("category: %d %v", code, m)
	}
	code, m = s.do("POST", "/resources/category/C1/changes", "update_metadata", change(false, m["new_version"].(string), "title", nil), "idem-4")
	if code != 200 {
		t.Fatalf("category rollback: %d %v", code, m)
	}
	raw := bson.M{}
	_ = s.dbForTest.Collection("categories").FindOne(ctx, bson.M{"_id": "C1"}).Decode(&raw)
	if _, has := raw["seo_title"]; has {
		t.Fatalf("seo_title should be unset: %v", raw)
	}

	// Article meta description is writable.
	_, m = s.do("GET", "/resources/article/A1", "read_content", "", "")
	if code, m = s.do("POST", "/resources/article/A1/changes", "update_metadata", change(false, m["version"].(string), "meta_description", str("راهنمای کامل خرید گوشی")), "idem-5"); code != 200 {
		t.Fatalf("article meta: %d %v", code, m)
	}

	// Unsigned requests are refused.
	w := httptest.NewRecorder()
	s.e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, seo.MountPath+"/resources/product/P1", nil))
	if w.Code != 401 {
		t.Fatalf("unsigned: %d", w.Code)
	}
}
