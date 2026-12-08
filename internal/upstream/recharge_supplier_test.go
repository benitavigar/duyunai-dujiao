package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

type supplierRoundTrip func(*http.Request) (*http.Response, error)

func (f supplierRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func upstreamJSON(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSupplierEndpointAndCredentials(t *testing.T) {
	for _, bad := range []string{"https://hongyunai.pro.evil.test", "http://hongyunai.pro", "https://user@hongyunai.pro/api/v3", "https://hongyunai.pro:8080", "https://hongyunai.pro/api/v2", "https://hongyunai.pro/api%2Fv3", "https://hongyunai.pro/api/v3?k=1"} {
		if _, err := CanonicalSupplierBaseURL(constants.ConnectionProtocolHongyunV3, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	raw, err := newRechargeSupplier(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolHongyunV3, BaseURL: "https://hongyunai.pro/", ApiKey: "not-used", ApiSecret: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	a := raw.(*hongyunV3)
	calls := 0
	a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://hongyunai.pro/api/v3/me" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("wrong authenticated request")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.test/"}}, Body: http.NoBody}, nil
	})
	if _, err := a.Ping(context.Background()); err == nil || calls != 1 {
		t.Fatal("followed redirect or returned success")
	}
	if resp, err := a.CreateOrder(context.Background(), CreateUpstreamOrderReq{}); err != nil || resp.OK || calls != 1 {
		t.Fatal("accepted unsupported purchase")
	}
}

func TestHongyunV3LookupAndCardCheck(t *testing.T) {
	raw, _ := newRechargeSupplier(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolHongyunV3, BaseURL: "https://hongyunai.pro/api/v3", ApiSecret: "key"})
	a := raw.(*hongyunV3)
	for _, tc := range []struct {
		response              string
		final, success, valid bool
	}{
		{`{"ok":true,"data":{"order_id":"SHOP-001","status":"verifying","final":false}}`, false, false, true},
		{`{"ok":true,"data":{"status":"succeeded","final":true}}`, true, true, true},
		{`{"ok":true,"data":{"status":"failed","card_released":true}}`, true, false, true},
		{`{"ok":true,"data":{"status":"succeeded","final":false}}`, false, false, false},
		{`{"ok":true,"data":{"order_id":"OTHER","status":"succeeded"}}`, false, false, false},
	} {
		a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Path != "/api/v3/orders/SHOP-001" {
				t.Fatal("incorrect order URL")
			}
			return upstreamJSON(tc.response), nil
		})
		res, err := a.LookupOrder(context.Background(), "SHOP-001")
		if tc.valid != (err == nil) || (res != nil && (res.Final != tc.final || res.Success != tc.success)) {
			t.Errorf("unexpected for %s: %+v %v", tc.response, res, err)
		}
	}
	a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
		var p map[string][]string
		if r.Method != "POST" || r.URL.Path != "/api/v3/cards/check" || json.NewDecoder(r.Body).Decode(&p) != nil || len(p["cdks"]) != 1 || p["cdks"][0] != "TEST-OK-0001" {
			t.Fatal("wrong card check")
		}
		return upstreamJSON(`{"ok":true,"data":{"cards":[{"cdk":"TEST-OK-0001","status":"available"}]}}`), nil
	})
	if res, err := a.CheckCard(context.Background(), "TEST-OK-0001"); err != nil || res.Status != "available" {
		t.Fatal(res, err)
	}
}

func TestHHYYCatalogIsDisplayOnly(t *testing.T) {
	raw, _ := newRechargeSupplier(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolHHYY, BaseURL: "https://aihhyy.com/api", ApiSecret: "must-not-be-sent"})
	a := raw.(*hhyySupplier)
	a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Method != "GET" || r.URL.String() != "https://aihhyy.com/api/products" {
			t.Fatal("unexpected request")
		}
		return upstreamJSON(`{"code":0,"data":[{"vendor":"claude","items":[{"product_id":"pro","label":"Pro","in_stock":true}]}]}`), nil
	})
	res, err := a.ListProducts(context.Background(), ListProductsOpts{})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].IsActive || len(res.Items[0].SKUs) != 0 {
		t.Fatal(res, err)
	}
	if _, err := a.GetProduct(context.Background(), res.Items[0].ID); !errors.Is(err, errReadOnly) {
		t.Fatal("import enabled")
	}
}

