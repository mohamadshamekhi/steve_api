package settingservice

import (
	"context"
	"strings"

	"github.com/abolfazlnorzad/steve/entity"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
	settingparam "github.com/abolfazlnorzad/steve/param/setting"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
)

type BackofficeShippingService struct {
	repo ShippingReaderWriter
}

func NewBackofficeShippingService(repo ShippingReaderWriter) BackofficeShippingService {
	return BackofficeShippingService{
		repo: repo,
	}
}

func (s BackofficeShippingService) Create(ctx context.Context, req settingparam.AddShippingRequest) (settingparam.AddShippingResponse, error) {
	const op = "BackofficeShippingService.Create"
	shipping := entity.Shipping{
		Name:        req.Name,
		Description: req.Description,
		Cost:        req.Cost,
		IsActive:    req.IsActive,
		IsFree:      req.IsFree,
		FreeScope:   req.FreeScope,
		FreeCities:  req.FreeCities,
		IsPostPay:   req.IsPostPay,
	}
	if err := checkShippingPricing(op, &shipping); err != nil {
		return settingparam.AddShippingResponse{}, err
	}
	shipping.BeforeCreate()
	if err := s.repo.Create(ctx, shipping); err != nil {
		return settingparam.AddShippingResponse{}, err
	}
	return settingparam.AddShippingResponse{}, nil
}

func (s BackofficeShippingService) Update(ctx context.Context, req settingparam.UpdateShippingRequest) (settingparam.UpdateShippingResponse, error) {
	const op = "BackofficeShippingService.Update"
	shipping, err := s.repo.FindByID(ctx, req.ShippingID)
	if err != nil {
		return settingparam.UpdateShippingResponse{}, richerror.New(op).WithWarpError(err)
	}
	if req.Name != nil {
		shipping.Name = *req.Name
	}

	if req.Cost != nil {
		shipping.Cost = *req.Cost
	}
	if req.Description != nil {
		shipping.Description = *req.Description
	}
	if req.IsActive != nil {
		shipping.IsActive = *req.IsActive
	}
	if req.IsFree != nil {
		shipping.IsFree = *req.IsFree
	}
	if req.FreeScope != nil {
		shipping.FreeScope = *req.FreeScope
	}
	if req.FreeCities != nil {
		shipping.FreeCities = *req.FreeCities
	}
	if req.IsPostPay != nil {
		shipping.IsPostPay = *req.IsPostPay
	}
	// Only when the pricing is touched, so deactivating a method never fails.
	if req.IsFree != nil || req.FreeScope != nil || req.FreeCities != nil || req.IsPostPay != nil {
		if err = checkShippingPricing(op, &shipping); err != nil {
			return settingparam.UpdateShippingResponse{}, err
		}
	}
	if err = s.repo.Update(ctx, shipping); err != nil {
		return settingparam.UpdateShippingResponse{}, richerror.New(op).WithWarpError(err)
	}
	return settingparam.UpdateShippingResponse{}, nil
}

func (s BackofficeShippingService) FindByID(ctx context.Context, req settingparam.FindByIDShippingRequest) (settingparam.FindByIDShippingResponse, error) {
	const op = "BackofficeShippingService.FindByID"
	shipping, err := s.repo.FindByID(ctx, req.ShippingID)
	if err != nil {
		return settingparam.FindByIDShippingResponse{}, richerror.New(op).WithWarpError(err)
	}
	return settingparam.FindByIDShippingResponse{
		Shipping: shipping,
	}, nil
}

func (s BackofficeShippingService) GetAll(ctx context.Context, req settingparam.GetAllShippingRequest) (settingparam.GetAllShippingResponse, error) {
	const op = "BackofficeShippingService.GetAll"
	shippings, err := s.repo.GetAll(ctx, req.Filter, req.Pagination)
	if err != nil {
		return settingparam.GetAllShippingResponse{}, richerror.New(op).WithWarpError(err)
	}
	return settingparam.GetAllShippingResponse{
		Pagination: commonparam.PaginationResponse{
			PageSize:   req.Pagination.GetPageSize(),
			PageNumber: req.Pagination.GetPageNumber(),
			Total:      uint(shippings.TotalCount),
		},
		Shipping: shippings.Shipping,
	}, nil
}

// checkShippingPricing validates the merged free/post-pay settings and drops
// the parts that no longer apply.
func checkShippingPricing(op string, sh *entity.Shipping) error {
	invalid := func(key string) error {
		return richerror.New(op).WithKind(richerror.KindInvalid).WithMessageKey(key)
	}
	if !sh.IsFree {
		sh.FreeScope, sh.FreeCities = "", nil
		return nil
	}
	switch sh.FreeScope {
	case "", entity.ShippingFreeScopeAll:
		if sh.IsPostPay {
			return invalid("shipping.free_all_and_post_pay")
		}
		sh.FreeScope, sh.FreeCities = entity.ShippingFreeScopeAll, nil
	case entity.ShippingFreeScopeCities:
		if len(sh.FreeCities) == 0 {
			return invalid("shipping.free_cities_required")
		}
		for _, c := range sh.FreeCities {
			if strings.TrimSpace(c.City) == "" {
				return invalid("shipping.free_cities_required")
			}
		}
	default:
		return invalid("shipping.invalid_free_scope")
	}
	return nil
}
