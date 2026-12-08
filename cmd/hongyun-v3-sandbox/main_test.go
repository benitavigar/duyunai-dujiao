package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSandboxSubmissionAndRecovery(t *testing.T) {
	const run = "0123456789abcdef0123456789abcdef"
	for n, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for lost := range 2 {
				id := "DJSBX-" + run + "-" + tc.name
				writes, reads := 0, 0
				c := client{key: "test-key", http: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					if r.URL.Scheme != "https" || r.URL.Host != "hongyunai.pro" || r.Header.Get("Authorization") != "Bearer test-key" {
						t.Fatal("wrong origin or credentials")
					}
					status := "processing"
					final := false
					switch r.Method {
					case "POST":
						writes++
						var payload struct {
							OrderID string `json:"order_id"`
							Card    string `json:"cdk"`
							Session struct {
								User struct {
									Email string `json:"email"`
								} `json:"user"`
								AccessToken string `json:"accessToken"`
							} `json:"session"`
						}
						d := json.NewDecoder(r.Body)
						d.DisallowUnknownFields()
						if r.URL.Path != "/api/v3/orders" || d.Decode(&payload) != nil || payload.OrderID != id || payload.Card != tc.card || payload.Session.User.Email != "test@example.com" || payload.Session.AccessToken != "sandbox_tok" {
							t.Fatal("non-sandbox payload")
						}
						if lost != 0 {
							return nil, errors.New("lost submit reply")
						}
					case "GET":
						if r.URL.Path != "/api/v3/orders/"+id {
							t.Fatal("wrong lookup ID")
						}
						reads++
						if reads == 1 && n == 2 {
							status = "verifying"
						} else {
							status = tc.want
							final = true
						}
					default:
						t.Fatal("unexpected method")
					}
					body := fmt.Sprintf(`{"ok":true,"trace_id":"tr_mock","data":{"order_id":%q,"status":%q,"final":%t,"card_released":%t}}`, id, status, final, status == "failed")
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
				})}}
				trace, err := c.verify(context.Background(), run, n, func(context.Context, time.Duration) error { return nil })
				if err != nil || trace != "tr_mock" || writes != 1 || reads < 1 {
					t.Fatal(trace, err, writes, reads)
				}
			}
		})
	}
}
