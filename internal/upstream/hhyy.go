package upstream

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/google/uuid"
)

type hhyySupplier struct{ querySupplier }

type HHYYRedeemer interface {
	RedeemIdentifier(context.Context, IdentifierRedemption) (*IdentifierRedemptionResult, error)
}

type IdentifierRedemption struct {
	Code              string
	Vendor            string
	AccountIdentifier string
}

type IdentifierRedemptionResult struct {
	State       string `json:"state"`
	OrderNo     string `json:"order_no,omitempty"`
	ReferenceID string `json:"reference_id,omitempty"`
}

var hhyyCardCode = regexp.MustCompile(`^[A-Za-z0-9_-]{4,256}$`)

// RedeemIdentifier is called only after reserving the CDK locally. HHYY has no
// idempotency key. A non-definitive response after POST /card/redeem must never
// be treated as permission to submit the request again.
func (a *hhyySupplier) RedeemIdentifier(ctx context.Context, r IdentifierRedemption) (*IdentifierRedemptionResult, error) {
	r.Code = strings.TrimSpace(r.Code)
	id, err := uuid.Parse(r.AccountIdentifier)
	if (r.Vendor != "claude" && r.Vendor != "chatgpt") || !hhyyCardCode.MatchString(r.Code) ||
		err != nil || id == uuid.Nil || !strings.EqualFold(id.String(), r.AccountIdentifier) {
		return nil, errors.New("需要对应渠道的卡密和有效账号 UUID")
	}
	var check struct {
		Code *int `json:"code"`
		Data struct {
			Valid    *bool  `json:"valid"`
			CardType string `json:"card_type"`
			Card     string `json:"code"`
		} `json:"data"`
	}
	if err := a.request(ctx, "POST", "/card/validate", map[string]string{"code": r.Code, "vendor": r.Vendor}, &check); err != nil {
		return nil, err
	}
	if check.Code == nil {
		return nil, errSupplierResponse
	}
	if *check.Code != 0 || check.Data.Valid == nil || !*check.Data.Valid || check.Data.CardType != r.Vendor || (check.Data.Card != "" && check.Data.Card != r.Code) {
		return &IdentifierRedemptionResult{State: "rejected"}, nil
	}
	input := map[string]string{"code": r.Code, "vendor": r.Vendor, "account_identifier": id.String()}
	var reply struct {
		Code *int `json:"code"`
		Data struct {
			Accepted          bool   `json:"accepted"`
			Success           *bool  `json:"success"`
			Confirmation      bool   `json:"requires_overwrite_confirmation"`
			NeedsConfirmation bool   `json:"needs_confirmation"`
			Duplicate         bool   `json:"duplicate"`
			OrderNo           string `json:"out_trade_no"`
			Existing          string `json:"existing_order"`
			SupportID         string `json:"support_id"`
		} `json:"data"`
	}
	result := &IdentifierRedemptionResult{State: "unknown"}
	if err := a.request(ctx, "POST", "/card/redeem", input, &reply); err != nil || reply.Code == nil {
		return result, nil
	}
	switch {
	case *reply.Code == 0 && reply.Data.Accepted && reply.Data.Success != nil && *reply.Data.Success && safeOrderNo.MatchString(reply.Data.OrderNo):
		result.State, result.OrderNo = "accepted", reply.Data.OrderNo
	case *reply.Code == 1 && (reply.Data.Confirmation || reply.Data.NeedsConfirmation):
		result.State = "confirmation_required"
	case *reply.Code == 1 && reply.Data.Duplicate:
		result.State = "duplicate"
	case *reply.Code == 1 && reply.Data.Success != nil && !*reply.Data.Success:
		result.State = "rejected"
	}
	if (result.State == "duplicate" || result.State == "confirmation_required") && safeOrderNo.MatchString(reply.Data.Existing) {
		result.OrderNo = reply.Data.Existing
	}
	if safeOrderNo.MatchString(reply.Data.SupportID) {
		result.ReferenceID = reply.Data.SupportID
	}
	return result, nil
}

func (a *hhyySupplier) read(ctx context.Context, path string, data any) error {
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := a.request(ctx, "GET", path, nil, &envelope); err != nil {
		return err
	}
	if envelope.Code == nil {
		return errSupplierResponse
	}
	if *envelope.Code != 0 {
		return errors.New("HHYY 查询未成功，请核对查询内容")
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" || json.Unmarshal(envelope.Data, data) != nil {
		return errSupplierResponse
	}
	return nil
}

type hhyyGroup struct {
	Vendor string `json:"vendor"`
	Items  []struct {
		ID          string `json:"product_id"`
		Label       string `json:"label"`
		InStock     *bool  `json:"in_stock"`
		SaleEnabled *bool  `json:"sale_enabled"`
		TestMode    bool   `json:"test_mode"`
	} `json:"items"`
}

