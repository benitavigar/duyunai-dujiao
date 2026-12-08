// Command hongyun-v3-sandbox verifies Hongyun's three published sandbox
// outcomes. It accepts neither real vouchers nor customer account data.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"
)

const baseURL = "https://hongyunai.pro/api/v3"

var cases = [...]struct{ name, card, want string }{
	{"ok", "TEST-OK-0001", "succeeded"},
	{"fail", "TEST-FAIL-0001", "failed"},
	{"verify", "TEST-VERIFY-0001", "succeeded"},
}

type client struct {
	key  string
	http *http.Client
}

type reply struct {
	OK    *bool  `json:"ok"`
	Trace string `json:"trace_id"`
	Data  struct {
		OrderID  string `json:"order_id"`
		Status   string `json:"status"`
		Final    *bool  `json:"final"`
		Released *bool  `json:"card_released"`
		Next     int    `json:"next_poll_seconds"`
	} `json:"data"`
}

var safeTrace = regexp.MustCompile(`^tr_[A-Za-z0-9_-]{1,100}$`)
var safeRun = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (c client) call(ctx context.Context, method, path string, body io.Reader) (*reply, error) {
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("upstream request did not return a response")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("upstream HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return nil, errors.New("invalid upstream response")
	}
	var r reply
	if json.Unmarshal(data, &r) != nil || r.OK == nil || !*r.OK || !safeTrace.MatchString(r.Trace) {
		return nil, errors.New("unexpected upstream response or trace ID")
	}
	return &r, nil
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c client) verify(ctx context.Context, run string, n int, pause func(context.Context, time.Duration) error) (string, error) {
	if !safeRun.MatchString(run) || n < 0 || n >= len(cases) {
		return "", errors.New("invalid sandbox run")
	}
	tc := cases[n]
	id := "DJSBX-" + run + "-" + tc.name
	input, _ := json.Marshal(map[string]any{"order_id": id, "cdk": tc.card, "session": map[string]any{"user": map[string]string{"email": "test@example.com"}, "accessToken": "sandbox_tok"}})
	r, submitErr := c.call(ctx, "POST", "/orders", bytes.NewReader(input))
	if submitErr != nil {
		// A POST may have reached the supplier even when its response was lost.
		// Check the same ID. A future manual rerun reuses the exact payload.
		var queryErr error
		r, queryErr = c.call(ctx, "GET", "/orders/"+id, nil)
		if queryErr != nil {
			return "", fmt.Errorf("submit: %w; same-order lookup: %v", submitErr, queryErr)
		}
	}
	for {
		if r.Data.OrderID != id {
			return "", errors.New("upstream returned an unexpected order ID")
		}
		switch r.Data.Status {
		case "succeeded", "failed":
			if r.Data.Final == nil || !*r.Data.Final || r.Data.Status != tc.want ||
				(tc.want == "failed" && (r.Data.Released == nil || !*r.Data.Released)) {
				return "", errors.New("unexpected final state or card release")
			}
			return r.Trace, nil
		case "processing", "verifying":
			if r.Data.Final != nil && *r.Data.Final {
				return "", errors.New("inconsistent non-final status")
			}
		default:
			return "", errors.New("unexpected order status")
		}
		seconds := r.Data.Next
		if seconds < 1 || seconds > 30 {
			seconds = 4
			if r.Data.Status == "verifying" {
				seconds = 10
			}
		}
		if err := pause(ctx, time.Duration(seconds)*time.Second); err != nil {
			return "", err
		}
		var err error
		r, err = c.call(ctx, "GET", "/orders/"+id, nil)
		if err != nil {
			return "", err
		}
	}
}

func main() {
	start := flag.Bool("run", false, "submit the three documented sandbox cases")
	run := flag.String("run-id", "", "32 lowercase hex characters; reuse the ID from a previous interrupted run")
	flag.Parse()
	if !*start || flag.NArg() != 0 {
		flag.Usage()
		return
	}
	if *run == "" {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			fmt.Fprintln(os.Stderr, "could not generate a run ID")
			os.Exit(1)
		}
		*run = hex.EncodeToString(nonce[:])
	}
	key := os.Getenv("HONGYUN_V3_API_KEY")
	if !safeRun.MatchString(*run) || key == "" {
		fmt.Fprintln(os.Stderr, "Set HONGYUN_V3_API_KEY and use a valid run ID.")
		os.Exit(2)
	}
	fmt.Printf("Sandbox run ID %s (reuse with -run-id after interruption)\n", *run)
	c := client{key: key, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for i, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		trace, err := c.verify(ctx, *run, i, wait)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s failed: %v\n", tc.name, err)
			os.Exit(1)
		}
		fmt.Printf("%s %s %s\n", tc.name, tc.want, trace)
	}
}
