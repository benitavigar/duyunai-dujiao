package upstream

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestHongyunAIAdapterProductsAndPing(t *testing.T) {
	secret := "test-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertHongyunRequestSignature(t, r, secret)
		if got := r.URL.Query().Get("action"); got != "products" {
			t.Fatalf("expected products action, got %q", got)
		}
		writeHongyunEnvelope(t, w, map[string]interface{}{
			"products": []interface{}{
				map[string]interface{}{"product_code": "chatgpt_ios"},
				map[string]interface{}{"product_code": "claude_ios"},
			},
		})
	}))
	defer server.Close()

	adapter := NewHongyunAIAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    "test-key",
		ApiSecret: secret,
	})

	ping, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping returned error: %v", err)
	}
	if ping.SiteName != "HongyunAI" || ping.ProtocolVersion != hongyunProtocolVersion {
		t.Fatalf("unexpected ping result: %#v", ping)
	}

	products, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListProducts returned error: %v", err)
	}
	if products.Total != 2 || len(products.Items) != 2 {
		t.Fatalf("unexpected product list: %#v", products)
	}
	if products.Items[0].ID != hongyunProductChatGPTIOS || products.Items[1].ID != hongyunProductClaudeIOS {
		t.Fatalf("unexpected product IDs: %#v", products.Items)
	}
	if len(products.Items[0].ManualFormSchema) == 0 {
		t.Fatal("expected imported product to include manual form schema")
	}
	if _, err := manualform.NormalizeSchema(products.Items[0].ManualFormSchema); err != nil {
		t.Fatalf("generated manual form schema is invalid: %v", err)
	}
}

func TestHongyunAIAdapterCreateAndGetOrder(t *testing.T) {
	secret := "test-secret"
	var merchantOrderNo string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := assertHongyunRequestSignature(t, r, secret)
		switch r.URL.Query().Get("action") {
		case "create":
			var payload map[string]interface{}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode create payload: %v", err)
			}
			if payload["product_code"] != "chatgpt_ios" || payload["voucher"] != "voucher-123" {
				t.Fatalf("unexpected create payload: %#v", payload)
			}
			account, ok := payload["account"].(map[string]interface{})
			if !ok || account["auth_session"] != `{"name":"A&B"}` {
				t.Fatalf("unexpected account payload: %#v", payload["account"])
			}
			merchantOrderNo, _ = payload["merchant_order_no"].(string)
			if !strings.HasPrefix(merchantOrderNo, "dj-") {
				t.Fatalf("unexpected merchant order number: %q", merchantOrderNo)
			}
			writeHongyunEnvelope(t, w, map[string]interface{}{
				"order_no":          "hy_20260827_test",
				"merchant_order_no": merchantOrderNo,
				"product_code":      "chatgpt_ios",
				"status":            "processing",
			})
		case "get":
			var payload map[string]interface{}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode get payload: %v", err)
			}
			if payload["merchant_order_no"] != merchantOrderNo {
				t.Fatalf("get used %q, expected %q", payload["merchant_order_no"], merchantOrderNo)
			}
			writeHongyunEnvelope(t, w, map[string]interface{}{
				"order_no":          "hy_20260827_test",
				"merchant_order_no": merchantOrderNo,
				"product_code":      "chatgpt_ios",
				"status":            "succeeded",
			})
		default:
			t.Fatalf("unexpected action: %q", r.URL.Query().Get("action"))
		}
	}))
	defer server.Close()

	adapter := NewHongyunAIAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL + "/api/v1",
		ApiKey:    "test-key",
		ApiSecret: secret,
	})
	created, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID:             hongyunProductChatGPTIOS,
		Quantity:          1,
		DownstreamOrderNo: "DJP202608270001",
		ManualFormData: jsonmap.JSON{
			"voucher":      "voucher-123",
			"auth_session": `{&quot;name&quot;:&quot;A&amp;B&quot;}`,
			"overwrite":    "false",
		},
	})
	if err != nil {
		t.Fatalf("CreateOrder returned error: %v", err)
	}
	if !created.OK || created.OrderID == 0 || created.OrderNo != "hy_20260827_test" {
		t.Fatalf("unexpected create result: %#v", created)
	}

	order, err := adapter.GetOrder(context.Background(), created.OrderID)
	if err != nil {
		t.Fatalf("GetOrder returned error: %v", err)
	}
	if order.Status != "completed" || order.OrderNo != created.OrderNo {
		t.Fatalf("unexpected order result: %#v", order)
	}
}

func TestHongyunAIAdapterRejectsInvalidOrderLocally(t *testing.T) {
	adapter := NewHongyunAIAdapter(&siteconnectiondomain.Connection{
		BaseURL:   "https://hongyunai.pro",
		ApiKey:    "unused",
		ApiSecret: "unused",
	})
	result, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID:             hongyunProductClaudeIOS,
		Quantity:          2,
		DownstreamOrderNo: "DJP202608270002",
	})
	if err != nil {
		t.Fatalf("expected structured rejection, got error: %v", err)
	}
	if result.OK || result.ErrorCode != "PARAM_INVALID" {
		t.Fatalf("unexpected rejection: %#v", result)
	}
}

func TestHongyunAIAdapterPreservesStructuredError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"code":"IP_NOT_ALLOWED","message":"IP is not allowed","request_id":"req-test","data":{}}`)
	}))
	defer server.Close()

	adapter := NewHongyunAIAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    "test-key",
		ApiSecret: "test-secret",
	})
	_, err := adapter.Ping(context.Background())
	var apiErr *hongyunAPIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected hongyunAPIError, got %T: %v", err, err)
	}
	if apiErr.Code != "IP_NOT_ALLOWED" || apiErr.RequestID != "req-test" {
		t.Fatalf("unexpected API error: %#v", apiErr)
	}
}

func assertHongyunRequestSignature(t *testing.T, r *http.Request, secret string) []byte {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1" {
		t.Fatalf("unexpected endpoint: %s %s", r.Method, r.URL.String())
	}
	if r.URL.Query().Get("service") != "unified" {
		t.Fatalf("unexpected service: %q", r.URL.Query().Get("service"))
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	timestamp := r.Header.Get("X-Timestamp")
	nonce := r.Header.Get("X-Nonce")
	action := r.URL.Query().Get("action")
	if r.Header.Get("X-API-Key") != "test-key" || len(nonce) < 16 {
		t.Fatalf("missing HongyunAI authentication headers")
	}
	bodyHash := sha256.Sum256(body)
	canonical := strings.Join([]string{
		timestamp,
		nonce,
		"POST",
		"unified",
		action,
		hex.EncodeToString(bodyHash[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	want := hex.EncodeToString(mac.Sum(nil))
	if got := r.Header.Get("X-Signature"); !hmac.Equal([]byte(got), []byte(want)) {
		t.Fatalf("invalid signature: got %q want %q", got, want)
	}
	return body
}

func writeHongyunEnvelope(t *testing.T, w http.ResponseWriter, data interface{}) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"code":       "OK",
		"message":    "success",
		"request_id": fmt.Sprintf("req-%d", 1),
		"data":       data,
	}); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}
