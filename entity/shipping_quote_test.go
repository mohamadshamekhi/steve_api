package entity

import "testing"

func TestShippingQuote(t *testing.T) {
	sari := []ShippingCity{{Province: "مازندران", City: "ساری"}}
	free := func(sh Shipping) Shipping { sh.IsActive, sh.IsFree = true, true; return sh }

	tests := []struct {
		name           string
		sh             Shipping
		province, city string
		freight        bool
		want           ShippingQuote
	}{
		{"free everywhere", free(Shipping{Cost: 50}), "تهران", "تهران", false, ShippingQuote{true, ShippingPricingFree, 0}},
		{"free city", free(Shipping{Cost: 50, FreeScope: "cities", FreeCities: sari}), "مازندران", "ساری", false, ShippingQuote{true, ShippingPricingFree, 0}},
		{"free city district, arabic yeh", free(Shipping{FreeScope: "cities", FreeCities: sari}), "مازندران", "ساري  2", false, ShippingQuote{true, ShippingPricingFree, 0}},
		{"similar city name is not free", free(Shipping{FreeScope: "cities", FreeCities: sari}), "مازندران", "ساری سو", false, ShippingQuote{}},
		{"same city, other province", free(Shipping{Cost: 50, FreeScope: "cities", FreeCities: sari}), "تهران", "ساری", false, ShippingQuote{true, ShippingPricingPaid, 50}},
		{"other city pays cost", free(Shipping{Cost: 50, FreeScope: "cities", FreeCities: sari}), "تهران", "تهران", false, ShippingQuote{true, ShippingPricingPaid, 50}},
		{"other city post-pay", free(Shipping{Cost: 50, IsPostPay: true, FreeScope: "cities", FreeCities: sari}), "تهران", "تهران", false, ShippingQuote{true, ShippingPricingPostPay, 0}},
		{"other city without a price", free(Shipping{FreeScope: "cities", FreeCities: sari}), "تهران", "تهران", false, ShippingQuote{}},
		{"no address yet", free(Shipping{FreeScope: "cities", FreeCities: sari}), "", "", false, ShippingQuote{}},
		{"post-pay", Shipping{IsActive: true, IsPostPay: true, Cost: 50}, "تهران", "تهران", false, ShippingQuote{true, ShippingPricingPostPay, 0}},
		{"paid", Shipping{IsActive: true, Cost: 50}, "تهران", "تهران", false, ShippingQuote{true, ShippingPricingPaid, 50}},
		{"freight cart turns paid into post-pay", Shipping{IsActive: true, Cost: 50}, "تهران", "تهران", true, ShippingQuote{true, ShippingPricingPostPay, 0}},
		{"freight method hidden for normal cart", Shipping{Name: "ارسال باربری", IsActive: true, IsPostPay: true}, "تهران", "تهران", false, ShippingQuote{}},
		{"freight method for freight cart", Shipping{Name: "ارسال باربری", IsActive: true, IsPostPay: true}, "تهران", "تهران", true, ShippingQuote{true, ShippingPricingPostPay, 0}},
		{"inactive", Shipping{IsPostPay: true}, "تهران", "تهران", false, ShippingQuote{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.sh.Quote(tt.province, tt.city, tt.freight); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
