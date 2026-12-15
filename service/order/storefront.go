package orderservice

import (
	"context"
	"fmt"
	"sync"

	"github.com/abolfazlnorzad/steve/entity"
	cartparam "github.com/abolfazlnorzad/steve/param/cart"
	commonparam "github.com/abolfazlnorzad/steve/param/common"
	discountparam "github.com/abolfazlnorzad/steve/param/discount"
	orderparam "github.com/abolfazlnorzad/steve/param/order"
	paymentparam "github.com/abolfazlnorzad/steve/param/payment"
	productparam "github.com/abolfazlnorzad/steve/param/product"
	settingparam "github.com/abolfazlnorzad/steve/param/setting"
	userparam "github.com/abolfazlnorzad/steve/param/user"
	"github.com/abolfazlnorzad/steve/pkg/logger"
	"github.com/abolfazlnorzad/steve/pkg/richerror"
	adminnotifyservice "github.com/abolfazlnorzad/steve/service/adminnotify"
)

type StoreFrontService struct {
	cartProvider     StorefrontCartProvider
	discountProvider StorefrontDiscountProvider
	productProvider  StorefrontProductProvider
	repo             OrderReadWriter
	userProvider     StorefrontUserProvider
	shippingProvider ShippingProvider
	paymentProvider  StorefrontPaymentProvider
	inventory        InventoryRecorder
	images           ProductImageReader
	notifier         AdminNotifier
}

// AdminNotifier tells the shop's admins about a customer action by SMS.
type AdminNotifier interface {
	Notify(e adminnotifyservice.Event)
}

// SetAdminNotifier wires the admin SMS in after construction.
func (s *StoreFrontService) SetAdminNotifier(n AdminNotifier) {
	s.notifier = n
}

type ShippingProvider interface {
	FindByID(ctx context.Context, req settingparam.FindByIDShippingRequest) (settingparam.FindByIDShippingResponse, error)
}

type StorefrontCartProvider interface {
	GetMyActiveCart(ctx context.Context, req cartparam.MyActiveCartRequest) (cartparam.MyActiveCartResponse, error)
	UpdateCartStatus(ctx context.Context, req cartparam.UpdateCartStatusRequest) (cartparam.UpdateCartStatusResponse, error)
}

type StorefrontDiscountProvider interface {
	GetByCode(ctx context.Context, req discountparam.GetSingleDiscountByCodeRequest) (discountparam.GetSingleDiscountByCodeResponse, error)
	GetValidDiscountsForCart(ctx context.Context, req discountparam.GetValidDiscountsForSpecificCartRequest) (discountparam.GetValidDiscountsForSpecificCartResponse, error)
	CalculateDiscountAmount(ctx context.Context, d entity.Discount, cart entity.Cart) (int64, error)
	UpdateDiscountUsageAfterRegisterOrder(ctx context.Context, req discountparam.UpdateDiscountUsageAfterRegisterOrderRequest) (discountparam.UpdateDiscountUsageAfterRegisterOrderResponse, error)
}
type StorefrontProductProvider interface {
	GetVariantsByIDs(ctx context.Context, req productparam.GetVariantsByIDsRequest) (response productparam.GetVariantsByIDsResponse, err error)
	GetProductCategoriesForCartItems(ctx context.Context, req productparam.GetProductCategoriesForCartItemsRequest) (productparam.GetProductCategoriesForCartItemsResponse, error)
	UpdateProductVariantQuantityAfterRegisterOrder(ctx context.Context, req productparam.UpdateProductVariantQuantityAfterRegisterOrderRequest) (productparam.UpdateProductVariantQuantityAfterRegisterOrderResponse, error)
}
type StorefrontUserProvider interface {
	FindAddressByID(ctx context.Context, req userparam.FindAddressByIDRequest) (userparam.FindAddressByIDResponse, error)
}

type StorefrontPaymentProvider interface {
	GetPaymentsByOrderID(ctx context.Context, req paymentparam.GetPaymentsByOrderIDRequest) (paymentparam.GetPaymentsByOrderIDResponse, error)
}

