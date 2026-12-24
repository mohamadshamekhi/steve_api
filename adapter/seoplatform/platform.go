package seoplatform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	seo "github.com/abolfazlnorzad/steve/pkg/seoplatform"
	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/mongo"
)

type Config struct {
	// Enabled mounts the protocol under /.well-known/seo-platform/v1. Off by default.
	Enabled bool `koanf:"enabled"`
	// PlatformURL is the SEO platform, e.g. https://uni.stevemobile.com.
	PlatformURL string `koanf:"platform_url"`
	// SiteURL is the storefront origin used for page addresses, e.g. https://stevemobile.com.
	SiteURL string `koanf:"site_url"`
	// AdminURL is the backoffice origin used for a draft's edit link, e.g. https://backoffice.stevemobile.com.
	AdminURL string `koanf:"admin_url"`
	// PublicBaseURL is where the platform reaches this API, e.g. https://api.stevemobile.com.
	PublicBaseURL string `koanf:"public_base_url"`
	// StoragePath keeps the registration (site id, key id, platform public key). Put it on a persistent volume.
	StoragePath string `koanf:"storage_path"`
}

// Capabilities Steve allows. The platform cannot use anything else, whatever it is granted.
var Capabilities = []seo.Capability{seo.ReadPages, seo.ReadContent, seo.UpdateMetadata, seo.UpdateContent, seo.CreateDraft,
	seo.ManageSchema, seo.ManageRedirects, seo.ManageSitemap, seo.PublishContent}

// redisNonces shares seen nonces between instances and across restarts.
type redisNonces struct{ c *redis.Client }

func (n redisNonces) Seen(key string, ttl time.Duration) (bool, error) {
	ok, err := n.c.SetNX(context.Background(), "seoplatform:nonce:"+key, 1, ttl).Result()
	if err != nil {
		return false, err
	}
	return !ok, nil
}

// New builds the protocol handler. rdb may be nil (in-process nonces, one instance only).
func New(cfg Config, db *mongo.Database, rdb *redis.Client) (*seo.Platform, error) {
	if cfg.StoragePath == "" || cfg.SiteURL == "" {
		return nil, errors.New("seoplatform: storage_path and site_url are required")
	}
	o := seo.Options{
		PlatformURL:   cfg.PlatformURL,
		Storage:       seo.FileStorage(cfg.StoragePath),
		Capabilities:  Capabilities,
		Resources:     NewResources(db, cfg.SiteURL, cfg.AdminURL),
		ResourceTypes: ResourceTypes,
	}
	if rdb != nil {
		o.Nonces = redisNonces{rdb}
	}
	return seo.New(o)
}

// Mount serves the protocol outside every auth middleware: the SDK checks each request's signature itself.
func Mount(e *echo.Echo, p http.Handler) {
	e.Any(seo.MountPath+"/*", echo.WrapHandler(p))
}

// Register runs the one-time handshake with the code shown in the platform and saves the registration.
func Register(ctx context.Context, cfg Config, code string, out io.Writer) error {
	if code == "" {
		return errors.New("usage: main seo-register <code from the platform>")
	}
	p, err := seo.New(seo.Options{PlatformURL: cfg.PlatformURL, Storage: seo.FileStorage(cfg.StoragePath), Capabilities: Capabilities, Resources: &Resources{}, ResourceTypes: ResourceTypes})
	if err != nil {
		return err
	}
	r, err := p.Register(ctx, code, cfg.PublicBaseURL, nil)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "registered with the SEO platform: site %s, key %s\n", r.SiteID, r.KeyID)
	return nil
}
