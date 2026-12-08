package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

// These capabilities are available to staff independently of store procurement.
type SupplierOrderLookup interface {
	LookupOrder(context.Context, string) (*SupplierOrderStatus, error)
}

type SupplierCardChecker interface {
	CheckCard(context.Context, string) (*SupplierCardStatus, error)
}

type SupplierOrderStatus struct {
	OrderNo              string `json:"order_no"`
	Status               string `json:"status"`
	Final                bool   `json:"final"`
	Success              bool   `json:"success"`
	ReferenceID          string `json:"reference_id,omitempty"`
	VerificationRequired bool   `json:"verification_required,omitempty"`
	ManualReview         bool   `json:"manual_review,omitempty"`
	CardReleased         *bool  `json:"card_released,omitempty"`
}

type SupplierCardStatus struct {
	Status string `json:"status"`
}

var (
	errReadOnly         = errors.New("此渠道仅提供查询，不支持本站代客充值或导入为可售商品")
	errSupplierResponse = errors.New("上游返回了无法识别的响应")
	safeOrderNo         = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

func CanonicalSupplierBaseURL(protocol, baseURL string) (string, error) {
	var host, path string
	switch protocol {
	case constants.ConnectionProtocolHongyunV3:
		host, path = "hongyunai.pro", "/api/v3"
	case constants.ConnectionProtocolHHYY:
		host, path = "aihhyy.com", "/api"
	default:
		return "", errors.New("未知的充值渠道")
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, host) ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		(u.Path != "" && u.Path != "/" && u.Path != path && u.Path != path+"/") {
		return "", fmt.Errorf("此渠道的接口地址必须为 https://%s%s", host, path)
	}
	return "https://" + host + path, nil
}

type querySupplier struct {
	baseURL string
	bearer  string
	client  *http.Client
}

func newRechargeSupplier(conn *siteconnectiondomain.Connection) (Adapter, error) {
	base, err := CanonicalSupplierBaseURL(conn.Protocol, conn.BaseURL)
	if err != nil {
		return nil, err
	}
	s := querySupplier{baseURL: base, client: &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if conn.Protocol == constants.ConnectionProtocolHongyunV3 {
		s.bearer = strings.TrimSpace(conn.ApiSecret)
		return &hongyunV3{s}, nil
	}
	return &hhyySupplier{s}, nil
}

func (s *querySupplier) request(ctx context.Context, method, path string, input any, output any) error {
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, body)
	if err != nil {
		return errors.New("无法创建上游请求")
	}
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+s.bearer)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		// Transport errors may include request information. Keep them out of job logs and responses.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("无法连接上游接口")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("上游接口返回 HTTP %d", resp.StatusCode)
	}
	const maxResponse = 2 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(b) > maxResponse || json.Unmarshal(b, output) != nil {
		return errSupplierResponse
	}
	return nil
}

func (s *querySupplier) ListCategories(context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Categories: []UpstreamCategory{}}, nil
}

func (s *querySupplier) GetProduct(context.Context, uint) (*UpstreamProduct, error) {
	return nil, errReadOnly
}

func (s *querySupplier) CreateOrder(context.Context, CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	return &CreateUpstreamOrderResp{OK: false, ErrorCode: "read_only_supplier", ErrorMessage: errReadOnly.Error()}, nil
}

func (s *querySupplier) GetOrder(context.Context, uint) (*UpstreamOrderDetail, error) {
	return nil, errors.New("请在连接管理中使用上游原始订单号查询")
}

func (s *querySupplier) CancelOrder(context.Context, uint) error {
	return errReadOnly
}

func (s *querySupplier) DownloadImage(context.Context, string) (string, error) {
	return "", errReadOnly
}