func New(cartProvider StorefrontCartProvider,
	discountProvider StorefrontDiscountProvider,
	productProvider StorefrontProductProvider,
	repo OrderReadWriter, userProvider StorefrontUserProvider,
	shippingProvider ShippingProvider,
) StoreFrontService {
	return StoreFrontService{
		cartProvider:     cartProvider,
		discountProvider: discountProvider,
		productProvider:  productProvider,
		repo:             repo,
		userProvider:     userProvider,
		shippingProvider: shippingProvider,
	}
}

func (s *StoreFrontService) SetPaymentProvider(p StorefrontPaymentProvider) {
	s.paymentProvider = p
}

// SetInventoryRecorder wires the stock ledger in after construction, keeping
// the order service free of a hard dependency on the inventory domain.
func (s *StoreFrontService) SetInventoryRecorder(r InventoryRecorder) {
	s.inventory = r
}

// recordSale books the sale in the inventory ledger without ever failing the
// order: the customer has bought the item either way.
func (s StoreFrontService) recordSale(ctx context.Context, order entity.Order) {
	if s.inventory == nil {
		return
	}
	if err := s.inventory.RecordOrderSale(ctx, order); err != nil {
		logger.L().Error("failed to record inventory movements for order", "order_id", order.ID, "err", err)
	}
}

func (s StoreFrontService) RegisterOrder(ctx context.Context, req orderparam.RegisterOrderRequest) (orderparam.RegisterOrderResponse, error) {
	const op = "orderservice.RegisterOrder"
	userID, _ := ctx.Value("user_id").(string)
	activeCartResp, gCErr := s.cartProvider.GetMyActiveCart(ctx, cartparam.MyActiveCartRequest{UserID: userID})
	if gCErr != nil {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(gCErr)
	}
	if req.DiscountCode != "" {
		discountResp, gDErr := s.discountProvider.GetByCode(ctx, discountparam.GetSingleDiscountByCodeRequest{Code: req.DiscountCode})
		if gDErr != nil {
			return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(gDErr)
		}

		dErr := discountResp.Discount.CheckIsValidForUser(userID, activeCartResp.Cart.Subtotal)
		if dErr != nil {
			return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(dErr)
		}
	}
	var cartItem []entity.CartItem
	var isFreightCart bool
	for _, item := range activeCartResp.Cart.Items {
		if item.RequiresFreightShipping {
			isFreightCart = true
		}
		cartItem = append(cartItem, entity.CartItem{
			ProductID:         item.ProductID,
			VariantID:         item.VariantID,
			Quantity:          item.Quantity,
			ProductName:       item.ProductName,
			VariantAttributes: item.VariantAttributes,
			PriceAtTime:       item.PriceAtTime,
		})
	}
	cart := entity.Cart{
		ID:     activeCartResp.Cart.ID,
		UserID: activeCartResp.Cart.User.ID,
		Items:  cartItem,
		Status: entity.CartStatus(activeCartResp.Cart.Status),
	}
	summary, err := s.FinalizeCartForCheckout(ctx, cart, req.DiscountCode)
	if err != nil {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(err)
	}

	if !summary.IsReady {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).
			WithKind(richerror.KindInvalid).
			WithMessageKey("order.cart_not_ready_for_checkout").
			WithMeta(map[string]any{"summary": summary})
	}

	// A cart holding nothing but services has nothing to deliver, so it must
	// not be forced to name a postal address or pay a shipping fee.
	var (
		address  entity.Address
		shipment entity.Shipping
		shipCost uint

		isPostPayShipping bool
	)
	if !isServiceOnly(summary.Items) {
		add, aErr := s.userProvider.FindAddressByID(ctx, userparam.FindAddressByIDRequest{UserID: userID, AddressID: req.AddressID})
		if aErr != nil {
			return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(aErr)
		}
		shipping, sErr := s.shippingProvider.FindByID(ctx, settingparam.FindByIDShippingRequest{ShippingID: req.ShippingID})
		if sErr != nil {
			return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(sErr)
		}
		address = add.Address
		shipment = shipping.Shipping
		quote := shipment.Quote(address.Province, address.City, isFreightCart)
		if !quote.IsAvailable {
			return orderparam.RegisterOrderResponse{}, richerror.New(op).
				WithKind(richerror.KindInvalid).
				WithMessageKey("order.shipping_not_available")
		}
		shipCost = uint(quote.PayableCost)
		isPostPayShipping = quote.Pricing == entity.ShippingPricingPostPay
	}

	newOrder := entity.Order{
		UserID:            userID,
		CartID:            cart.ID,
		Items:             buildOrderItems(summary.Items),
		ShippingAddress:   address,
		SubtotalAmount:    uint(summary.Subtotal),
		ShippingAmount:    shipCost,
		AppliedDiscounts:  summary.AppliedDiscounts,
		FinalAmount:       uint(summary.FinalPrice) + shipCost,
		Shipping:          shipment,
		IsPostPayShipping: isPostPayShipping,
		Status:            entity.OrderStatusPendingPayment,
	}
	newOrder.BeforeCreate()
	if err := s.repo.Create(ctx, newOrder); err != nil {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(err)
	}

	if _, err = s.productProvider.UpdateProductVariantQuantityAfterRegisterOrder(ctx, productparam.UpdateProductVariantQuantityAfterRegisterOrderRequest{Order: newOrder}); err != nil {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(err)
	}

	s.recordSale(ctx, newOrder)

	s.discountProvider.UpdateDiscountUsageAfterRegisterOrder(ctx, discountparam.UpdateDiscountUsageAfterRegisterOrderRequest{AppliedDiscount: newOrder.AppliedDiscounts})

	if _, err = s.cartProvider.UpdateCartStatus(ctx, cartparam.UpdateCartStatusRequest{
		CartID: cart.ID,
		Status: entity.PendingPayment,
	}); err != nil {
		return orderparam.RegisterOrderResponse{}, richerror.New(op).WithWarpError(err)
	}

	return orderparam.RegisterOrderResponse{OrderID: newOrder.ID}, nil
}

