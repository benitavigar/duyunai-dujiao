package upstream

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	hongyunService         = "unified"
	hongyunProtocolVersion = "unified-v1"
	hongyunMaxResponseSize = 2 << 20

	hongyunProductChatGPTIOS  uint = 910001
	hongyunProductClaudeIOS   uint = 910002
	hongyunProductChatGPTCard uint = 910003
)

type hongyunProductSpec struct {
	ID          uint
	Code        string
	Title       jsonmap.JSON
	Description jsonmap.JSON
	Form        jsonmap.JSON
}

var hongyunProducts = []hongyunProductSpec{
	{
		ID:   hongyunProductChatGPTIOS,
		Code: "chatgpt_ios",
		Title: localeText(
			"ChatGPT iOS 充值",
			"ChatGPT iOS 儲值",
			"ChatGPT iOS Recharge",
		),
		Description: localeText(
			"通过 HongyunAI 为 ChatGPT iOS 账户充值；每次仅支持一个账户。",
			"透過 HongyunAI 為 ChatGPT iOS 帳戶儲值；每次僅支援一個帳戶。",
			"Recharge one ChatGPT iOS account through HongyunAI.",
		),
		Form: manualForm(
			manualTextField("voucher", "CDK / 卡密", "CDK / 卡密", "Voucher / CDK", "请输入用于充值的 CDK", "請輸入用於儲值的 CDK", "Enter the voucher used for this recharge", true, 2048),
			manualTextareaField("auth_session", "AuthSession JSON", "AuthSession JSON", "AuthSession JSON", "请粘贴完整 AuthSession JSON，切勿通过聊天工具发送", "請貼上完整 AuthSession JSON，切勿透過聊天工具傳送", "Paste the complete AuthSession JSON. Never send it through chat.", true, 500000),
			manualSelectField("overwrite", "覆盖现有订阅", "覆蓋現有訂閱", "Overwrite existing subscription", false, []interface{}{"false", "true"}),
		),
	},
	{
		ID:   hongyunProductClaudeIOS,
		Code: "claude_ios",
		Title: localeText(
			"Claude iOS 充值",
			"Claude iOS 儲值",
			"Claude iOS Recharge",
		),
		Description: localeText(
			"通过 HongyunAI 为 Claude iOS 组织充值；每次仅支持一个组织。",
			"透過 HongyunAI 為 Claude iOS 組織儲值；每次僅支援一個組織。",
			"Recharge one Claude iOS organization through HongyunAI.",
		),
		Form: manualForm(
			manualTextField("voucher", "CDK / 卡密", "CDK / 卡密", "Voucher / CDK", "请输入用于充值的 CDK", "請輸入用於儲值的 CDK", "Enter the voucher used for this recharge", true, 2048),
			manualTextField("organization_id", "Organization ID", "Organization ID", "Organization ID", "请输入 Claude Organization ID", "請輸入 Claude Organization ID", "Enter the Claude Organization ID", true, 255),
		),
	},
	{
		ID:   hongyunProductChatGPTCard,
		Code: "chatgpt_card",
		Title: localeText(
			"ChatGPT 信用卡充值",
			"ChatGPT 信用卡儲值",
			"ChatGPT Card Recharge",
		),
		Description: localeText(
			"通过 HongyunAI 使用信用卡 CDK 充值；账户令牌必须为 zstd64 格式。",
			"透過 HongyunAI 使用信用卡 CDK 儲值；帳戶權杖必須為 zstd64 格式。",
			"Recharge with a card voucher through HongyunAI. The account token must use zstd64 format.",
		),
		Form: manualForm(
			manualTextField("voucher", "CDK / 卡密", "CDK / 卡密", "Voucher / CDK", "请输入用于充值的 CDK", "請輸入用於儲值的 CDK", "Enter the voucher used for this recharge", true, 2048),
			manualTextareaField("account_token", "账户令牌（zstd64）", "帳戶權杖（zstd64）", "Account token (zstd64)", "请输入 zstd64: 开头的账户令牌", "請輸入以 zstd64: 開頭的帳戶權杖", "Enter an account token beginning with zstd64:", true, 500000),
		),
	},
}

// HongyunAIAdapter implements HongyunAI's server-to-server unified partner API.
type HongyunAIAdapter struct {
	baseURL   string
	apiKey    string
	apiSecret string
	client    *http.Client
}

