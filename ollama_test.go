package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kit "github.com/vinitu/llm-usage-kit"
)

const testKey = "test-key-9f3a"

var now = time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)

// fakeOllama serves the fixtures for one plan, checks the key and the query, and can fail one path.
func fakeOllama(t *testing.T, plan string, failPath string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == failPath {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"no"}`))
			return
		}
		var file string
		switch r.URL.Path {
		case "/api/balance":
			file = "balance-" + plan + ".json"
		case "/api/usage":
			if r.URL.Query().Get("range") != "30d" || r.URL.Query().Get("group_by") != "model" {
				t.Errorf("usage query: %s", r.URL.RawQuery)
			}
			file = "usage-" + plan + ".json"
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}))
}

func run(t *testing.T, srv *httptest.Server, extra map[string]string) (int, string, string) {
	t.Helper()
	env := map[string]string{"OLLAMA_API_KEY": testKey, "DRY_RUN": "1", "ACCOUNT_LABEL": "personal"}
	if srv != nil {
		env["OLLAMA_BASE_URL"] = srv.URL
	}
	for k, v := range extra {
		env[k] = v
	}
	var out, errb bytes.Buffer
	var client *http.Client
	if srv != nil {
		client = srv.Client()
	}
	code := kit.Run(kit.Exporter{Provider: Provider, Version: "test", Setup: setup}, kit.Options{
		Getenv:     func(k string) string { return env[k] },
		Stdout:     &out,
		Stderr:     &errb,
		Now:        func() time.Time { return now },
		HTTPClient: client,
	})
	if strings.Contains(out.String()+errb.String(), testKey) {
		t.Fatal("the API key was printed")
	}
	return code, out.String(), errb.String()
}

// series turns the dry-run output into metric{labels-without-base} -> value, for short asserts.
func series(out string) map[string]string {
	base := []string{`account="personal"`, `instance="personal"`, `job="ollama-usage-exporter"`, `provider="ollama"`}
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		i := strings.LastIndex(line, " ")
		key := line[:i]
		for _, b := range base {
			key = strings.Replace(key, b+",", "", 1)
			key = strings.Replace(key, ","+b, "", 1)
			key = strings.Replace(key, "{"+b+"}", "", 1)
		}
		m[key] = line[i+1:]
	}
	return m
}

func expect(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestLegacyPlan(t *testing.T) {
	srv := fakeOllama(t, "legacy", "", 0)
	defer srv.Close()
	code, out, errs := run(t, srv, nil)
	if code != kit.ExitOK {
		t.Fatalf("code %d: %s", code, errs)
	}
	got := series(out)
	expect(t, got, map[string]string{
		`llm_plan_info{plan="legacy"}`:                                        "1",
		`llm_limit_used_ratio{limit="session",window="session"}`:              "0.28",
		`llm_limit_reset_timestamp_seconds{limit="session",window="session"}`: "1797339600",
		`llm_limit_used_ratio{limit="weekly",window="week"}`:                  "0.6",
		`llm_limit_reset_timestamp_seconds{limit="weekly",window="week"}`:     "1797638400",
		`llm_balance_usd{kind="purchased"}`:                                   "0",
		// November buckets are left out; 2 requests of 2026-12-05 are not attributed to a model.
		`llm_requests_total{model="glm-5.3-flash"}`:                   "8",
		`llm_requests_total{model="kimi-k3"}`:                         "10",
		`llm_requests_total{model="other"}`:                           "2",
		`llm_exporter_success{source="balance"}`:                      "1",
		`llm_exporter_success{source="usage"}`:                        "1",
		`llm_exporter_last_success_timestamp_seconds{source="usage"}`: "1797330600",
	})
	for k := range got {
		if strings.HasPrefix(k, "llm_spend_usd") || strings.HasPrefix(k, "llm_tokens_total") {
			t.Errorf("legacy plan reports no money or tokens, got %s", k)
		}
	}
}

func TestCreditsPlan(t *testing.T) {
	srv := fakeOllama(t, "credits", "", 0)
	defer srv.Close()
	code, out, errs := run(t, srv, map[string]string{"BUDGET_USD": "30"})
	if code != kit.ExitOK {
		t.Fatalf("code %d: %s", code, errs)
	}
	expect(t, series(out), map[string]string{
		`llm_plan_info{plan="credits"}`:                                      "1",
		`llm_balance_usd{kind="included"}`:                                   "12.5",
		`llm_balance_usd{kind="purchased"}`:                                  "5.25",
		`llm_limit_used_ratio{limit="included",window="month"}`:              "0.375",
		`llm_limit_reset_timestamp_seconds{limit="included",window="month"}`: "1797984000",
		`llm_budget_usd{scope="account",window="month"}`:                     "30",
		`llm_requests_total{model="kimi-k3"}`:                                "3",
		`llm_requests_total{model="other"}`:                                  "2",
		`llm_requests_total{model="glm-5.3-flash"}`:                          "4",
		`llm_spend_usd{model="kimi-k3",window="month"}`:                      "0.3",
		`llm_spend_usd{model="other",window="month"}`:                        "0.2",
		`llm_spend_usd{model="glm-5.3-flash",window="month"}`:                "0.4",
		// input_tokens includes the cached part; the schema's "input" does not.
		`llm_tokens_total{model="kimi-k3",token_type="input"}`:        "300",
		`llm_tokens_total{model="kimi-k3",token_type="cached_input"}`: "300",
		`llm_tokens_total{model="kimi-k3",token_type="output"}`:       "120",
		`llm_tokens_total{model="other",token_type="input"}`:          "300",
		`llm_tokens_total{model="other",token_type="cached_input"}`:   "100",
		`llm_tokens_total{model="glm-5.3-flash",token_type="input"}`:  "800",
		`llm_tokens_total{model="glm-5.3-flash",token_type="output"}`: "100",
	})
}

func TestOneSourceFails(t *testing.T) {
	srv := fakeOllama(t, "legacy", "/api/balance", http.StatusTooManyRequests)
	defer srv.Close()
	code, out, errs := run(t, srv, nil)
	if code != kit.ExitFailed {
		t.Fatalf("code %d", code)
	}
	got := series(out)
	expect(t, got, map[string]string{
		`llm_exporter_success{source="balance"}`: "0",
		`llm_exporter_success{source="usage"}`:   "1",
		`llm_requests_total{model="kimi-k3"}`:    "10",
	})
	if _, ok := got[`llm_limit_used_ratio{limit="weekly",window="week"}`]; ok {
		t.Fatal("series of the failed source were pushed")
	}
	if !strings.Contains(errs, "source balance: GET /api/balance: HTTP 429") {
		t.Fatal(errs)
	}
}

func TestWrongKeyIsAFailureNotALeak(t *testing.T) {
	srv := fakeOllama(t, "legacy", "", 0)
	defer srv.Close()
	code, _, errs := run(t, srv, map[string]string{"OLLAMA_API_KEY": "wrong-key-77"})
	if code != kit.ExitFailed || strings.Contains(errs, "wrong-key-77") || !strings.Contains(errs, "HTTP 401") {
		t.Fatalf("code %d: %s", code, errs)
	}
}

func TestConfigErrors(t *testing.T) {
	if code, _, _ := run(t, nil, map[string]string{"OLLAMA_API_KEY": ""}); code != kit.ExitConfig {
		t.Fatalf("missing key: code %d", code)
	}
	if code, _, _ := run(t, nil, map[string]string{"OLLAMA_BASE_URL": "ollama.com"}); code != kit.ExitConfig {
		t.Fatalf("bad base URL: code %d", code)
	}
}

func TestUsageMustReachTheMonthStart(t *testing.T) {
	b := usageAnswer{Granularity: "day", Buckets: []bucket{{From: "2026-12-03T00:00:00Z"}}}
	if err := b.record(testBatch(t)); err == nil {
		t.Fatal("a history that starts on the 3rd was accepted")
	}
	h := usageAnswer{Granularity: "hour"}
	if err := h.record(testBatch(t)); err == nil {
		t.Fatal("hourly buckets were accepted")
	}
}

func TestBalanceWithoutKnownShapeFails(t *testing.T) {
	if err := (balanceAnswer{}).record(testBatch(t)); err == nil {
		t.Fatal("an empty balance was accepted")
	}
}

// testBatch gets a Batch through a dry run, the only way the kit hands one out.
func testBatch(t *testing.T) *kit.Batch {
	t.Helper()
	var b *kit.Batch
	kit.Run(kit.Exporter{Provider: "t", Setup: func(kit.Env, *kit.HTTP) ([]kit.Source, error) {
		return []kit.Source{{Name: "x", Collect: func(_ context.Context, bb *kit.Batch) error { b = bb; return nil }}}, nil
	}}, kit.Options{Getenv: func(k string) string {
		if k == "DRY_RUN" {
			return "1"
		}
		return ""
	}, Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Now: func() time.Time { return now }})
	return b
}