// isServiceOnly reports whether every line of the checkout is a service, in
// which case the order has nothing physical to ship.
func isServiceOnly(items []entity.CheckoutItemResult) bool {
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		if item.Kind != entity.ProductKindService {
			return false
		}
	}
	return true
}

// applySourcing freezes onto the checkout line where its units will come from
// and what they cost, so the order — and every later accounting report — no
// longer depends on catalog state that may change afterwards.
func applySourcing(item *entity.CheckoutItemResult, v entity.Variant) {
	item.CostAtTime = uint(v.UnitCost())
	item.SupplierID = v.SupplierID

	// A variant with no stock semantics at all is a service line.
	if v.GetStockMode() == entity.StockModeNone {
		item.Kind = entity.ProductKindService
		item.Supply = entity.SupplySourceService
		return
	}

	item.Kind = entity.ProductKindPhysical
	fromStock, external := v.SplitSupply(uint64(item.Quantity))
	item.StockQuantity = uint(fromStock)
	item.ExternalQuantity = uint(external)

	switch {
	case external == 0:
		item.Supply = entity.SupplySourceStock
	case fromStock == 0:
		item.Supply = entity.SupplySourceExternal
	default:
		item.Supply = entity.SupplySourceMixed
	}

	// Units bought in on the spot cost the supply price, not the average of
	// what is sitting on the shelf.
	if external > 0 && v.SupplyCost > 0 && fromStock == 0 {
		item.CostAtTime = uint(v.SupplyCost)
	}
}

func buildOrderItems(checkoutItems []entity.CheckoutItemResult) []entity.OrderItem {
	orderItems := make([]entity.OrderItem, len(checkoutItems))
	for i, item := range checkoutItems {
		orderItems[i] = entity.OrderItem{
			ProductID:         item.ProductID,
			VariantID:         item.VariantID,
			Quantity:          uint(item.Quantity),
			ProductName:       item.ProductName,
			VariantAttributes: item.VariantAttributes,
			PriceAtTime:       uint(item.PriceAtTime),
			DiscountAmount:    item.DiscountAmount,
			ManualDiscount:    uint(max(int64(0), item.ManualDiscount)),
			IsCustom:          item.IsCustom,
			Kind:              item.Kind,
			CostAtTime:        item.CostAtTime,
			Supply:            item.Supply,
			StockQuantity:     item.StockQuantity,
			ExternalQuantity:  item.ExternalQuantity,
			SupplierID:        item.SupplierID,
		}
	}
	return orderItems
}

