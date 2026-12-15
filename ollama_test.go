package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kit "github.com/vinitu/llm-usage-kit"
	"github.com/vinitu/llm-usage-kit/kittest"
)

// The tests here run the whole exporter against a fake Ollama that serves testdata/.
// The clock is kittest.Now: 2026-12-15 10:30 UTC, so "this month" is December 2026.

const testKey = "test-key-9f3a"

// fake is a stand-in for ollama.com. It serves the fixtures of one plan, checks the key and the
// query, counts the calls, and can answer one path with a status instead.
type fake struct {
	*httptest.Server
	calls map[string]int
}

func fakeOllama(t *testing.T, plan, failPath string, status int) *fake {
	t.Helper()
	f := &fake{calls: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls[r.URL.Path]++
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
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.Close)
	return f
}

// run runs the exporter against the fake. extra overrides or adds variables.
func run(t *testing.T, f *fake, extra map[string]string) kittest.Result {
	t.Helper()
	env := map[string]string{"OLLAMA_API_KEY": testKey, "OLLAMA_BASE_URL": f.URL, "ACCOUNT_LABEL": "personal"}
	for k, v := range extra {
		env[k] = v
	}
	res := kittest.Run(t, exporter(), env, kittest.Client(f.Client()))
	res.WantNoSecret(t, testKey)
	return res
}

func TestLegacyPlan(t *testing.T) {
	f := fakeOllama(t, "legacy", "", 0)
	res := run(t, f, nil)
	res.WantCode(t, kit.ExitOK)

	res.Want(t, 1, kit.MetricPlanInfo, "plan", "legacy")
	res.Want(t, 0.28, kit.MetricLimitUsedRatio, "limit", "session", "window", "session")
	res.Want(t, 1797339600, kit.MetricLimitResetTimestamp, "limit", "session", "window", "session")
	res.Want(t, 0.6, kit.MetricLimitUsedRatio, "limit", "weekly", "window", "week")
	res.Want(t, 1797638400, kit.MetricLimitResetTimestamp, "limit", "weekly", "window", "week")
	res.Want(t, 0, kit.MetricBalanceUSD, "kind", "purchased")
	// November buckets are left out; 2 requests of 2026-12-05 belong to no listed model.
	res.Want(t, 8, kit.MetricRequestsTotal, "model", "glm-5.3-flash")
	res.Want(t, 10, kit.MetricRequestsTotal, "model", "kimi-k3")
	res.Want(t, 2, kit.MetricRequestsTotal, "model", "other")
	res.Want(t, 1, kit.MetricExporterSuccess, "source", "balance")
	res.Want(t, 1, kit.MetricExporterSuccess, "source", "usage")
	res.Want(t, float64(kittest.Now.Unix()), kit.MetricExporterLastSuccess, "source", "usage")
	// A legacy plan reports no money and no tokens.
	res.WantNone(t, kit.MetricSpendUSD)
	res.WantNone(t, kit.MetricTokensTotal)
	res.WantNone(t, kit.MetricBudgetUSD)

	if f.calls["/api/balance"] != 1 || f.calls["/api/usage"] != 1 || len(f.calls) != 2 {
		t.Errorf("one run makes exactly two calls, got %v", f.calls)
	}
	if s, _ := res.Find(kit.MetricPlanInfo, "plan", "legacy"); s.Label(kit.LabelProvider) != "ollama" || s.Label(kit.LabelAccount) != "personal" || s.Label(kit.LabelJob) != "ollama-usage-exporter" {
		t.Errorf("base labels: %s", s)
	}
}

func TestCreditsPlan(t *testing.T) {
	res := run(t, fakeOllama(t, "credits", "", 0), map[string]string{"BUDGET_USD": "30"})
	res.WantCode(t, kit.ExitOK)

	res.Want(t, 1, kit.MetricPlanInfo, "plan", "credits")
	res.Want(t, 12.5, kit.MetricBalanceUSD, "kind", "included")
	res.Want(t, 5.25, kit.MetricBalanceUSD, "kind", "purchased")
	res.Want(t, 0.375, kit.MetricLimitUsedRatio, "limit", "included", "window", "month")
	res.Want(t, 1797984000, kit.MetricLimitResetTimestamp, "limit", "included", "window", "month")
	res.Want(t, 30, kit.MetricBudgetUSD, "scope", "account", "window", "month")

	for model, want := range map[string]struct{ requests, usd, input, cached, output float64 }{
		"kimi-k3":       {3, 0.3, 300, 300, 120},
		"other":         {2, 0.2, 300, 100, 80}, // the remainder of 2026-12-02
		"glm-5.3-flash": {4, 0.4, 800, 0, 100},
	} {
		res.Want(t, want.requests, kit.MetricRequestsTotal, "model", model)
		res.Want(t, want.usd, kit.MetricSpendUSD, "model", model, "window", "month")
		// input_tokens includes the cached part; the schema's "input" does not.
		res.Want(t, want.input, kit.MetricTokensTotal, "model", model, "token_type", "input")
		res.Want(t, want.cached, kit.MetricTokensTotal, "model", model, "token_type", "cached_input")
		res.Want(t, want.output, kit.MetricTokensTotal, "model", model, "token_type", "output")
	}
}