func NewHongyunAIAdapter(conn *siteconnectiondomain.Connection) *HongyunAIAdapter {
	return &HongyunAIAdapter{
		baseURL:   strings.TrimSpace(conn.BaseURL),
		apiKey:    strings.TrimSpace(conn.ApiKey),
		apiSecret: conn.ApiSecret,
		client: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (a *HongyunAIAdapter) Ping(ctx context.Context) (*PingResult, error) {
	if _, _, err := a.availableProductCodes(ctx); err != nil {
		return nil, err
	}
	return &PingResult{
		SiteName:        "HongyunAI",
		ProtocolVersion: hongyunProtocolVersion,
	}, nil
}

func (a *HongyunAIAdapter) ListCategories(context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false, Categories: []UpstreamCategory{}}, nil
}

func (a *HongyunAIAdapter) ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error) {
	available, authoritative, err := a.availableProductCodes(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]UpstreamProduct, 0, len(hongyunProducts))
	for _, spec := range hongyunProducts {
		if authoritative && !available[spec.Code] {
			continue
		}
		items = append(items, hongyunUpstreamProduct(spec))
	}

	total := len(items)
	page := opts.Page
	if page <= 0 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	start := (page - 1) * pageSize
	if start >= total {
		items = []UpstreamProduct{}
	} else {
		end := start + pageSize
		if end > total {
			end = total
		}
		items = items[start:end]
	}

	return &ProductListResult{Total: total, Items: items, IncludesInactive: false}, nil
}

func (a *HongyunAIAdapter) GetProduct(ctx context.Context, productID uint) (*UpstreamProduct, error) {
	spec, ok := hongyunProductByID(productID)
	if !ok {
		return nil, ErrUpstreamProductDeleted
	}
	available, authoritative, err := a.availableProductCodes(ctx)
	if err != nil {
		return nil, err
	}
	if authoritative && !available[spec.Code] {
		return nil, ErrUpstreamProductUnavailable
	}
	product := hongyunUpstreamProduct(spec)
	return &product, nil
}

func (a *HongyunAIAdapter) CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	spec, ok := hongyunProductByID(req.SKUID)
	if !ok {
		return hongyunRejectedOrder("PARAM_INVALID", "unsupported HongyunAI product mapping"), nil
	}
	if req.Quantity != 1 {
		return hongyunRejectedOrder("PARAM_INVALID", "HongyunAI products require quantity 1 per order"), nil
	}
	if strings.TrimSpace(req.DownstreamOrderNo) == "" {
		return hongyunRejectedOrder("PARAM_REQUIRED", "downstream order number is required"), nil
	}

	orderID := hongyunSyntheticOrderID(req.DownstreamOrderNo)
	payload, err := hongyunCreatePayload(spec.Code, hongyunMerchantOrderNo(orderID), req.ManualFormData)
	if err != nil {
		return hongyunRejectedOrder("PARAM_INVALID", err.Error()), nil
	}

	var data hongyunOrderData
	if err := a.doAction(ctx, "create", payload, &data); err != nil {
		var apiErr *hongyunAPIError
		if errors.As(err, &apiErr) {
			return hongyunRejectedOrder(apiErr.Code, apiErr.Message), nil
		}
		return nil, err
	}

	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderID:  orderID,
		OrderNo:  data.OrderNo,
		Status:   hongyunStatus(data.Status),
		Amount:   "0",
		Currency: "CNY",
	}, nil
}

func (a *HongyunAIAdapter) GetOrder(ctx context.Context, orderID uint) (*UpstreamOrderDetail, error) {
	if orderID == 0 {
		return nil, fmt.Errorf("HongyunAI order id is required")
	}
	var data hongyunOrderData
	if err := a.doAction(ctx, "get", map[string]interface{}{
		"merchant_order_no": hongyunMerchantOrderNo(orderID),
	}, &data); err != nil {
		return nil, err
	}

	return &UpstreamOrderDetail{
		OrderID:  orderID,
		OrderNo:  data.OrderNo,
		Status:   hongyunStatus(data.Status),
		Amount:   "0",
		Currency: "CNY",
	}, nil
}

func (a *HongyunAIAdapter) CancelOrder(context.Context, uint) error {
	return errors.New("HongyunAI unified API does not support order cancellation")
}

func (a *HongyunAIAdapter) DownloadImage(context.Context, string) (string, error) {
	return "", errors.New("HongyunAI products do not provide remote images")
}

