package gormstore

import (
	"context"
	"errors"

	domain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *Store) ReserveRedemption(ctx context.Context, receipt *domain.SupplierRedemption, keyCheck string) (bool, error) {
	var won bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		guard := domain.SupplierRedemptionKey{ID: 1, KeyCheck: keyCheck}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&guard).Error; err != nil {
			return err
		}
		var stored domain.SupplierRedemptionKey
		if err := tx.First(&stored, 1).Error; err != nil {
			return err
		}
		if stored.KeyCheck != keyCheck {
			return errors.New("supplier redemption key changed")
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(receipt)
		won = res.RowsAffected == 1
		return res.Error
	})
	return won && err == nil, err
}

func (r *Store) FindRedemption(ctx context.Context, digest string, id uint) (*domain.SupplierRedemption, error) {
	var receipt domain.SupplierRedemption
	res := r.db.WithContext(ctx).Where("card_digest = ? AND connection_id = ?", digest, id).Limit(1).Find(&receipt)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &receipt, nil
}

func (r *Store) FinishRedemption(ctx context.Context, receipt *domain.SupplierRedemption) error {
	return r.db.WithContext(ctx).Model(&domain.SupplierRedemption{}).Where("card_digest = ? AND connection_id = ? AND state = ?", receipt.CardDigest, receipt.ConnectionID, "unknown").
		Updates(map[string]any{"state": receipt.State, "order_no": receipt.OrderNo, "reference_id": receipt.ReferenceID}).Error
}
