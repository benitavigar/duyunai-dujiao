package gormstore

import (
	"context"
	"errors"
	"time"

	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store 是 SiteConnection 的 GORM 持久化实现。
type Store struct {
	db *gorm.DB
}

var _ siteconnectioncontract.Repository = (*Store)(nil)

// New 创建连接仓库。
func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

// GetByID 根据 ID 获取
func (r *Store) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	var conn siteconnectiondomain.Connection
	if err := r.db.Where("deleted_at IS NULL").First(&conn, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &conn, nil
}

// GetByApiKey 根据 ApiKey 获取连接
func (r *Store) GetByApiKey(apiKey string) (*siteconnectiondomain.Connection, error) {
	var conn siteconnectiondomain.Connection
	if err := r.db.Where("deleted_at IS NULL AND api_key = ?", apiKey).First(&conn).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &conn, nil
}

// Create 创建连接
func (r *Store) Create(conn *siteconnectiondomain.Connection) error {
	return r.db.Create(conn).Error
}

// Update 更新连接
func (r *Store) Update(conn *siteconnectiondomain.Connection) error {
	return r.db.Save(conn).Error
}

// Delete 软删除连接
func (r *Store) Delete(id uint) error {
	return r.db.Model(&siteconnectiondomain.Connection{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Update("deleted_at", time.Now()).Error
}

// List 列表查询
func (r *Store) List(filter siteconnectioncontract.ListFilter) ([]siteconnectiondomain.Connection, int64, error) {
	var conns []siteconnectiondomain.Connection
	var total int64

	q := r.db.Model(&siteconnectiondomain.Connection{}).Where("deleted_at IS NULL")
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	q = q.Order("created_at DESC")
	if filter.Page > 0 && filter.PageSize > 0 {
		q = q.Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize)
	}

	if err := q.Find(&conns).Error; err != nil {
		return nil, 0, err
	}

	return conns, total, nil
}

// ListActive 获取所有启用的连接
func (r *Store) ListActive() ([]siteconnectiondomain.Connection, error) {
	var conns []siteconnectiondomain.Connection
	if err := r.db.Where("deleted_at IS NULL AND status = ?", "active").Find(&conns).Error; err != nil {
		return nil, err
	}
	return conns, nil
}

func (r *Store) ReserveRedemption(ctx context.Context, receipt *siteconnectiondomain.SupplierRedemption, keyCheck string) (bool, error) {
	var won bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		guard := siteconnectiondomain.SupplierRedemptionKey{ID: 1, KeyCheck: keyCheck}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&guard).Error; err != nil {
			return err
		}
		var stored siteconnectiondomain.SupplierRedemptionKey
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

func (r *Store) FindRedemption(ctx context.Context, digest string, id uint) (*siteconnectiondomain.SupplierRedemption, error) {
	var receipt siteconnectiondomain.SupplierRedemption
	res := r.db.WithContext(ctx).Where("card_digest = ? AND connection_id = ?", digest, id).Limit(1).Find(&receipt)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &receipt, nil
}

func (r *Store) FinishRedemption(ctx context.Context, receipt *siteconnectiondomain.SupplierRedemption) error {
	return r.db.WithContext(ctx).Model(&siteconnectiondomain.SupplierRedemption{}).Where("card_digest = ? AND connection_id = ? AND state = ?", receipt.CardDigest, receipt.ConnectionID, "unknown").
		Updates(map[string]any{"state": receipt.State, "order_no": receipt.OrderNo, "reference_id": receipt.ReferenceID}).Error
}
