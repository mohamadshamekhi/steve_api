package seeder

import (
	"context"
	"fmt"

	"github.com/abolfazlnorzad/steve/entity"
	mongodbshipping "github.com/abolfazlnorzad/steve/repository/mongo/shipping"
)

// FreightShippingName is the always-present shipping method used for
// oversized products that can only be delivered via freight (باربری).
// Products are flagged with entity.Product.RequiresFreightShipping; this
// seeder guarantees a matching shipping option always exists for the admin
// to price and for the storefront to offer.
const FreightShippingName = "ارسال باربری"

func SeedShipping(repo *mongodbshipping.DB) error {
	ctx := context.Background()

	if err := repo.BackfillPricing(ctx); err != nil {
		return fmt.Errorf("failed to backfill shipping pricing: %w", err)
	}

	// Matched by keyword, the same way Shipping.Quote recognises it: the admin may
	// have renamed the method, and that must not create a second one.
	exists, err := repo.ExistsWithNameContaining(ctx, entity.FreightKeyword)
	if err != nil {
		return fmt.Errorf("failed to look up freight shipping method: %w", err)
	}
	if exists {
		return nil
	}

	sh := entity.Shipping{
		Name:        FreightShippingName,
		Description: "ارسال با باربری برای کالاهای بزرگ که نیاز به حمل باربری دارند",
		Cost:        0,
		IsPostPay:   true,
		IsActive:    true,
	}
	sh.BeforeCreate()
	if err := repo.Create(ctx, sh); err != nil {
		return fmt.Errorf("failed to seed freight shipping method: %w", err)
	}
	fmt.Printf("Shipping method '%s' created.\n", FreightShippingName)
	return nil
}
