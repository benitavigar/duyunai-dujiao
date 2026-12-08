package domain

import "time"

// SupplierRedemption is an operator receipt. Do not persist the source card,
// account identifier, or provider response body.
type SupplierRedemption struct {
	CardDigest   string    `gorm:"size:64;primaryKey" json:"-"`
	ConnectionID uint      `gorm:"not null;index" json:"-"`
	OperatorID   uint      `gorm:"not null" json:"-"`
	State        string    `gorm:"size:32;not null" json:"state"`
	OrderNo      string    `gorm:"size:128" json:"order_no,omitempty"`
	ReferenceID  string    `gorm:"size:128" json:"reference_id,omitempty"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
}

// A changed application encryption key must not silently create a second
// digest namespace for already-submitted cards.
type SupplierRedemptionKey struct {
	ID       uint   `gorm:"primaryKey;autoIncrement:false"`
	KeyCheck string `gorm:"size:64;not null"`
}