func TestOneSourceFailsTheOtherIsStillPushed(t *testing.T) {
	res := run(t, fakeOllama(t, "legacy", "/api/balance", http.StatusTooManyRequests), nil)
	res.WantCode(t, kit.ExitFailed)
	res.Want(t, 0, kit.MetricExporterSuccess, "source", "balance")
	res.Want(t, 1, kit.MetricExporterSuccess, "source", "usage")
	res.Want(t, 10, kit.MetricRequestsTotal, "model", "kimi-k3")
	res.WantNone(t, kit.MetricLimitUsedRatio)
	res.WantNone(t, kit.MetricPlanInfo)
	if !strings.Contains(res.Stderr, "source balance: GET /api/balance: HTTP 429") {
		t.Error(res.Stderr)
	}

	res = run(t, fakeOllama(t, "legacy", "/api/usage", http.StatusInternalServerError), nil)
	res.WantCode(t, kit.ExitFailed)
	res.Want(t, 0, kit.MetricExporterSuccess, "source", "usage")
	res.Want(t, 0.6, kit.MetricLimitUsedRatio, "limit", "weekly", "window", "week")
	res.WantNone(t, kit.MetricRequestsTotal)
}

func TestWrongKeyIsAFailureNotALeak(t *testing.T) {
	res := run(t, fakeOllama(t, "legacy", "", 0), map[string]string{"OLLAMA_API_KEY": "wrong-key-77"})
	res.WantCode(t, kit.ExitFailed)
	res.WantNoSecret(t, "wrong-key-77")
	res.Want(t, 0, kit.MetricExporterSuccess, "source", "balance")
	res.Want(t, 0, kit.MetricExporterSuccess, "source", "usage")
	if strings.Count(res.Stderr, "HTTP 401") != 2 {
		t.Error(res.Stderr)
	}
}

func TestAnswerThatIsNotJSONFailsTheSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>maintenance</html>"))
	}))
	defer srv.Close()
	res := kittest.Run(t, exporter(), map[string]string{"OLLAMA_API_KEY": testKey, "OLLAMA_BASE_URL": srv.URL}, kittest.Client(srv.Client()))
	res.WantCode(t, kit.ExitFailed)
	res.WantNone(t, kit.MetricPlanInfo)
	if !strings.Contains(res.Stderr, "not the expected JSON") {
		t.Error(res.Stderr)
	}
}

func TestConfigErrors(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"no key":                    {},
		"a blank key":               {"OLLAMA_API_KEY": "   "},
		"a base URL with no scheme": {"OLLAMA_API_KEY": testKey, "OLLAMA_BASE_URL": "ollama.com"},
		"a base URL with a login":   {"OLLAMA_API_KEY": testKey, "OLLAMA_BASE_URL": "https://u:p@ollama.com"},
	} {
		res := kittest.Run(t, exporter(), env)
		if res.Code != kit.ExitConfig || len(res.Series) != 0 {
			t.Errorf("%s: code %d, %d series: %s", name, res.Code, len(res.Series), res.Stderr)
		}
		res.WantNoSecret(t, testKey)
	}
}

func TestSetupDefaultsToOllamaCom(t *testing.T) {
	var secrets int
	e := exporter()
	inner := e.Setup
	e.Setup = func(env kit.Env, h *kit.HTTP) ([]kit.Source, error) {
		sources, err := inner(env, h)
		secrets = len(sources)
		return nil, err // no sources: the run reads nothing
	}
	res := kittest.Run(t, e, map[string]string{"OLLAMA_API_KEY": testKey})
	res.WantCode(t, kit.ExitOK)
	if secrets != 2 || DefaultBaseURL != "https://ollama.com" || Provider != "ollama" {
		t.Fatalf("%d sources, base %s", secrets, DefaultBaseURL)
	}
}