func (s StoreFrontService) FinalizeCartForCheckout(ctx context.Context, cart entity.Cart, discountCode string) (entity.CheckoutSummary, error) {
	const op = "order.service.FinalizeCartForCheckout"

	summary := entity.CheckoutSummary{IsReady: true}
	summary.Subtotal = int64(cart.CalculateSubtotal())

	if err := s.validateCartItems(ctx, cart, &summary); err != nil {
		return entity.CheckoutSummary{}, richerror.New(op).WithWarpError(err)
	}

	if !summary.IsReady {
		summary.FinalPrice = summary.Subtotal
		return summary, nil
	}

	if discountCode != "" {
		discountResp, gErr := s.discountProvider.GetByCode(ctx, discountparam.GetSingleDiscountByCodeRequest{Code: discountCode})
		if gErr != nil {
			return entity.CheckoutSummary{}, richerror.New(op).WithWarpError(gErr)
		}
		if vErr := discountResp.Discount.CheckIsValidForUser(cart.UserID, uint(summary.Subtotal)); vErr != nil {
			return entity.CheckoutSummary{}, richerror.New(op).WithWarpError(vErr)
		}
	}

	validDiscountsResp, err := s.discountProvider.GetValidDiscountsForCart(ctx, discountparam.GetValidDiscountsForSpecificCartRequest{
		DiscountCode: discountCode,
		Cart:         cart,
	})
	if err != nil {
		return entity.CheckoutSummary{}, richerror.New(op).WithWarpError(err)
	}

	// CheckIsValidForUser above only covers the code's own state (active/dates/usage
	// limit/minimum purchase/user restriction); it doesn't know whether the code is
	// scoped to specific products/categories that aren't in this cart. Catch that case
	// here too, otherwise a code that fails only this check would silently apply as if
	// nothing was entered instead of telling the user why (see GetValidDiscountsForCart /
	// isDiscountValid for the product/category scoping check).
	if discountCode != "" {
		codeIsUsable := false
		for _, d := range validDiscountsResp.Discounts {
			if d.Code == discountCode {
				codeIsUsable = true
				break
			}
		}
		if !codeIsUsable {
			return entity.CheckoutSummary{}, richerror.New(op).
				WithKind(richerror.KindBadRequest).
				WithMessageKey("discount.not_applicable_to_cart_items")
		}
	}

	s.calculateFinalPrice(ctx, &cart, &summary, validDiscountsResp.Discounts, discountCode)

	return summary, nil
}

func (s StoreFrontService) validateCartItems(ctx context.Context, cart entity.Cart, summary *entity.CheckoutSummary) error {
	variantIDs := make([]string, 0, len(cart.Items))
	for _, item := range cart.Items {
		if item.IsCustom {
			continue
		}
		variantIDs = append(variantIDs, item.VariantID)
	}

	respProduct, err := s.productProvider.GetVariantsByIDs(ctx, productparam.GetVariantsByIDsRequest{IDs: variantIDs})
	currentVariants := respProduct.Variants
	if err != nil {
		return err
	}

	for _, item := range cart.Items {
		itemResult := entity.CheckoutItemResult{CartItem: item}
		if item.IsCustom {
			summary.Items = append(summary.Items, itemResult)
			continue
		}
		currentVariant, ok := currentVariants[item.VariantID]
		if !ok {
			return fmt.Errorf("could not find variant %s for product %s", item.VariantID, item.ProductID)
		}

		// A variant is sellable either out of stock or by being sourced on
		// demand / backordered from a supplier, so "not enough in the
		// warehouse" is no longer the same thing as "can't be sold".
		if !currentVariant.CanSell(uint64(item.Quantity)) {
			itemResult.HasStockIssue = true
			summary.IsReady = false
		}
		applySourcing(&itemResult, currentVariant)
		if currentVariant.Price != uint64(item.PriceAtTime) {
			itemResult.HasPriceChanged = true
			itemResult.CurrentPrice = int64(currentVariant.Price)
			summary.IsReady = false
		} else {
			itemResult.CurrentPrice = int64(currentVariant.Price)
		}
		summary.Items = append(summary.Items, itemResult)
	}
	return nil
}

