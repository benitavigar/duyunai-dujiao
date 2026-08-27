package application

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"time"

	trafficcontract "github.com/dujiao-next/internal/modules/traffic/contract"
	trafficdomain "github.com/dujiao-next/internal/modules/traffic/domain"
)

var ErrVisitorIDInvalid = errors.New("visitor id is invalid")

type TrackPageViewInput struct {
	VisitorID string
	SiteHost  string
	Now       time.Time
}

type Service struct {
	repo   trafficcontract.Store
	secret []byte
}

func NewService(repo trafficcontract.Store, secret string) *Service {
	return &Service{repo: repo, secret: []byte(strings.TrimSpace(secret))}
}

func (s *Service) TrackPageView(input TrackPageViewInput) error {
	if s == nil || s.repo == nil {
		return nil
	}
	visitorID := strings.TrimSpace(input.VisitorID)
	if len(visitorID) < 16 || len(visitorID) > 128 || containsControl(visitorID) {
		return ErrVisitorIDInvalid
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	return s.repo.CreatePageView(&trafficdomain.PageView{
		VisitorHash: s.hashVisitorID(visitorID),
		SiteHost:    normalizeHost(input.SiteHost),
		CreatedAt:   now,
	})
}

func (s *Service) hashVisitorID(visitorID string) string {
	key := s.secret
	if len(key) == 0 {
		key = []byte("dujiao-next-traffic-anonymous")
	}
	digest := hmac.New(sha256.New, key)
	_, _ = digest.Write([]byte(visitorID))
	return hex.EncodeToString(digest.Sum(nil))
}

func normalizeHost(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	if len(host) > 255 {
		host = host[:255]
	}
	return host
}

func containsControl(value string) bool {
	for _, char := range value {
		if char < 0x20 || char == 0x7f {
			return true
		}
	}
	return false
}
