package seoplatform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrConflict: the resource changed since the version the platform read. ErrNotFound: no such resource.
var (
	ErrConflict = errors.New("seoplatform: version conflict")
	ErrNotFound = errors.New("seoplatform: not found")
	// ErrUnsupported: this site does not let the platform change that field on that type (501, before any dry run).
	ErrUnsupported = errors.New("seoplatform: field not supported")
	// ErrInvalid: the value is not acceptable for this site, e.g. too long (422).
	ErrInvalid = errors.New("seoplatform: invalid value")
)

// FieldPolicy is optional: implement it on your Resources to refuse a field or a value before a dry run
// reports success. Return ErrUnsupported or ErrInvalid (wrapped is fine); nil accepts the change.
type FieldPolicy interface {
	CheckChange(t ResourceType, fields ChangeFields) error
}

// siteErr writes the response for an error from FieldPolicy or Updater.
func siteErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrConflict):
		fail(w, 409, "conflict", "resource changed")
	case errors.Is(err, ErrNotFound):
		fail(w, 404, "not_found", "no such resource")
	case errors.Is(err, ErrUnsupported):
		fail(w, 501, "not_supported", "this site does not accept that field")
	case errors.Is(err, ErrInvalid):
		fail(w, 422, "invalid_value", "this site does not accept that value")
	default:
		fail(w, 500, "bad_request", "site error")
	}
}

// Resources is what your site provides. Return public content only: never secrets or customer personal data.
type Resources interface {
	List(ctx context.Context, t ResourceType, cursor string, limit int) (ResourceList, error)
	// Get returns (nil, nil) when the resource does not exist.
	Get(ctx context.Context, t ResourceType, id string) (*Resource, error)
}

// Updater is optional: implement it on your Resources to accept approved changes; without it the site is read-only.
// Check baseVersion and write in one transaction; return ErrConflict if they differ, ErrNotFound if it is gone.
type Updater interface {
	Update(ctx context.Context, t ResourceType, id string, fields ChangeFields, baseVersion string) (newVersion string, err error)
}

// Drafter is optional: implement it on your Resources to take unpublished drafts; without it the site answers 501.
// Never publish it. Store idempotencyKey with the draft and return the same draft when the key comes again.
type Drafter interface {
	CreateDraft(ctx context.Context, d Draft, idempotencyKey string) (id string, editURL *string, err error)
}

type Options struct {
	// PlatformURL, e.g. https://seo.stevemobile.com (http only for localhost).
	PlatformURL string
	Storage     Storage
	// Capabilities this site allows. Anything else gets 403, whatever the platform grants.
	Capabilities  []Capability
	Resources     Resources
	ResourceTypes []ResourceType
	Nonces        NonceStore
	MountPath     string
	Limits        *Limits
	// Now is for tests.
	Now func() time.Time
}

type Platform struct {
	o       Options
	mount   string
	allowed map[Capability]bool
	types   map[ResourceType]bool
	limits  Limits
	done    *idemCache
	plat    *url.URL
}

func New(o Options) (*Platform, error) {
	if o.Storage == nil || o.Resources == nil {
		return nil, errors.New("seoplatform: Storage and Resources are required")
	}
	u, err := url.Parse(o.PlatformURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("seoplatform: invalid PlatformURL")
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, errors.New("seoplatform: PlatformURL must use https")
	}
	p := &Platform{o: o, mount: strings.TrimRight(o.MountPath, "/"), allowed: map[Capability]bool{}, types: map[ResourceType]bool{}, done: newIdemCache(), plat: u}
	if p.mount == "" {
		p.mount = MountPath
	}
	for _, c := range o.Capabilities {
		if !isCapability(string(c)) {
			return nil, fmt.Errorf("seoplatform: unknown capability %q", c)
		}
		p.allowed[c] = true
	}
	types := o.ResourceTypes
	if len(types) == 0 {
		types = ResourceTypes
	}
	for _, t := range types {
		p.types[t] = true
	}
	if o.Nonces == nil {
		p.o.Nonces = NewMemoryNonceStore()
	}
	if o.Now == nil {
		p.o.Now = time.Now
	}
	p.limits = Limits{RequestsPerMinute: 120, MaxPageSize: 100}
	if o.Limits != nil {
		p.limits = *o.Limits
	}
	return p, nil
}