func (s StoreFrontService) applyDiscounts(cart *entity.Cart, summary *entity.CheckoutSummary, allValidDiscounts []entity.Discount, userCode string) {
	currentPrice := summary.Subtotal
	appliedDiscounts := make([]entity.AppliedDiscount, 0)
	var coupon *entity.Discount

	autoDiscounts := make([]entity.Discount, 0)
	for _, d := range allValidDiscounts {
		if d.Code != "" && d.Code == userCode {
			c := d
			coupon = &c
		} else if d.Code == "" {
			autoDiscounts = append(autoDiscounts, d)
		}
	}

	for _, discount := range autoDiscounts {
		discountAmount, err := s.discountProvider.CalculateDiscountAmount(context.Background(), discount, *cart)
		if err != nil {
			logger.L().Error("cann't apply discount - discount id : ", discount.ID)
		}
		if discountAmount > 0 {
			currentPrice -= discountAmount
			appliedDiscounts = append(appliedDiscounts, entity.AppliedDiscount{
				DiscountID:   discount.ID,
				DiscountCode: discount.Code,
				Amount:       discountAmount,
			})
		}
	}

	if coupon != nil {
		discountAmount, err := s.discountProvider.CalculateDiscountAmount(context.Background(), *coupon, *cart)
		if err != nil {
			logger.L().Error("cann't apply discount - discount id : ", coupon.ID)
		}
		if discountAmount > 0 {
			currentPrice -= discountAmount
			appliedDiscounts = append(appliedDiscounts, entity.AppliedDiscount{
				DiscountID:   coupon.ID,
				DiscountCode: coupon.Code,
				Amount:       discountAmount,
			})
		}
	}

	summary.FinalPrice = currentPrice
	summary.AppliedDiscounts = appliedDiscounts
}

