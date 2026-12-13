package redirecthandler

import (
	backofficemiddleware "github.com/abolfazlnorzad/steve/delivery/http_server/middleware/backoffice"
	"github.com/abolfazlnorzad/steve/pkg/key"
	"github.com/labstack/echo/v4"
)

// Managing redirects uses the article-update permission: the people (and the growth panel) who
// rename or merge pages are the ones who need them.
func (h Handler) SetRoutes(e *echo.Echo) {
	g := e.Group("/redirect")
	g.POST("/create", h.Create, backofficemiddleware.BackofficeAuth(h.authSvc, h.authCfg), backofficemiddleware.ACL(h.aclSvc, key.UpdateArticle))
	g.GET("", h.All, backofficemiddleware.BackofficeAuth(h.authSvc, h.authCfg), backofficemiddleware.ACL(h.aclSvc, key.UpdateArticle))
	g.DELETE("/:id", h.Delete, backofficemiddleware.BackofficeAuth(h.authSvc, h.authCfg), backofficemiddleware.ACL(h.aclSvc, key.UpdateArticle))
	g.GET("/storefront/resolve", h.Resolve)
	g.GET("/storefront/all", h.StorefrontAll)
}