type hongyunEnvelope struct {
	Code      string          `json:"code"`
	Message   string          `json:"message"`
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

type hongyunOrderData struct {
	OrderNo         string `json:"order_no"`
	MerchantOrderNo string `json:"merchant_order_no"`
	ProductCode     string `json:"product_code"`
	Status          string `json:"status"`
	Message         string `json:"message"`
}

type hongyunAPIError struct {
	Status    int
	Code      string
	Message   string
	RequestID string
}

func (e *hongyunAPIError) Error() string {
	parts := []string{fmt.Sprintf("HongyunAI API status %d", e.Status)}
	if e.Code != "" {
		parts = append(parts, e.Code)
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if e.RequestID != "" {
		parts = append(parts, "request_id="+e.RequestID)
	}
	return strings.Join(parts, ": ")
}

func (a *HongyunAIAdapter) doAction(ctx context.Context, action string, payload interface{}, result interface{}) error {
	if payload == nil {
		payload = map[string]interface{}{}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal HongyunAI request: %w", err)
	}

	endpoint, err := a.actionURL(action)
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, err := hongyunNonce()
	if err != nil {
		return fmt.Errorf("generate HongyunAI nonce: %w", err)
	}
	signature := hongyunSign(a.apiSecret, timestamp, nonce, action, body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create HongyunAI request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", a.apiKey)
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", signature)

	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("send HongyunAI request: %w", err)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, hongyunMaxResponseSize+1))
	if err != nil {
		return fmt.Errorf("read HongyunAI response: %w", err)
	}
	if len(responseBody) > hongyunMaxResponseSize {
		return errors.New("HongyunAI response exceeds size limit")
	}

	var envelope hongyunEnvelope
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return &hongyunAPIError{Status: resp.StatusCode, Message: "invalid JSON response"}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices || !strings.EqualFold(envelope.Code, "OK") {
		return &hongyunAPIError{
			Status:    resp.StatusCode,
			Code:      envelope.Code,
			Message:   envelope.Message,
			RequestID: envelope.RequestID,
		}
	}
	if result != nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		if err := json.Unmarshal(envelope.Data, result); err != nil {
			return fmt.Errorf("decode HongyunAI response data: %w", err)
		}
	}
	return nil
}

func (a *HongyunAIAdapter) actionURL(action string) (string, error) {
	base := strings.TrimSpace(a.baseURL)
	if base == "" {
		return "", errors.New("HongyunAI Base URL is required")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid HongyunAI Base URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("HongyunAI Base URL must use HTTP or HTTPS")
	}
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = "/api/v1"
	} else if !strings.HasSuffix(path, "/api/v1") {
		path += "/api/v1"
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	query := u.Query()
	query.Set("service", hongyunService)
	query.Set("action", action)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func (a *HongyunAIAdapter) availableProductCodes(ctx context.Context) (map[string]bool, bool, error) {
	var data interface{}
	if err := a.doAction(ctx, "products", map[string]interface{}{}, &data); err != nil {
		return nil, false, err
	}
	available := map[string]bool{}
	collectHongyunProductCodes(data, available)
	return available, len(available) > 0, nil
}

func collectHongyunProductCodes(value interface{}, output map[string]bool) {
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, item := range typed {
			if hongyunKnownProductCode(key) {
				output[key] = true
			}
			collectHongyunProductCodes(item, output)
		}
	case []interface{}:
		for _, item := range typed {
			collectHongyunProductCodes(item, output)
		}
	case string:
		if hongyunKnownProductCode(typed) {
			output[typed] = true
		}
	}
}

func hongyunCreatePayload(productCode, merchantOrderNo string, form jsonmap.JSON) (map[string]interface{}, error) {
	voucher, ok := hongyunRequiredString(form, "voucher")
	if !ok {
		return nil, errors.New("voucher is required")
	}
	payload := map[string]interface{}{
		"merchant_order_no": merchantOrderNo,
		"product_code":      productCode,
		"voucher":           voucher,
	}

	switch productCode {
	case "chatgpt_ios":
		authSession, ok := hongyunRequiredString(form, "auth_session")
		if !ok {
			return nil, errors.New("auth_session is required")
		}
		if !json.Valid([]byte(authSession)) {
			return nil, errors.New("auth_session must be valid JSON")
		}
		payload["account"] = map[string]interface{}{"auth_session": authSession}
		overwrite := false
		if value, exists := form["overwrite"]; exists {
			switch typed := value.(type) {
			case bool:
				overwrite = typed
			case string:
				parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
				if err != nil {
					return nil, errors.New("overwrite must be true or false")
				}
				overwrite = parsed
			default:
				return nil, errors.New("overwrite must be true or false")
			}
		}
		payload["options"] = map[string]interface{}{"overwrite": overwrite}
	case "claude_ios":
		organizationID, ok := hongyunRequiredString(form, "organization_id")
		if !ok {
			return nil, errors.New("organization_id is required")
		}
		payload["account"] = map[string]interface{}{"organization_id": organizationID}
	case "chatgpt_card":
		accountToken, ok := hongyunRequiredString(form, "account_token")
		if !ok {
			return nil, errors.New("account_token is required")
		}
		if !strings.HasPrefix(accountToken, "zstd64:") || len(accountToken) <= len("zstd64:") {
			return nil, errors.New("account_token must begin with zstd64:")
		}
		payload["account"] = map[string]interface{}{"token": accountToken}
	default:
		return nil, errors.New("unsupported product_code")
	}
	return payload, nil
}