func (s *StoreFrontService) calculateFinalPrice(ctx context.Context, cart *entity.Cart, summary *entity.CheckoutSummary, allValidDiscounts []entity.Discount, userCode string) error {
	const op = "orderservice.calculateFinalPrice"

	productCategories, err := s.productProvider.GetProductCategoriesForCartItems(ctx, productparam.GetProductCategoriesForCartItemsRequest{Items: cart.Items})
	if err != nil {
		return richerror.New(op).WithWarpError(err)
	}

	var autoDiscounts []entity.Discount
	var coupon *entity.Discount
	for _, d := range allValidDiscounts {
		discountCopy := d
		if d.Code != "" && d.Code == userCode {
			coupon = &discountCopy
		} else if d.Code == "" {
			autoDiscounts = append(autoDiscounts, discountCopy)
		}
	}

	var totalDiscountAmount int64 = 0
	appliedDiscountsMap := make(map[string]entity.AppliedDiscount)

	for i, item := range summary.Items {
		var itemTotalDiscount int64 = 0
		itemBasePrice := item.PriceAtTime * int64(item.Quantity)

		var bestAutoDiscountAmount int64 = 0
		var bestAutoDiscount *entity.Discount = nil
		for _, autoDiscount := range autoDiscounts {
			if s.isDiscountApplicableToItem(autoDiscount, item.CartItem, productCategories.CategoryIDs[item.ProductID], cart.UserID) {
				currentDiscountAmount := autoDiscount.CalculateAmount(uint(itemBasePrice), item.VariantID)
				if currentDiscountAmount > uint(bestAutoDiscountAmount) {
					bestAutoDiscountAmount = int64(currentDiscountAmount)
					bestAutoDiscount = &autoDiscount
				}
			}
		}

		if bestAutoDiscount != nil {
			itemTotalDiscount += bestAutoDiscountAmount
			ad := appliedDiscountsMap[bestAutoDiscount.ID]
			ad.DiscountID = bestAutoDiscount.ID
			ad.Amount += bestAutoDiscountAmount
			appliedDiscountsMap[bestAutoDiscount.ID] = ad
		}

		if coupon != nil && coupon.ApplicableTo == entity.ApplicableToProducts {
			if s.isDiscountApplicableToItem(*coupon, item.CartItem, productCategories.CategoryIDs[item.ProductID], cart.UserID) {
				priceForItemCoupon := itemBasePrice - itemTotalDiscount
				couponAmountOnItem := coupon.CalculateAmount(uint(priceForItemCoupon), item.VariantID)
				if coupon.Type == entity.FixedAmountDiscount {
					couponAmountOnItem = couponAmountOnItem * uint(item.Quantity)
				}
				itemTotalDiscount += int64(couponAmountOnItem)
				ad := appliedDiscountsMap[coupon.ID]
				ad.DiscountID = coupon.ID
				ad.DiscountCode = coupon.Code
				ad.Amount += int64(couponAmountOnItem)
				appliedDiscountsMap[coupon.ID] = ad
			}
		}

		if itemTotalDiscount > itemBasePrice {
			itemTotalDiscount = itemBasePrice
		}
		summary.Items[i].DiscountAmount = uint(itemTotalDiscount)
		totalDiscountAmount += itemTotalDiscount
	}
	currentSubtotal := summary.Subtotal - totalDiscountAmount

	if coupon != nil && coupon.ApplicableTo == entity.ApplicableToUsers {
		cartLevelDiscountAmount := int64(coupon.CalculateAmount(uint(currentSubtotal), ""))

		if cartLevelDiscountAmount > currentSubtotal {
			cartLevelDiscountAmount = currentSubtotal
		}

		ad := appliedDiscountsMap[coupon.ID]
		ad.DiscountID = coupon.ID
		ad.DiscountCode = coupon.Code
		ad.Amount += cartLevelDiscountAmount
		appliedDiscountsMap[coupon.ID] = ad

		totalDiscountAmount += cartLevelDiscountAmount
	}

	summary.DiscountedSubtotal = uint(summary.Subtotal - totalDiscountAmount)
	summary.FinalPrice = int64(summary.DiscountedSubtotal)

	summary.AppliedDiscounts = make([]entity.AppliedDiscount, 0, len(appliedDiscountsMap))
	for _, ad := range appliedDiscountsMap {
		summary.AppliedDiscounts = append(summary.AppliedDiscounts, ad)
	}

	return nil
}

func (s *StoreFrontService) isDiscountApplicableToItem(
	d entity.Discount,
	item entity.CartItem,
	itemCategoryIDs []string,
	userID string,
) bool {
	if len(d.ApplicableUserIDs) > 0 {
		userIsAllowed := false
		for _, allowedUserID := range d.ApplicableUserIDs {
			if userID == allowedUserID {
				userIsAllowed = true
				break
			}
		}
		if !userIsAllowed {
			return false
		}
	}

	switch d.ApplicableTo {

	case entity.ApplicableToProducts:
		if len(d.ApplicableProductIDs) == 0 {
			// no specific products selected -> applies to every product
			return true
		}

		for _, sdi := range d.ApplicableProductIDs {
			if sdi.ProductID != item.ProductID {
				continue
			}
			if sdi.VariantID == nil {
				return true
			}

			if *sdi.VariantID == item.VariantID {
				return true
			}
		}

		return false

	case entity.ApplicableToCategories:
		if len(d.ApplicableCategoryIDs) == 0 {
			// no specific categories selected -> applies to every category
			return true
		}

		allowedCategorySet := make(map[string]struct{}, len(d.ApplicableCategoryIDs))
		for _, catID := range d.ApplicableCategoryIDs {
			allowedCategorySet[catID] = struct{}{}
		}

		for _, catID := range itemCategoryIDs {
			if _, ok := allowedCategorySet[catID]; ok {
				return true
			}
		}

		return false

	case entity.ApplicableToUsers:
		return true

	default:
		return false
	}
}

