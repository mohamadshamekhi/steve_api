package redirecthandler

import (
	"net/http"

	"github.com/abolfazlnorzad/steve/delivery/http_server/response"
	"github.com/abolfazlnorzad/steve/pkg/i18n"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	aclservice "github.com/abolfazlnorzad/steve/service/acl"
	authservice "github.com/abolfazlnorzad/steve/service/auth"
	redirectservice "github.com/abolfazlnorzad/steve/service/redirect"
	"github.com/labstack/echo/v4"
)

type Handler struct {
	svc        redirectservice.Service
	translator *i18n.Translator
	authSvc    authservice.Service
	authCfg    authservice.Config
	aclSvc     aclservice.Service
}

func New(svc redirectservice.Service, translator *i18n.Translator, authSvc authservice.Service, authCfg authservice.Config, aclSvc aclservice.Service) Handler {
	return Handler{svc: svc, translator: translator, authSvc: authSvc, authCfg: authCfg, aclSvc: aclSvc}
}

func (h Handler) ok(c echo.Context, data any) error {
	lang := "fa"
	if c.Request().Header.Get("Accept-Language") == "en" {
		lang = "en"
	}
	return c.JSON(http.StatusOK, response.NewSuccessResponse(h.translator.Translate(lang, "global.action_successful", nil), data))
}

func (h Handler) Create(c echo.Context) error {
	const op = "redirecthandler.Create"
	var req redirectservice.CreateRequest
	if err := c.Bind(&req); err != nil {
		return richerror.New(op).WithKind(richerror.KindInvalid).WithMessageKey("validation.invalid_input").WithWarpError(err)
	}
	r, err := h.svc.Create(c.Request().Context(), req)
	if err != nil {
		return err
	}
	return h.ok(c, r)
}

func (h Handler) All(c echo.Context) error {
	list, err := h.svc.All(c.Request().Context())
	if err != nil {
		return err
	}
	return h.ok(c, list)
}

func (h Handler) Delete(c echo.Context) error {
	if err := h.svc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return h.ok(c, map[string]string{"id": c.Param("id")})
}

// Resolve: public, for the storefront. 404 when the path has no redirect.
func (h Handler) Resolve(c echo.Context) error {
	const op = "redirecthandler.Resolve"
	r, ok, err := h.svc.Resolve(c.Request().Context(), c.QueryParam("path"))
	if err != nil {
		return err
	}
	if !ok {
		return richerror.New(op).WithKind(richerror.KindNotFound).WithMessageKey("global.not-found")
	}
	c.Response().Header().Set("Cache-Control", "public, max-age=60")
	return h.ok(c, map[string]any{"to_path": r.ToPath, "status_code": r.StatusCode})
}

// StorefrontAll: public map of every redirect (from → to, code), cached by the storefront middleware.
func (h Handler) StorefrontAll(c echo.Context) error {
	list, err := h.svc.All(c.Request().Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		out = append(out, map[string]any{"from_path": r.FromPath, "to_path": r.ToPath, "status_code": r.StatusCode})
	}
	c.Response().Header().Set("Cache-Control", "public, max-age=60")
	return h.ok(c, out)
}