func hongyunRequiredString(form jsonmap.JSON, key string) (string, bool) {
	value, ok := form[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(html.UnescapeString(text))
	return text, text != ""
}

func hongyunSign(secret, timestamp, nonce, action string, body []byte) string {
	bodyHash := sha256.Sum256(body)
	canonical := strings.Join([]string{
		timestamp,
		nonce,
		http.MethodPost,
		hongyunService,
		action,
		hex.EncodeToString(bodyHash[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func hongyunNonce() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func hongyunSyntheticOrderID(downstreamOrderNo string) uint {
	digest := sha256.Sum256([]byte("dujiao-next:hongyunai:" + strings.TrimSpace(downstreamOrderNo)))
	value := binary.BigEndian.Uint64(digest[:8])
	value &= uint64(^uint(0)) >> 1
	if value == 0 {
		value = 1
	}
	return uint(value)
}

func hongyunMerchantOrderNo(orderID uint) string {
	return "dj-" + strconv.FormatUint(uint64(orderID), 10)
}

func hongyunStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded":
		return "completed"
	case "failed":
		return "canceled"
	case "submitted", "processing", "unknown":
		return strings.ToLower(strings.TrimSpace(status))
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func hongyunRejectedOrder(code, message string) *CreateUpstreamOrderResp {
	return &CreateUpstreamOrderResp{OK: false, ErrorCode: code, ErrorMessage: message}
}

func hongyunProductByID(id uint) (hongyunProductSpec, bool) {
	for _, spec := range hongyunProducts {
		if spec.ID == id {
			return spec, true
		}
	}
	return hongyunProductSpec{}, false
}

func hongyunKnownProductCode(code string) bool {
	for _, spec := range hongyunProducts {
		if spec.Code == code {
			return true
		}
	}
	return false
}

func hongyunUpstreamProduct(spec hongyunProductSpec) UpstreamProduct {
	return UpstreamProduct{
		ID:               spec.ID,
		SeoMeta:          jsonmap.JSON{},
		Title:            spec.Title,
		Description:      spec.Description,
		Content:          jsonmap.JSON{},
		Images:           []string{},
		Tags:             []string{"HongyunAI", spec.Code},
		PriceAmount:      "0",
		Currency:         "CNY",
		FulfillmentType:  constants.FulfillmentTypeManual,
		ManualFormSchema: spec.Form,
		IsActive:         true,
		SKUs: []UpstreamSKU{
			{
				ID:            spec.ID,
				SKUCode:       spec.Code,
				SpecValues:    jsonmap.JSON{},
				PriceAmount:   "0",
				StockStatus:   constants.ProductStockStatusUnlimited,
				StockQuantity: -1,
				IsActive:      true,
			},
		},
		WholesalePrices: productdomain.WholesalePriceTiers{},
		UpdatedAt:       time.Time{},
	}
}

func localeText(zhCN, zhTW, enUS string) jsonmap.JSON {
	return jsonmap.JSON{"zh-CN": zhCN, "zh-TW": zhTW, "en-US": enUS}
}

func manualForm(fields ...jsonmap.JSON) jsonmap.JSON {
	items := make([]interface{}, len(fields))
	for index := range fields {
		items[index] = map[string]interface{}(fields[index])
	}
	return jsonmap.JSON{"fields": items}
}

func manualTextField(key, zhCNLabel, zhTWLabel, enUSLabel, zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder string, required bool, maxLen int) jsonmap.JSON {
	return manualStringField("text", key, zhCNLabel, zhTWLabel, enUSLabel, zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder, required, maxLen)
}

func manualTextareaField(key, zhCNLabel, zhTWLabel, enUSLabel, zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder string, required bool, maxLen int) jsonmap.JSON {
	return manualStringField("textarea", key, zhCNLabel, zhTWLabel, enUSLabel, zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder, required, maxLen)
}

func manualStringField(fieldType, key, zhCNLabel, zhTWLabel, enUSLabel, zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder string, required bool, maxLen int) jsonmap.JSON {
	return jsonmap.JSON{
		"key":         key,
		"type":        fieldType,
		"label":       map[string]interface{}(localeText(zhCNLabel, zhTWLabel, enUSLabel)),
		"placeholder": map[string]interface{}(localeText(zhCNPlaceholder, zhTWPlaceholder, enUSPlaceholder)),
		"required":    required,
		"max_len":     maxLen,
	}
}

func manualSelectField(key, zhCNLabel, zhTWLabel, enUSLabel string, required bool, options []interface{}) jsonmap.JSON {
	return jsonmap.JSON{
		"key":      key,
		"type":     "select",
		"label":    map[string]interface{}(localeText(zhCNLabel, zhTWLabel, enUSLabel)),
		"required": required,
		"options":  options,
	}
}
