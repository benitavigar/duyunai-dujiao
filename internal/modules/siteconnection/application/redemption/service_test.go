package redemption

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dujiao-next/internal/crypto"
	domain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	"github.com/dujiao-next/internal/upstream"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type redeemFunc func(context.Context, upstream.IdentifierRedemption) (*upstream.IdentifierRedemptionResult, error)

func (f redeemFunc) RedeemIdentifier(ctx context.Context, r upstream.IdentifierRedemption) (*upstream.IdentifierRedemptionResult, error) {
	return f(ctx, r)
}

func TestDurableRedemptionReceipts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "receipts.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.SupplierRedemption{}, &domain.SupplierRedemptionKey{}); err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { sql.Close() })
	store := gormstore.New(db)
	service := NewService(store, crypto.DeriveKey("test-only-strong-key"), nil)
	in := upstream.IdentifierRedemption{Code: "TEST-A1B2", Vendor: "claude", AccountIdentifier: "5da33694-229d-4878-b39c-38ea85d2a422"}
	digest, _, err := service.redemptionKey(in.Code)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := service.redemptionKey("test_a1b2")
	if err != nil || other != digest {
		t.Fatal("equivalent spelling produced a new key")
	}
	check := digestValue(service.encryptKey, "key-check", "v1")
	var calls atomic.Int32
	redeem := redeemFunc(func(context.Context, upstream.IdentifierRedemption) (*upstream.IdentifierRedemptionResult, error) {
		calls.Add(1)
		return nil, errors.New("post interrupted")
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := runRedemption(context.Background(), store, redeem, 1, 1, digest, check, in)
			if err != nil || r.State != "unknown" {
				t.Errorf("expected reserved unknown receipt, got %v %v", r, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("redeemed %d times", calls.Load())
	}
	loaded := NewService(gormstore.New(db), crypto.DeriveKey("test-only-strong-key"), nil)
	r, err := loaded.LookupHHYYReceipt(context.Background(), 1, in.Code)
	if err != nil || r.State != "unknown" {
		t.Fatalf("receipt not durable %v %v", r, err)
	}
	r, err = runRedemption(context.Background(), store, redeem, 2, 3, digest, check, in)
	if err != nil || r.State != "duplicate" || calls.Load() != 1 {
		t.Fatal("global duplicate guard failed")
	}
	r, err = loaded.LookupHHYYReceipt(context.Background(), 2, in.Code)
	if err != nil || r.State != "not_found" {
		t.Fatal("leaked another connection's receipt")
	}
	r, err = runRedemption(context.Background(), store, redeem, 1, 1, "differentdigest", "changed-key", in)
	if err == nil || r != nil || calls.Load() != 1 {
		t.Fatal("key rotation unlocked card")
	}
	testAccepted := redeemFunc(func(context.Context, upstream.IdentifierRedemption) (*upstream.IdentifierRedemptionResult, error) {
		return &upstream.IdentifierRedemptionResult{State: "accepted", OrderNo: "ORDER-123"}, nil
	})
	digest, _, _ = service.redemptionKey("TEST-C3D4")
	in.Code = "TEST-C3D4"
	r, err = runRedemption(context.Background(), store, testAccepted, 1, 1, digest, check, in)
	if err != nil || r.State != "accepted" {
		t.Fatal("acceptance not saved")
	}
	r, err = loaded.LookupHHYYReceipt(context.Background(), 1, in.Code)
	if err != nil || r.OrderNo != "ORDER-123" {
		t.Fatal("receipt order not available")
	}
	payload, _ := json.Marshal(r)
	for _, forbidden := range []string{in.Code, in.AccountIdentifier, digest} {
		if strings.Contains(string(payload), forbidden) {
			t.Fatal("receipt exposed a protected identifier")
		}
	}
}

func TestHHYYRequiresExplicitOperatorConfirmationAndUUID(t *testing.T) {
	svc := NewService(nil, crypto.DeriveKey("test-key"), nil)
	base := OperatorRedemption{Card: "TEST-ABCD", Vendor: "claude", AccountRef: "5da33694-229d-4878-b39c-38ea85d2a422", Confirmed: true}
	for _, alter := range []func(*OperatorRedemption){func(i *OperatorRedemption) { i.Confirmed = false }, func(i *OperatorRedemption) { i.AccountRef = "some-session" }, func(i *OperatorRedemption) { i.Vendor = "chatgpt_ph" }} {
		i := base
		alter(&i)
		if _, err := svc.RedeemHHYY(context.Background(), 1, 1, i); err == nil {
			t.Fatal("unapproved request accepted")
		}
	}
}
