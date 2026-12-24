// Package seoplatform lets the SEO platform read your site and, after a person approves, change it.
// It implements Integration Protocol v1 (see packages/integration/protocol-v1.md). Standard library only.
package seoplatform

import "time"

const (
	ProtocolVersion = "v1"
	MountPath       = "/.well-known/seo-platform/v1"
	SDKName         = "seo-platform/sdk-go"
	SDKVersion      = "1.4.0"
	MaxSkew         = 300 * time.Second
	NonceTTL        = 10 * time.Minute
	maxBody         = 2 << 20
)

// Capability is one thing the site lets the platform do.
type Capability string

const (
	ReadPages       Capability = "read_pages"
	ReadContent     Capability = "read_content"
	UpdateMetadata  Capability = "update_metadata"
	UpdateContent   Capability = "update_content"
	ManageSchema    Capability = "manage_schema"
	CreateDraft     Capability = "create_draft"
	PublishContent  Capability = "publish_content"
	ManageRedirects Capability = "manage_redirects"
	ManageRobots    Capability = "manage_robots"
	ManageSitemap   Capability = "manage_sitemap"
)

// Capabilities lists every capability of protocol v1.
var Capabilities = []Capability{ReadPages, ReadContent, UpdateMetadata, UpdateContent, ManageSchema, CreateDraft, PublishContent, ManageRedirects, ManageRobots, ManageSitemap}

func isCapability(s string) bool {
	for _, c := range Capabilities {
		if string(c) == s {
			return true
		}
	}
	return false
}

// ResourceType is the kind of content a resource is.
type ResourceType string

const (
	Page     ResourceType = "page"
	Product  ResourceType = "product"
	Article  ResourceType = "article"
	Category ResourceType = "category"
)

var ResourceTypes = []ResourceType{Page, Product, Article, Category}

// Change fields and the single capability each one needs.
var FieldCapability = map[string]Capability{
	"title": UpdateMetadata, "meta_description": UpdateMetadata, "h1": UpdateMetadata,
	"body_html": UpdateContent, "canonical": ManageRobots, "robots": ManageRobots,
	"schema_jsonld": ManageSchema, "redirect_to": ManageRedirects, "sitemap": ManageSitemap, "status": PublishContent,
}

const (
	hSite        = "X-Seo-Site"
	hKey         = "X-Seo-Key-Id"
	hTimestamp   = "X-Seo-Timestamp"
	hNonce       = "X-Seo-Nonce"
	hIdempotency = "X-Seo-Idempotency-Key"
	hCapability  = "X-Seo-Capability"
	hSignature   = "X-Seo-Signature"
)

type ResourceSummary struct {
	ID        string       `json:"id"`
	Type      ResourceType `json:"type"`
	URL       string       `json:"url"`
	Title     *string      `json:"title"`
	UpdatedAt *string      `json:"updated_at"`
}

type ResourceList struct {
	Items      []ResourceSummary `json:"items"`
	NextCursor *string           `json:"next_cursor"`
}

// Fields are the editable parts of a resource. Nil means "none".
type Fields struct {
	Title           *string `json:"title"`
	MetaDescription *string `json:"meta_description"`
	H1              *string `json:"h1"`
	BodyHTML        *string `json:"body_html"`
	Canonical       *string `json:"canonical"`
	Robots          *string `json:"robots"`
	Status          string  `json:"status"` // published | draft | archived
	// Added in protocol v1.1. A site that does not keep them leaves them nil (unknown).
	SchemaJSONLD *string `json:"schema_jsonld"` // schema.org JSON-LD printed on the page
	RedirectTo   *string `json:"redirect_to"`   // permanent redirect of this page's address, or nil
	Sitemap      *string `json:"sitemap"`       // "include" | "exclude"
}

func (f Fields) get(name string) *string {
	switch name {
	case "title":
		return f.Title
	case "meta_description":
		return f.MetaDescription
	case "h1":
		return f.H1
	case "body_html":
		return f.BodyHTML
	case "canonical":
		return f.Canonical
	case "robots":
		return f.Robots
	case "schema_jsonld":
		return f.SchemaJSONLD
	case "redirect_to":
		return f.RedirectTo
	case "sitemap":
		return f.Sitemap
	case "status":
		s := f.Status
		return &s
	}
	return nil
}

type Resource struct {
	ResourceSummary
	Version string `json:"version"`
	Fields  Fields `json:"fields"`
}

// ChangeFields maps a field name to its new value; a nil value removes it.
type ChangeFields map[string]*string

type changeRequest struct {
	DryRun      *bool        `json:"dry_run"`
	BaseVersion *string      `json:"base_version"`
	Fields      ChangeFields `json:"fields"`
}

type ChangeResult struct {
	Applied         bool         `json:"applied"`
	DryRun          bool         `json:"dry_run"`
	PreviousVersion string       `json:"previous_version"`
	NewVersion      *string      `json:"new_version"`
	Before          ChangeFields `json:"before"`
	After           ChangeFields `json:"after"`
}

// Draft is an unpublished piece of content a person sent from the platform. BodyHTML holds only
// h2, h3, p, ul, ol, li, strong and a; sanitize it anyway.
type Draft struct {
	Type            ResourceType `json:"type"`
	Title           string       `json:"title"`
	MetaDescription *string      `json:"meta_description"`
	H1              *string      `json:"h1"`
	BodyHTML        string       `json:"body_html"`
}

// DraftResult is what the site stored. EditURL is the draft's address in the site's admin, if it has one.
type DraftResult struct {
	ID      string       `json:"id"`
	Type    ResourceType `json:"type"`
	Status  string       `json:"status"`
	EditURL *string      `json:"edit_url"`
}

type Limits struct {
	RequestsPerMinute int `json:"requests_per_minute"`
	MaxPageSize       int `json:"max_page_size"`
}

type manifest struct {
	Protocol      string            `json:"protocol"`
	SDK           map[string]string `json:"sdk"`
	Capabilities  []Capability      `json:"capabilities"`
	ResourceTypes []ResourceType    `json:"resource_types"`
	Limits        Limits            `json:"limits"`
}

// Registration is what the site keeps after the handshake: the platform's public key, never a secret.
type Registration struct {
	SiteID            string `json:"site_id"`
	KeyID             string `json:"key_id"`
	PlatformPublicKey string `json:"platform_public_key"`
	PlatformURL       string `json:"platform_url"`
	RegisteredAt      string `json:"registered_at"`
}

// RegisterResponse is the platform's answer to Register.
type RegisterResponse struct {
	SiteID            string `json:"site_id"`
	KeyID             string `json:"key_id"`
	PlatformPublicKey string `json:"platform_public_key"`
	Protocol          string `json:"protocol"`
}