func TestHHYYOneShotIdentifierRedemption(t *testing.T) {
	for _, tc := range []struct {
		name, valid, reply, want string
		wantRedeem               int
	}{
		{"wrong-vendor", `{"code":0,"data":{"valid":true,"card_type":"chatgpt_ph"}}`, "", "rejected", 0},
		{"accepted", "", `{"code":0,"data":{"success":true,"accepted":true,"out_trade_no":"AICDK-123"}}`, "accepted", 1},
		{"duplicate", "", `{"code":1,"data":{"duplicate":true,"existing_order":"AICDK-321"}}`, "duplicate", 1},
		{"overwrite", "", `{"code":1,"data":{"needs_confirmation":true}}`, "confirmation_required", 1},
		{"malformed", "", `{"code":0,"data":{}}`, "unknown", 1},
		{"timeout", "", "", "unknown", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := newRechargeSupplier(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolHHYY, BaseURL: "https://aihhyy.com"})
			a := raw.(*hhyySupplier)
			calls := 0
			a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/card/validate":
					if tc.valid != "" {
						return upstreamJSON(tc.valid), nil
					}
					return upstreamJSON(`{"code":0,"data":{"valid":true,"card_type":"chatgpt"}}`), nil
				case "/api/card/redeem":
					calls++
					var v map[string]string
					if json.NewDecoder(r.Body).Decode(&v) != nil || len(v) != 3 || v["account_identifier"] == "" || v["code"] != "TEST-ABCD" || v["vendor"] != "chatgpt" {
						t.Fatal("unexpected fields")
					}
					if tc.reply == "" {
						return nil, errors.New("unknown delivery")
					}
					return upstreamJSON(tc.reply), nil
				}
				t.Fatal("unexpected endpoint")
				return nil, nil
			})
			res, err := a.RedeemIdentifier(context.Background(), IdentifierRedemption{Code: "TEST-ABCD", Vendor: "chatgpt", AccountIdentifier: "5483efc5-12a5-4328-b16a-b04fb68a88ac"})
			if err != nil || res.State != tc.want || calls != tc.wantRedeem {
				t.Fatal(res, err, calls)
			}
		})
	}
}

func TestHHYYQueryUnknownCardOutcome(t *testing.T) {
	raw, _ := newRechargeSupplier(&siteconnectiondomain.Connection{Protocol: constants.ConnectionProtocolHHYY, BaseURL: "https://aihhyy.com"})
	a := raw.(*hhyySupplier)
	for _, tc := range []struct{ body, want string }{
		{`{"code":0,"data":{"results":[{"code":"AICDK-12345","status":"processing","account_identifier":"private_account"}]}}`, "processing"},
		{`{"code":0,"data":{"results":[]}}`, "not_found"},
		{`{"code":0,"data":{"results":[{"code":"other-card","status":"success"}]}}`, ""},
	} {
		a.client.Transport = supplierRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/card/query" || r.Method != "POST" || r.URL.RawQuery != "" {
				t.Fatal("wrong reconciliation request")
			}
			return upstreamJSON(tc.body), nil
		})
		res, err := a.CheckCard(context.Background(), "AICDK-12345")
		if tc.want == "" {
			if err == nil {
				t.Fatal("accepted details for a different card")
			}
			continue
		}
		if err != nil || res.Status != tc.want {
			t.Fatal(res, err)
		}
		b, _ := json.Marshal(res)
		if strings.Contains(string(b), "private_account") || strings.Contains(string(b), "AICDK") {
			t.Fatal("exposed cardholder details")
		}
	}
}