// Middleware serves the protocol under the mount path and passes every other request to next.
func (p *Platform) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == p.mount || strings.HasPrefix(r.URL.Path, p.mount+"/") {
			p.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

var (
	reOne     = regexp.MustCompile(`^/resources/([a-z]+)/([^/]{1,200})$`)
	reChanges = regexp.MustCompile(`^/resources/([a-z]+)/([^/]{1,200})/changes$`)
)

// ServeHTTP handles a protocol request (mount it yourself, or use Middleware).
func (p *Platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, p.mount)
	if sub == "" {
		sub = "/"
	}
	reg, err := p.o.Storage.Load()
	if err != nil || reg == nil {
		fail(w, http.StatusServiceUnavailable, "not_registered", "this site is not registered with the platform yet")
		return
	}
	pub, err := parsePublicKey(reg.PlatformPublicKey)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "not_registered", "stored platform key is invalid; register again")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		fail(w, http.StatusBadRequest, "bad_request", "body too large")
		return
	}
	// the path is signed exactly as the site receives it
	pathAndQuery := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		pathAndQuery += "?" + r.URL.RawQuery
	}
	v, reason := verifyRequest(r.Header, r.Method, pathAndQuery, body, reg, pub, p.o.Nonces, p.o.Now())
	if reason != "" {
		fail(w, http.StatusUnauthorized, reason, "request rejected")
		return
	}
	capOK := func(want Capability) bool {
		if v.capability != string(want) {
			fail(w, http.StatusForbidden, "not_granted", "wrong capability for this endpoint")
			return false
		}
		if want != "" && !p.allowed[want] {
			fail(w, http.StatusForbidden, "not_granted", "capability not allowed by this site")
			return false
		}
		return true
	}
	ctx := r.Context()
	switch {
	case r.Method == http.MethodGet && sub == "/health":
		if capOK("") {
			writeJSON(w, 200, map[string]any{"ok": true, "protocol": ProtocolVersion, "sdk_version": SDKVersion, "time": p.o.Now().UTC().Format(time.RFC3339)})
		}
	case r.Method == http.MethodGet && sub == "/manifest":
		if capOK("") {
			caps := make([]Capability, 0, len(p.o.Capabilities))
			caps = append(caps, p.o.Capabilities...)
			types := make([]ResourceType, 0, len(p.types))
			for _, t := range ResourceTypes {
				if p.types[t] {
					types = append(types, t)
				}
			}
			writeJSON(w, 200, manifest{Protocol: ProtocolVersion, SDK: map[string]string{"name": SDKName, "version": SDKVersion}, Capabilities: caps, ResourceTypes: types, Limits: p.limits})
		}
	case r.Method == http.MethodGet && sub == "/resources":
		if !capOK(ReadPages) {
			return
		}
		t := ResourceType(r.URL.Query().Get("type"))
		if !p.types[t] {
			fail(w, 400, "bad_request", "unknown resource type")
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		if limit > p.limits.MaxPageSize {
			limit = p.limits.MaxPageSize
		}
		list, err := p.o.Resources.List(ctx, t, r.URL.Query().Get("cursor"), limit)
		if err != nil {
			fail(w, 500, "bad_request", "site error")
			return
		}
		if list.Items == nil {
			list.Items = []ResourceSummary{}
		}
		writeJSON(w, 200, list)
	case r.Method == http.MethodGet && reOne.MatchString(sub):
		if !capOK(ReadContent) {
			return
		}
		m := reOne.FindStringSubmatch(sub)
		p.getOne(w, r, ResourceType(m[1]), m[2])
	case r.Method == http.MethodPost && sub == "/drafts":
		if capOK(CreateDraft) {
			p.draft(w, r, v, body)
		}
	case r.Method == http.MethodPost && reChanges.MatchString(sub):
		m := reChanges.FindStringSubmatch(sub)
		p.change(w, r, v, ResourceType(m[1]), m[2], body)
	default:
		if v.capability != "" && !p.allowed[Capability(v.capability)] {
			fail(w, 403, "not_granted", "capability not allowed by this site")
		} else if v.capability != "" && r.Method != http.MethodGet {
			fail(w, 501, "not_implemented", "not supported by this SDK version")
		} else {
			fail(w, 404, "not_found", "unknown endpoint")
		}
	}
}

