package entity

import (
	"regexp"
	"strings"
)

// ShippingFreeScope says where a free shipping method is actually free.
type ShippingFreeScope string

const (
	ShippingFreeScopeAll    ShippingFreeScope = "all"    // همه شهرها
	ShippingFreeScopeCities ShippingFreeScope = "cities" // فقط شهرهای انتخاب‌شده
)

// ShippingCity is a city a method is free for. The province is kept because
// some city names repeat across provinces.
type ShippingCity struct {
	Province string `bson:"province" json:"province"`
	City     string `bson:"city" json:"city"`
}

// ShippingPricing is how the shipping fee of one order is settled.
type ShippingPricing string

const (
	ShippingPricingFree    ShippingPricing = "free"     // رایگان
	ShippingPricingPostPay ShippingPricing = "post_pay" // پس کرایه
	ShippingPricingPaid    ShippingPricing = "paid"     // پرداخت آنلاین
)

// ShippingQuote is what a method costs for one destination and cart.
type ShippingQuote struct {
	IsAvailable bool            `json:"is_available"`
	Pricing     ShippingPricing `json:"pricing"`
	// PayableCost is the amount added to the online payment, in Toman.
	PayableCost uint64 `json:"payable_cost"`
}

// FreightKeyword marks, by name, the methods meant only for oversized carts.
const FreightKeyword = "باربری"

// Quote prices the method for a destination. Checkout display and order
// registration both go through it, so they can never disagree.
//
// freight is true when the cart holds an item that only ships via freight
// (باربری); its fee is collected on delivery unless the method is free there.
func (sh *Shipping) Quote(province, city string, freight bool) ShippingQuote {
	if !sh.IsActive || (!freight && strings.Contains(sh.Name, FreightKeyword)) {
		return ShippingQuote{}
	}
	if sh.isFreeFor(province, city) {
		return ShippingQuote{IsAvailable: true, Pricing: ShippingPricingFree}
	}
	if sh.IsPostPay || freight {
		return ShippingQuote{IsAvailable: true, Pricing: ShippingPricingPostPay}
	}
	// A method that is free only for some cities and has no price set is not
	// offered elsewhere; otherwise it would silently be free for everyone.
	if sh.Cost == 0 {
		return ShippingQuote{}
	}
	return ShippingQuote{IsAvailable: true, Pricing: ShippingPricingPaid, PayableCost: sh.Cost}
}

func (sh *Shipping) isFreeFor(province, city string) bool {
	if !sh.IsFree {
		return false
	}
	if sh.FreeScope != ShippingFreeScopeCities {
		return true
	}
	p, c := normalizePlace(province), normalizeCity(city)
	if c == "" {
		return false
	}
	for _, fc := range sh.FreeCities {
		if normalizeCity(fc.City) == c && (fc.Province == "" || normalizePlace(fc.Province) == p) {
			return true
		}
	}
	return false
}

var (
	placeReplacer = strings.NewReplacer("ي", "ی", "ك", "ک", "‌", " ")
	// The address form lists districts as cities ("ساری 1", "تهران 12").
	districtSuffix = regexp.MustCompile(`\s+[0-9۰-۹]+$`)
)

func normalizePlace(s string) string {
	return strings.Join(strings.Fields(placeReplacer.Replace(s)), " ")
}

func normalizeCity(s string) string {
	return districtSuffix.ReplaceAllString(normalizePlace(s), "")
}
