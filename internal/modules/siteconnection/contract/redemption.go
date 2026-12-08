package contract

import (
	"context"
	domain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

type RedemptionStore interface {
	ReserveRedemption(context.Context, *domain.SupplierRedemption, string) (bool, error)
	FindRedemption(context.Context, string, uint) (*domain.SupplierRedemption, error)
	FinishRedemption(context.Context, *domain.SupplierRedemption) error
}
