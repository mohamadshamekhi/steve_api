package redirectservice

import (
	"context"
	"net/url"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
)

type Repository interface {
	Create(ctx context.Context, r entity.Redirect) (entity.Redirect, error)
	FindByFrom(ctx context.Context, from string) (entity.Redirect, bool, error)
	All(ctx context.Context) ([]entity.Redirect, error)
	RetargetTo(ctx context.Context, oldTo, newTo string) error
	Delete(ctx context.Context, id string) error
}

type Service struct{ repo Repository }

func New(repo Repository) Service { return Service{repo: repo} }

type CreateRequest struct {
	FromPath   string `json:"from_path"`
	ToPath     string `json:"to_path"`
	StatusCode int    `json:"status_code"`
}

// Normalize turns "https://site/a/b/?x" or "a/b/" into "/a/b" (decoded, no query, no trailing slash).
func Normalize(p string) string {
	p = strings.TrimSpace(p)
	if u, err := url.Parse(p); err == nil && u.Path != "" {
		p = u.Path
	}
	if d, err := url.PathUnescape(p); err == nil {
		p = d
	}
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func invalid(op, key string) error {
	return richerror.New(op).WithKind(richerror.KindInvalid).WithMessageKey(key)
}

func (s Service) Create(ctx context.Context, req CreateRequest) (entity.Redirect, error) {
	const op = "redirectservice.Create"
	from, to := Normalize(req.FromPath), Normalize(req.ToPath)
	if from == "/" || len(from) > 500 || len(to) > 500 || strings.TrimSpace(req.FromPath) == "" || strings.TrimSpace(req.ToPath) == "" {
		return entity.Redirect{}, invalid(op, "redirect.invalid_path")
	}
	if from == to {
		return entity.Redirect{}, invalid(op, "redirect.same_path")
	}
	code := req.StatusCode
	if code != 302 {
		code = 301
	}
	// Follow the target to its final destination so a chain (a→b→c) is stored as a→c; refuse loops.
	seen := map[string]bool{from: true}
	for i := 0; i < 10; i++ {
		next, ok, err := s.repo.FindByFrom(ctx, to)
		if err != nil {
			return entity.Redirect{}, err
		}
		if !ok {
			break
		}
		if seen[next.ToPath] {
			return entity.Redirect{}, invalid(op, "redirect.loop")
		}
		seen[to] = true
		to = next.ToPath
	}
	if seen[to] || to == from {
		return entity.Redirect{}, invalid(op, "redirect.loop")
	}
	if _, ok, err := s.repo.FindByFrom(ctx, from); err != nil {
		return entity.Redirect{}, err
	} else if ok {
		return entity.Redirect{}, invalid(op, "redirect.exists")
	}
	r, err := s.repo.Create(ctx, entity.Redirect{FromPath: from, ToPath: to, StatusCode: code})
	if err != nil {
		return r, err
	}
	// Anything that pointed at `from` now goes straight to the final target.
	if err := s.repo.RetargetTo(ctx, from, to); err != nil {
		return r, err
	}
	return r, nil
}

func (s Service) All(ctx context.Context) ([]entity.Redirect, error) { return s.repo.All(ctx) }

func (s Service) Delete(ctx context.Context, id string) error { return s.repo.Delete(ctx, id) }

// Resolve is the public lookup the storefront calls for a path; found=false when there is no redirect.
func (s Service) Resolve(ctx context.Context, path string) (entity.Redirect, bool, error) {
	return s.repo.FindByFrom(ctx, Normalize(path))
}
