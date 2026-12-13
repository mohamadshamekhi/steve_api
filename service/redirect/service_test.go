package redirectservice

import (
	"context"
	"testing"

	"github.com/abolfazlnorzad/steve/entity"
)

type memRepo struct{ rows []entity.Redirect }

func (m *memRepo) Create(_ context.Context, r entity.Redirect) (entity.Redirect, error) {
	r.BeforeCreate()
	m.rows = append(m.rows, r)
	return r, nil
}
func (m *memRepo) FindByFrom(_ context.Context, from string) (entity.Redirect, bool, error) {
	for _, r := range m.rows {
		if r.FromPath == from {
			return r, true, nil
		}
	}
	return entity.Redirect{}, false, nil
}
func (m *memRepo) All(context.Context) ([]entity.Redirect, error) { return m.rows, nil }
func (m *memRepo) RetargetTo(_ context.Context, oldTo, newTo string) error {
	for i := range m.rows {
		if m.rows[i].ToPath == oldTo {
			m.rows[i].ToPath = newTo
		}
	}
	return nil
}
func (m *memRepo) Delete(context.Context, string) error { return nil }

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"https://stevemobile.com/blog/%D9%84%D9%86%D8%B2/?x=1": "/blog/لنز",
		"blog/a/": "/blog/a",
		"/":       "/",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q)=%q want %q", in, got, want)
		}
	}
}

func TestCreateChainsAndLoops(t *testing.T) {
	ctx := context.Background()
	repo := &memRepo{}
	s := New(repo)
	if _, err := s.Create(ctx, CreateRequest{FromPath: "/b", ToPath: "/c"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Create(ctx, CreateRequest{FromPath: "/a", ToPath: "/b"})
	if err != nil || r.ToPath != "/c" || r.StatusCode != 301 {
		t.Fatalf("a should go straight to /c with 301, got %+v %v", r, err)
	}
	if _, err := s.Create(ctx, CreateRequest{FromPath: "/c", ToPath: "/a"}); err == nil {
		t.Fatal("c→a must be refused as a loop")
	}
	if _, err := s.Create(ctx, CreateRequest{FromPath: "/x", ToPath: "/x/"}); err == nil {
		t.Fatal("same path must be refused")
	}
	if _, err := s.Create(ctx, CreateRequest{FromPath: "/a", ToPath: "/d"}); err == nil {
		t.Fatal("duplicate source must be refused")
	}
	if _, err := s.Create(ctx, CreateRequest{FromPath: "/c", ToPath: "/e"}); err != nil {
		t.Fatal(err)
	}
	for _, row := range repo.rows {
		if row.FromPath != "/c" && row.ToPath != "/e" {
			t.Fatalf("old redirects must be retargeted to the final page, got %+v", row)
		}
	}
	if got, ok, _ := s.Resolve(ctx, "https://stevemobile.com/a/"); !ok || got.ToPath != "/e" {
		t.Fatalf("resolve /a → /e, got %+v %v", got, ok)
	}
}
