package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type hongyunV3 struct{ querySupplier }

func (a *hongyunV3) call(ctx context.Context, method, path string, input, output any) (string, error) {
	if a.bearer == "" {
		return "", errors.New("请先设置鸿运 AI v3 的 API Key")
	}
	var result struct {
		OK      *bool           `json:"ok"`
		TraceID string          `json:"trace_id"`
		Data    json.RawMessage `json:"data"`
	}
	if err := a.request(ctx, method, path, input, &result); err != nil {
		return "", err
	}
	if result.OK == nil {
		return "", errSupplierResponse
	}
	if !*result.OK {
		return "", errors.New("鸿运 AI 拒绝了本次查询")
	}
	if len(result.Data) == 0 || string(result.Data) == "null" || json.Unmarshal(result.Data, output) != nil {
		return "", errSupplierResponse
	}
	if !safeOrderNo.MatchString(result.TraceID) {
		result.TraceID = ""
	}
	return result.TraceID, nil
}

func (a *hongyunV3) Ping(ctx context.Context) (*PingResult, error) {
	var merchant struct{}
	if _, err := a.call(ctx, http.MethodGet, "/me", nil, &merchant); err != nil {
		return nil, err
	}
	return &PingResult{SiteName: "HongyunAI", ProtocolVersion: "v3"}, nil
}

func (*hongyunV3) ListProducts(context.Context, ListProductsOpts) (*ProductListResult, error) {
	return &ProductListResult{Items: []UpstreamProduct{}}, nil
}

func (a *hongyunV3) LookupOrder(ctx context.Context, no string) (*SupplierOrderStatus, error) {
	if len(no) < 4 || len(no) > 64 || !safeOrderNo.MatchString(no) {
		return nil, errors.New("鸿运订单号格式无效")
	}
	var data struct {
		OrderID      string `json:"order_id"`
		Status       string `json:"status"`
		Final        *bool  `json:"final"`
		CardReleased *bool  `json:"card_released"`
	}
	trace, err := a.call(ctx, http.MethodGet, "/orders/"+no, nil, &data)
	if err != nil {
		return nil, err
	}
	if data.OrderID != "" && data.OrderID != no {
		return nil, errSupplierResponse
	}
	status := &SupplierOrderStatus{OrderNo: no, Status: data.Status, ReferenceID: trace, CardReleased: data.CardReleased}
	switch data.Status {
	case "processing", "verifying":
	case "succeeded", "failed":
		status.Final = true
		status.Success = data.Status == "succeeded"
	default:
		return nil, errSupplierResponse
	}
	if data.Final != nil && *data.Final != status.Final {
		return nil, errSupplierResponse
	}
	return status, nil
}

func (a *hongyunV3) CheckCard(ctx context.Context, code string) (*SupplierCardStatus, error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 512 {
		return nil, errors.New("卡密格式无效")
	}
	var data json.RawMessage
	if _, err := a.call(ctx, http.MethodPost, "/cards/check", map[string][]string{"cdks": {code}}, &data); err != nil {
		return nil, err
	}
	// The OpenAPI response schema is unspecified. Only accept one unambiguous
	// card result from the common single and batch response shapes.
	type card struct {
		Status string `json:"status"`
	}
	var rows []card
	if len(data) > 0 && data[0] == '[' {
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, errSupplierResponse
		}
	} else {
		var batch struct {
			Status  string `json:"status"`
			Cards   []card `json:"cards"`
			Results []card `json:"results"`
			Items   []card `json:"items"`
		}
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, errSupplierResponse
		}
		rows = append(rows, batch.Cards...)
		rows = append(rows, batch.Results...)
		rows = append(rows, batch.Items...)
		if batch.Status != "" {
			rows = append(rows, card{Status: batch.Status})
		}
	}
	if len(rows) != 1 {
		return nil, errSupplierResponse
	}
	switch rows[0].Status {
	case "available", "used", "processing", "invalid":
		return &SupplierCardStatus{Status: rows[0].Status}, nil
	default:
		return nil, errSupplierResponse
	}
}