func (p *Platform) getOne(w http.ResponseWriter, r *http.Request, t ResourceType, rawID string) {
	if !p.types[t] {
		fail(w, 400, "bad_request", "unknown resource type")
		return
	}
	id, err := url.PathUnescape(rawID)
	if err != nil {
		fail(w, 400, "bad_request", "bad id")
		return
	}
	res, err := p.o.Resources.Get(r.Context(), t, id)
	if err != nil {
		fail(w, 500, "bad_request", "site error")
		return
	}
	if res == nil {
		fail(w, 404, "not_found", "no such resource")
		return
	}
	writeJSON(w, 200, res)
}

func (p *Platform) draft(w http.ResponseWriter, r *http.Request, v verified, body []byte) {
	dr, ok := p.o.Resources.(Drafter)
	if !ok {
		fail(w, 501, "not_implemented", "this site does not take drafts")
		return
	}
	var d Draft
	if err := json.Unmarshal(body, &d); err != nil || v.idempotency == "" || strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.BodyHTML) == "" {
		fail(w, 400, "bad_request", "invalid draft")
		return
	}
	if !p.types[d.Type] {
		fail(w, 400, "bad_request", "unknown resource type")
		return
	}
	if hit, ok := p.done.get(v.idempotency); ok {
		writeJSON(w, 200, hit)
		return
	}
	id, edit, err := dr.CreateDraft(r.Context(), d, v.idempotency)
	if err != nil {
		siteErr(w, err)
		return
	}
	if id == "" {
		fail(w, 500, "bad_request", "the site did not store a draft")
		return
	}
	out := DraftResult{ID: id, Type: d.Type, Status: "draft", EditURL: edit}
	p.done.set(v.idempotency, out)
	writeJSON(w, 200, out)
}