// CheckCard reconciles an ambiguous submission by CDK, without resubmitting
// it. The supplier response may contain account information; only expose status.
func (a *hhyySupplier) CheckCard(ctx context.Context, code string) (*SupplierCardStatus, error) {
	code = strings.TrimSpace(code)
	if !hhyyCardCode.MatchString(code) {
		return nil, errors.New("HHYY 卡密格式无效")
	}
	var reply struct {
		Code *int `json:"code"`
		Data struct {
			Results []struct {
				Code   string `json:"code"`
				Status string `json:"status"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := a.request(ctx, "POST", "/card/query", map[string][]string{"codes": {code}}, &reply); err != nil {
		return nil, err
	}
	if reply.Code == nil {
		return nil, errSupplierResponse
	}
	if *reply.Code != 0 {
		return nil, errors.New("HHYY 卡密查询失败")
	}
	if len(reply.Data.Results) == 0 {
		return &SupplierCardStatus{Status: "not_found"}, nil
	}
	if len(reply.Data.Results) != 1 || !strings.EqualFold(reply.Data.Results[0].Code, code) {
		return nil, errSupplierResponse
	}
	status := reply.Data.Results[0].Status
	// The enum for card query status isn't documented. Accept only simple
	// status labels, never arbitrary text or echoed card/account data.
	if !safeCardStatus.MatchString(status) || strings.EqualFold(status, code) {
		return nil, errSupplierResponse
	}
	return &SupplierCardStatus{Status: status}, nil
}

var safeCardStatus = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)

func (a *hhyySupplier) Ping(ctx context.Context) (*PingResult, error) {
	var groups []hhyyGroup
	if err := a.read(ctx, "/products", &groups); err != nil {
		return nil, err
	}
	return &PingResult{SiteName: "HHYY", ProtocolVersion: "hhyy"}, nil
}

func (a *hhyySupplier) ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error) {
	var groups []hhyyGroup
	if err := a.read(ctx, "/products", &groups); err != nil {
		return nil, err
	}
	products := make([]UpstreamProduct, 0)
	seen := map[uint]bool{}
	for _, g := range groups {
		for _, p := range g.Items {
			if p.ID == "" || p.Label == "" || g.Vendor == "" {
				return nil, errSupplierResponse
			}
			// This ID is only for displaying the public catalog. Never use it
			// for a redeem request, and do not allow imports (see GetProduct).
			h := sha256.Sum256([]byte(g.Vendor + "\x00" + p.ID))
			id := uint(binary.BigEndian.Uint32(h[:4]))
			if id == 0 || seen[id] {
				return nil, errSupplierResponse
			}
			seen[id] = true
			title := strings.TrimSpace(g.Vendor + " · " + p.Label)
			tags := []string{g.Vendor, p.ID}
			if p.TestMode {
				tags = append(tags, "test_mode")
			}
			if p.InStock != nil && *p.InStock {
				tags = append(tags, "in_stock")
			}
			if p.SaleEnabled != nil && *p.SaleEnabled {
				tags = append(tags, "sale_enabled")
			}
			products = append(products, UpstreamProduct{ID: id, Title: jsonmap.JSON{"zh-CN": title, "zh-TW": title, "en-US": title}, Tags: tags, IsActive: false, SKUs: []UpstreamSKU{}})
		}
	}
	sort.Slice(products, func(i, j int) bool { return products[i].ID < products[j].ID })
	total := len(products)
	page, size := opts.Page, opts.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	// Avoid an overflowing multiplication on unexpected page numbers.
	start := total
	if page-1 <= total/size {
		start = min(total, (page-1)*size)
	}
	return &ProductListResult{Total: total, Items: products[start : start+min(total-start, size)]}, nil
}

func (a *hhyySupplier) LookupOrder(ctx context.Context, no string) (*SupplierOrderStatus, error) {
	if !safeOrderNo.MatchString(no) {
		return nil, errors.New("HHYY 订单号格式无效")
	}
	var data struct {
		Found                *bool  `json:"found"`
		OrderNo              string `json:"out_trade_no"`
		Status               string `json:"status"`
		VerificationRequired bool   `json:"verification_required"`
		ManualReview         bool   `json:"manual_review"`
		SupportID            string `json:"support_id"`
	}
	if err := a.read(ctx, "/card/order/"+no, &data); err != nil {
		return nil, err
	}
	if data.Found != nil && !*data.Found {
		return nil, errors.New("HHYY 未找到此订单")
	}
	if data.OrderNo != "" && data.OrderNo != no {
		return nil, errSupplierResponse
	}
	status := &SupplierOrderStatus{OrderNo: no, Status: data.Status, ManualReview: data.ManualReview, VerificationRequired: data.VerificationRequired}
	if safeOrderNo.MatchString(data.SupportID) {
		status.ReferenceID = data.SupportID
	}
	switch data.Status {
	case "pending", "processing":
	case "success", "failed", "timeout":
		status.Final = true
		status.Success = data.Status == "success"
	default:
		return nil, errSupplierResponse
	}
	return status, nil
}
