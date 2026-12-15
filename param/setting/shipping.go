package settingparam

import (
	"github.com/abolfazlnorzad/steve/entity"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
)

type AddShippingRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Cost        uint64 `json:"cost"`
	IsActive    bool   `json:"is_active"`

	IsFree     bool                     `json:"is_free"`
	FreeScope  entity.ShippingFreeScope `json:"free_scope"`
	FreeCities []entity.ShippingCity    `json:"free_cities"`
	IsPostPay  bool                     `json:"is_post_pay"`
}

type AddShippingResponse struct {
}

type UpdateShippingRequest struct {
	ShippingID  string  `json:"shipping_id"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Cost        *uint64 `json:"cost"`
	IsActive    *bool   `json:"is_active"`

	IsFree     *bool                     `json:"is_free"`
	FreeScope  *entity.ShippingFreeScope `json:"free_scope"`
	FreeCities *[]entity.ShippingCity    `json:"free_cities"`
	IsPostPay  *bool                     `json:"is_post_pay"`
}

type UpdateShippingResponse struct {
}

type FindByIDShippingRequest struct {
	ShippingID string `json:"shipping_id"`
}

type FindByIDShippingResponse struct {
	Shipping entity.Shipping `json:"shipping"`
}

type GetAllShippingRequest struct {
	Pagination commonparam.PaginationRequest `json:"pagination" ,query:"pagination"`
	Filter     FilterShipping                `json:"filter" ,query:"filter"`
}

type FilterShipping struct {
	IsActive *bool `json:"is_active" query:"is_active"`
}

type GetAllShippingResponse struct {
	Pagination commonparam.PaginationResponse `json:"pagination"`
	Shipping   []entity.Shipping              `json:"shipping" bson:"shipping"`
}

// GetActiveShippingRequest carries the destination the methods are priced for.
type GetActiveShippingRequest struct {
	Province string
	City     string
	// Freight: the cart holds an item that only ships via freight (باربری).
	Freight bool
}

// StorefrontShipping is a method together with its price for the destination.
type StorefrontShipping struct {
	entity.Shipping
	entity.ShippingQuote
}

type GetActiveShippingResponse struct {
	Shipping []StorefrontShipping `json:"shipping"`
}
