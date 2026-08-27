package gormstore

import (
	trafficcontract "github.com/dujiao-next/internal/modules/traffic/contract"
	trafficdomain "github.com/dujiao-next/internal/modules/traffic/domain"

	"gorm.io/gorm"
)

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

func (s *Store) CreatePageView(pageView *trafficdomain.PageView) error {
	if s == nil || s.db == nil || pageView == nil {
		return nil
	}
	return s.db.Create(pageView).Error
}

var _ trafficcontract.Store = (*Store)(nil)
