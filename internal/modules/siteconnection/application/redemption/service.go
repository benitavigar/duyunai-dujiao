package redemption

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/dujiao-next/internal/crypto"
	contract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	domain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/upstream"
	"github.com/google/uuid"
)

type OperatorRedemption struct {
	Card       string `json:"cdk"`
	Vendor     string `json:"kind"`
	AccountRef string `json:"account_ref"`
	Confirmed  bool   `json:"confirmed"`
}

type Service struct {
	connRepo        contract.RedemptionStore
	encryptKey      []byte
	supplierAdapter func(uint) (upstream.Adapter, error)
}

func NewService(store contract.RedemptionStore, key []byte, lookup func(uint) (upstream.Adapter, error)) *Service {
	return &Service{connRepo: store, encryptKey: key, supplierAdapter: lookup}
}

var cardCharacters = regexp.MustCompile(`^[A-Za-z0-9_-]{4,256}$`)
var referenceCharacters = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func digestValue(key []byte, tag, text string) string {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("siteconnection/hhyy/" + tag + "\x00" + text))
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) redemptionKey(card string) (string, contract.RedemptionStore, error) {
	r := s.connRepo
	if r == nil || len(s.encryptKey) != 32 || hmac.Equal(s.encryptKey, crypto.DeriveKey("")) || !cardCharacters.MatchString(card) {
		return "", nil, contract.ErrInvalid
	}
	// Case and separator variants must not create a second reservation.
	canonical := strings.NewReplacer("-", "", "_", "").Replace(strings.ToUpper(card))
	if len(canonical) < 4 {
		return "", nil, contract.ErrInvalid
	}
	return digestValue(s.encryptKey, "card", canonical), r, nil
}

func (s *Service) RedeemHHYY(ctx context.Context, connID, operatorID uint, input OperatorRedemption) (*domain.SupplierRedemption, error) {
	input.Card = strings.TrimSpace(input.Card)
	id, err := uuid.Parse(input.AccountRef)
	if !input.Confirmed || operatorID == 0 || err != nil || id == uuid.Nil || !strings.EqualFold(id.String(), input.AccountRef) || (input.Vendor != "chatgpt" && input.Vendor != "claude") {
		return nil, contract.ErrInvalid
	}
	digest, store, err := s.redemptionKey(input.Card)
	if err != nil {
		return nil, err
	}
	a, err := s.supplierAdapter(connID)
	if err != nil {
		return nil, err
	}
	redeemer, ok := a.(upstream.HHYYRedeemer)
	if !ok {
		return nil, contract.ErrInvalid
	}
	return runRedemption(ctx, store, redeemer, connID, operatorID, digest, digestValue(s.encryptKey, "key-check", "v1"), upstream.IdentifierRedemption{Code: input.Card, Vendor: input.Vendor, AccountIdentifier: id.String()})
}

func runRedemption(ctx context.Context, store contract.RedemptionStore, redeemer upstream.HHYYRedeemer, connID, operatorID uint, digest, keyCheck string, in upstream.IdentifierRedemption) (*domain.SupplierRedemption, error) {
	receipt := &domain.SupplierRedemption{CardDigest: digest, ConnectionID: connID, OperatorID: operatorID, State: "unknown"}
	acquired, err := store.ReserveRedemption(ctx, receipt, keyCheck)
	if err != nil {
		return nil, err
	}
	if !acquired {
		existing, err := store.FindRedemption(ctx, digest, connID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return existing, nil
		}
		return &domain.SupplierRedemption{State: "duplicate"}, nil
	}
	result, err := redeemer.RedeemIdentifier(ctx, in)
	if err != nil || result == nil {
		return receipt, nil
	}
	switch result.State {
	case "accepted", "rejected", "duplicate", "confirmation_required", "unknown":
		receipt.State = result.State
	default:
		return receipt, nil
	}
	safeRef := func(v string) string {
		lower := strings.ToLower(v)
		if !referenceCharacters.MatchString(v) || strings.Contains(lower, strings.ToLower(in.Code)) || strings.Contains(lower, strings.ToLower(in.AccountIdentifier)) {
			return ""
		}
		return v
	}
	receipt.OrderNo = safeRef(result.OrderNo)
	receipt.ReferenceID = safeRef(result.ReferenceID)
	if receipt.State == "accepted" && receipt.OrderNo == "" {
		receipt.State = "unknown"
	}
	// Even if the browser disconnected, retain the outcome for receipt lookup.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := store.FinishRedemption(finish, receipt); err != nil {
		// The initial reservation was already committed; no retries are possible.
		return &domain.SupplierRedemption{State: "unknown"}, nil
	}
	return receipt, nil
}

func (s *Service) LookupHHYYReceipt(ctx context.Context, connID uint, card string) (*domain.SupplierRedemption, error) {
	digest, store, err := s.redemptionKey(strings.TrimSpace(card))
	if err != nil {
		return nil, err
	}
	r, err := store.FindRedemption(ctx, digest, connID)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return &domain.SupplierRedemption{State: "not_found"}, nil
	}
	return r, nil
}
