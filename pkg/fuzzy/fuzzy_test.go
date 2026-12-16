package fuzzy

import "testing"

func TestScore(t *testing.T) {
	cases := []struct {
		q, text string
		want    bool
	}{
		{"ادپتور", "آداپتور شارژ ۲۰ وات USB-C اپل", true},
		{"اداپتور", "آداپتور شارژ ۲۰ وات اپل", true},
		{"آداپتر", "آداپتور شارژ ۲۰ وات اپل", true},
		{"آدپتور", "آداپتور شارژ ۲۰ وات اپل", true},
		{"ادابتور شارز", "آداپتور شارژ ۲۰ وات اپل", true},
		{"آداپتور شراژ", "آداپتور شارژ ۲۰ وات اپل", true},
		{"samsong", "Samsung Galaxy S24", true},
		{"iphne 15", "iPhone 15 Pro", true},
		{"گوشی", "آداپتور شارژ", false},
		{"ایفون", "iphone", false},
	}
	for _, c := range cases {
		got := Score(c.q, c.text) > 0
		t.Logf("%q vs %q = %.2f", c.q, c.text, Score(c.q, c.text))
		if got != c.want {
			t.Errorf("%q vs %q: got %v want %v", c.q, c.text, got, c.want)
		}
	}
}
