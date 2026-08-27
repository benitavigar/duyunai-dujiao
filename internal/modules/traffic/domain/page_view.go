package domain

import "time"

// PageView stores the minimum data required for first-party PV/UV analytics.
// VisitorHash is an HMAC digest; raw visitor identifiers and IP addresses are never persisted.
type PageView struct {
	ID          uint      `gorm:"primarykey" json:"id"`
	VisitorHash string    `gorm:"type:char(64);not null;index:idx_traffic_visitor_created,priority:1" json:"-"`
	SiteHost    string    `gorm:"type:varchar(255);not null;default:'';index" json:"-"`
	CreatedAt   time.Time `gorm:"not null;default:CURRENT_TIMESTAMP;index;index:idx_traffic_visitor_created,priority:2" json:"created_at"`
}

func (PageView) TableName() string {
	return "traffic_page_views"
}
