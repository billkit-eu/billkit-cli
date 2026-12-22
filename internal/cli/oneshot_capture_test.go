package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A full capture is a keyed POST with no body: the API reads a missing body
// as "capture the whole authorized amount", and that is the contract callers
// built before partial capture existed.
func TestOneShotsCaptureWithoutAmountSendsNoBody(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(rec.handler())
	defer srv.Close()

	stderr, err := runCLI(t, "one-shots", "capture", "osp_1", "--idempotency-key", "capture-order-7",
		"--api-key", "bk_test_UNIT0001", "--base-url", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	all := rec.all()
	if len(all) != 1 {
		t.Fatalf("requests = %+v, want the capture alone (no currency lookup)", all)
	}
	got := all[0]
	if got.method != http.MethodPost || got.path != "/v1/checkout/one_shot/osp_1/capture" {
		t.Errorf("request = %s %s", got.method, got.path)
	}
	if got.idem != "capture-order-7" {
		t.Errorf("Idempotency-Key = %q", got.idem)
	}
	if got.body != "" {
		t.Errorf("body = %q, want none", got.body)
	}
	if !strings.Contains(stderr, "capture the full authorized amount of one-shot payment osp_1") {
		t.Errorf("banner does not say a full capture:\n%s", stderr)
	}
}

// A partial capture sends amount_cents and names the amount in the
// one-shot's own currency, read first.
func TestOneShotsCaptureWithAmountSendsIt(t *testing.T) {
	var gets []string
	var body, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			gets = append(gets, r.URL.Path)
			_, _ = w.Write([]byte(`{"id":"osp_1","currency":"EUR"}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body, path = string(raw), r.URL.Path
		_, _ = w.Write([]byte(`{"id":"osp_1"}`))
	}))
	defer srv.Close()

	stderr, err := runCLI(t, "one-shots", "capture", "osp_1", "--amount", "1500",
		"--api-key", "bk_test_UNIT0001", "--base-url", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/checkout/one_shot/osp_1/capture" {
		t.Errorf("capture path = %q", path)
	}
	if strings.ReplaceAll(body, " ", "") != `{"amount_cents":1500}` {
		t.Errorf("body = %q", body)
	}
	if len(gets) != 1 || gets[0] != "/v1/checkout/one_shot/osp_1" {
		t.Errorf("lookups = %v", gets)
	}
	if !strings.Contains(stderr, "capture EUR 15.00 of one-shot payment osp_1") {
		t.Errorf("banner does not name the amount:\n%s", stderr)
	}
}

// --amount 0 or below is a usage error that sends nothing, rather than a
// request the server would refuse or, worse, read as "capture it all".
func TestOneShotsCaptureRefusesANonPositiveAmount(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(rec.handler())
	defer srv.Close()
	for _, bad := range []string{"0", "-5"} {
		_, err := runCLI(t, "one-shots", "capture", "osp_1", "--amount", bad,
			"--api-key", "bk_test_UNIT0001", "--base-url", srv.URL)
		if ExitCode(err) != ExitUsage || !strings.Contains(err.Error(), "--amount") {
			t.Errorf("--amount %s: want a usage error naming --amount, got %v", bad, err)
		}
	}
	if n := len(rec.all()); n != 0 {
		t.Fatalf("sent %d requests, want none", n)
	}
}

func TestBuildOneShotBodyCaptureMode(t *testing.T) {
	base := oneShotParams{customer: "cus_1", amount: 1, currency: "EUR", method: "creditcard", successURL: "https://x.test/ok"}

	body, err := buildOneShotBody(base)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := body["capture_mode"]; ok {
		t.Fatalf("an omitted --capture-mode must not be sent, body = %v", body)
	}

	manual := base
	manual.captureMode = "manual"
	body, err = buildOneShotBody(manual)
	if err != nil {
		t.Fatal(err)
	}
	if body["capture_mode"] != "manual" {
		t.Fatalf("capture_mode = %v", body["capture_mode"])
	}

	bad := base
	bad.captureMode = "later"
	if _, err := buildOneShotBody(bad); ExitCode(err) != ExitUsage {
		t.Fatalf("--capture-mode later: want a usage error, got %v", err)
	}
}