func (p *Platform) change(w http.ResponseWriter, r *http.Request, v verified, t ResourceType, rawID string, body []byte) {
	c := Capability(v.capability)
	if c == "" || c == ReadPages || c == ReadContent {
		fail(w, 403, "not_granted", "wrong capability for this endpoint")
		return
	}
	if !p.allowed[c] {
		fail(w, 403, "not_granted", "capability not allowed by this site")
		return
	}
	if !p.types[t] {
		fail(w, 400, "bad_request", "unknown resource type")
		return
	}
	var req changeRequest
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&req); err != nil || req.DryRun == nil || req.BaseVersion == nil || len(req.Fields) == 0 {
		fail(w, 400, "bad_request", "invalid change")
		return
	}
	for k := range req.Fields {
		need, ok := FieldCapability[k]
		if !ok {
			fail(w, 400, "bad_request", "invalid change")
			return
		}
		if need != c {
			fail(w, 403, "not_granted", "a field needs another capability")
			return
		}
	}
	if !*req.DryRun && v.idempotency != "" {
		if hit, ok := p.done.get(v.idempotency); ok {
			writeJSON(w, 200, hit)
			return
		}
	}
	id, err := url.PathUnescape(rawID)
	if err != nil {
		fail(w, 400, "bad_request", "bad id")
		return
	}
	if pol, ok := p.o.Resources.(FieldPolicy); ok {
		if err := pol.CheckChange(t, req.Fields); err != nil {
			siteErr(w, err)
			return
		}
	}
	cur, err := p.o.Resources.Get(r.Context(), t, id)
	if err != nil {
		fail(w, 500, "bad_request", "site error")
		return
	}
	if cur == nil {
		fail(w, 404, "not_found", "no such resource")
		return
	}
	if cur.Version != *req.BaseVersion {
		writeJSON(w, 409, map[string]any{"error": map[string]string{"code": "conflict", "message": "resource changed", "current_version": cur.Version}})
		return
	}
	for k, val := range req.Fields {
		if err := checkValue(k, val, cur.URL); err != nil {
			siteErr(w, err)
			return
		}
	}
	before := ChangeFields{}
	for k := range req.Fields {
		before[k] = cur.Fields.get(k)
	}
	out := ChangeResult{DryRun: *req.DryRun, PreviousVersion: cur.Version, Before: before, After: req.Fields}
	if *req.DryRun {
		writeJSON(w, 200, out)
		return
	}
	up, ok := p.o.Resources.(Updater)
	if !ok {
		fail(w, 501, "not_implemented", "this site is read-only")
		return
	}
	nv, err := up.Update(r.Context(), t, id, req.Fields, *req.BaseVersion)
	if err != nil {
		siteErr(w, err)
		return
	}
	out.Applied, out.NewVersion = true, &nv
	if v.idempotency != "" {
		p.done.set(v.idempotency, out)
	}
	writeJSON(w, 200, out)
}

// Register runs the one-time handshake with the code shown in the platform. baseURL is this site's public https address.
func (p *Platform) Register(ctx context.Context, code, baseURL string, client *http.Client) (*RegisterResponse, error) {
	b, err := url.Parse(baseURL)
	if err != nil || b.Scheme != "https" || b.Host == "" {
		return nil, errors.New("seoplatform: baseURL must be the public https address of this site")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	payload, _ := json.Marshal(map[string]any{
		"code": code, "base_url": strings.TrimRight(b.String(), "/"),
		"sdk": map[string]string{"name": SDKName, "version": SDKVersion}, "capabilities": p.o.Capabilities,
	})
	endpoint := p.plat.ResolveReference(&url.URL{Path: "/api/v1/integration/v1/register"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out RegisterResponse
	if res.StatusCode/100 != 2 || json.Unmarshal(raw, &out) != nil || out.SiteID == "" {
		var e struct {
			Error struct{ Code string } `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		code := e.Error.Code
		if code == "" {
			code = strconv.Itoa(res.StatusCode)
		}
		return nil, fmt.Errorf("seoplatform: registration failed: %s", code)
	}
	if _, err := parsePublicKey(out.PlatformPublicKey); err != nil {
		return nil, fmt.Errorf("seoplatform: registration failed: %w", err)
	}
	origin := (&url.URL{Scheme: p.plat.Scheme, Host: p.plat.Host}).String()
	if err := p.o.Storage.Save(Registration{SiteID: out.SiteID, KeyID: out.KeyID, PlatformPublicKey: out.PlatformPublicKey, PlatformURL: origin, RegisteredAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		return nil, err
	}
	return &out, nil
}

// idemCache remembers write answers by idempotency key for 24 h, so a retried write is not applied twice.
type idemCache struct {
	mu    sync.Mutex
	m     map[string]idemEntry
	order []string
}
type idemEntry struct {
	at  time.Time
	out any
}

func newIdemCache() *idemCache { return &idemCache{m: map[string]idemEntry{}} }

func (c *idemCache) get(k string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || time.Since(e.at) > 24*time.Hour {
		return nil, false
	}
	return e.out, true
}

func (c *idemCache) set(k string, out any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[k]; !ok {
		c.order = append(c.order, k)
	}
	c.m[k] = idemEntry{at: time.Now(), out: out}
	for len(c.order) > 2000 {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}
