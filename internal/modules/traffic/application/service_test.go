package application

import (
	"strings"
	"testing"
	"time"

	trafficdomain "github.com/dujiao-next/internal/modules/traffic/domain"
)

type trafficStoreStub struct {
	row *trafficdomain.PageView
}

func (s *trafficStoreStub) CreatePageView(row *trafficdomain.PageView) error {
	s.row = row
	return nil
}

func TestTrackPageViewHashesVisitorAndNormalizesHost(t *testing.T) {
	repo := &trafficStoreStub{}
	service := NewService(repo, "test-secret")
	now := time.Date(2026, time.August, 27, 8, 0, 0, 0, time.UTC)
	visitorID := "visitor-1234567890abcdef"
	if err := service.TrackPageView(TrackPageViewInput{
		VisitorID: visitorID,
		SiteHost:  "WWW.DUYUNAI.NET:443",
		Now:       now,
	}); err != nil {
		t.Fatalf("track page view: %v", err)
	}
	if repo.row == nil {
		t.Fatal("expected page view row")
	}
	if repo.row.VisitorHash == visitorID || len(repo.row.VisitorHash) != 64 {
		t.Fatalf("visitor hash was not anonymized: %q", repo.row.VisitorHash)
	}
	if strings.Contains(repo.row.VisitorHash, visitorID) {
		t.Fatalf("visitor hash leaked raw id: %q", repo.row.VisitorHash)
	}
	if repo.row.SiteHost != "www.duyunai.net" {
		t.Fatalf("site host want www.duyunai.net got %q", repo.row.SiteHost)
	}
	if !repo.row.CreatedAt.Equal(now) {
		t.Fatalf("created at want %v got %v", now, repo.row.CreatedAt)
	}
}

func TestTrackPageViewRejectsInvalidVisitorID(t *testing.T) {
	repo := &trafficStoreStub{}
	service := NewService(repo, "test-secret")
	if err := service.TrackPageView(TrackPageViewInput{VisitorID: "short"}); err != ErrVisitorIDInvalid {
		t.Fatalf("want ErrVisitorIDInvalid got %v", err)
	}
	if repo.row != nil {
		t.Fatal("invalid visitor id should not be persisted")
	}
}