func (s StoreFrontService) GetUserOrders(ctx context.Context, req orderparam.GetUserOrderRequest) (orderparam.GetUserOrderResponse, error) {
	const op = "orderservice.GetUserOrder"
	resp, err := s.repo.GetUserOrderWithDetails(ctx, req.UserID, req.Pagination)
	if err != nil {
		return orderparam.GetUserOrderResponse{}, richerror.New(op).WithWarpError(err)
	}

	for i := range resp.Orders {

		payments, err := s.paymentProvider.GetPaymentsByOrderID(ctx, paymentparam.GetPaymentsByOrderIDRequest{OrderID: resp.Orders[i].ID})
		if err != nil {
			return orderparam.GetUserOrderResponse{}, richerror.New(op).WithWarpError(err)
		}

		resp.Orders[i].Payments = payments.Payments
	}

	s.attachThumbnailsStorefront(ctx, resp.Orders)

	return orderparam.GetUserOrderResponse{
		Pagination: commonparam.PaginationResponse{
			PageSize:   req.Pagination.GetPageSize(),
			PageNumber: req.Pagination.GetPageNumber(),
			Total:      uint(resp.TotalCount),
		},
		Orders: resp.Orders,
	}, nil

}
func (s StoreFrontService) GetUserOrderStatics(ctx context.Context, req orderparam.GetUserOrderStaticsRequest) (orderparam.GetUserOrderStaticsResponse, error) {
	const op = "orderservice.GetUserOrderStatics"
	var pCount, cCounter, dCounter uint64

	var wg sync.WaitGroup

	wg.Add(3)

	go func() {
		defer wg.Done()
		count, err := s.repo.GetUserOrderStatics(ctx, req.UserID, entity.OrderStatusProcessing)
		if err != nil {
			logger.L().Error("failed to get processing order statistics", "error", err, "user_id", req.UserID)
			return
		}
		pCount = count
	}()

	go func() {
		defer wg.Done()
		count, err := s.repo.GetUserOrderStatics(ctx, req.UserID, entity.OrderStatusDelivered)
		if err != nil {
			logger.L().Error("failed to get delivered order statistics", "error", err, "user_id", req.UserID)
			return
		}
		dCounter = count
	}()

	go func() {
		defer wg.Done()
		count, err := s.repo.GetUserOrderStatics(ctx, req.UserID, entity.OrderStatusRefunded)
		if err != nil {
			logger.L().Error("failed to get refunded order statistics", "error", err, "user_id", req.UserID)
			return
		}
		cCounter = count
	}()

	wg.Wait()

	return orderparam.GetUserOrderStaticsResponse{
		OrderProcessing: pCount,
		OrderDelivered:  dCounter,
		OrderRefunded:   cCounter,
	}, nil

}

func (s StoreFrontService) GetOrderByID(ctx context.Context, req orderparam.GetOrderByIDRequest) (orderparam.GetOrderByIDResponse, error) {
	const op = "orderservice.GetOrderByID"
	o, err := s.repo.GetOrderByID(ctx, req.ID)
	if err != nil {
		return orderparam.GetOrderByIDResponse{}, richerror.New(op).WithWarpError(err)
	}
	return orderparam.GetOrderByIDResponse{
		Order: o,
	}, nil
}

func (s StoreFrontService) UpdateOrderStatus(ctx context.Context, req orderparam.UpdateStatusRequest) (orderparam.UpdateStatusResponse, error) {
	const op = "orderservice.UpdateOrderStatus"
	if err := s.repo.UpdateOrderStatus(ctx, req.OrderID, req.Status); err != nil {
		return orderparam.UpdateStatusResponse{}, richerror.New(op).WithWarpError(err)
	}
	if req.Status == entity.OrderStatusCancelled {
		if err := s.repo.SetCancelReason(ctx, req.OrderID, entity.CancelReasonUser); err != nil {
			logger.L().Error("failed to set cancel reason", "order_id", req.OrderID, "err", err)
		}
		if s.notifier != nil {
			e := adminnotifyservice.Event{Title: "لغو سفارش توسط مشتری", Detail: "سفارش " + req.OrderID}
			if o, oErr := s.repo.GetOrderByID(ctx, req.OrderID); oErr == nil {
				e.UserID = o.UserID
			}
			s.notifier.Notify(e)
		}
	}
	return orderparam.UpdateStatusResponse{}, nil
}
