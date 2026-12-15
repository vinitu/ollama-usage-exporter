package main

import (
	"encoding/json"
	"testing"

	kit "github.com/vinitu/llm-usage-kit"
	"github.com/vinitu/llm-usage-kit/kittest"
)

// recordUsage maps one /api/usage answer onto a fresh batch (clock: 2026-12-15 10:30 UTC).
func recordUsage(t *testing.T, answer string) (kittest.Batch, error) {
	t.Helper()
	var r usageAnswer
	if err := json.Unmarshal([]byte(answer), &r); err != nil {
		t.Fatal(err)
	}
	b := kittest.NewBatch()
	err := r.record(b.Batch)
	if err == nil {
		err = b.Err()
	}
	return b, err
}

func TestUsageCountsOnlyThisMonth(t *testing.T) {
	b, err := recordUsage(t, `{"granularity":"day","buckets":[
		{"from":"2026-11-30T00:00:00Z","request_count":50,"groups":[{"model":"a","request_count":50}]},
		{"from":"2026-12-01T00:00:00Z","request_count":4,"groups":[{"model":"a","request_count":4}]},
		{"from":"2026-12-02T00:00:00Z","request_count":0,"groups":[]},
		{"from":"2026-12-03T00:00:00Z","request_count":6,"groups":[{"model":"a","request_count":1},{"model":"b","request_count":5}]}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 5, kit.MetricRequestsTotal, "model", "a")
	b.Want(t, 5, kit.MetricRequestsTotal, "model", "b")
	if len(b.Series()) != 2 {
		t.Errorf("an empty day or November made a series: %v", b.Series())
	}
}

// The models of a day always add up to the day's total: what Ollama does not attribute goes to
// "other", whether it says so (remainder, a group without a name) or not (total above the sum).
func TestUsageUnattributedGoesToOther(t *testing.T) {
	b, err := recordUsage(t, `{"granularity":"day","buckets":[
		{"from":"2026-12-01T00:00:00Z","request_count":10,
		 "groups":[{"model":"a","request_count":3},{"model":"","request_count":2}],
		 "remainder":{"request_count":4}}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 3, kit.MetricRequestsTotal, "model", "a")
	b.Want(t, 7, kit.MetricRequestsTotal, "model", "other") // 2 unnamed + 4 remainder + 1 unexplained
}

func TestUsageMoneyAndTokens(t *testing.T) {
	b, err := recordUsage(t, `{"granularity":"day","buckets":[
		{"from":"2026-12-01T00:00:00Z","request_count":3,"usage_usd":0.9,"input_tokens":1000,"cached_input_tokens":400,"output_tokens":90,
		 "groups":[{"model":"a","request_count":2,"usage_usd":0.6,"input_tokens":700,"cached_input_tokens":400,"output_tokens":60}]},
		{"from":"2026-12-02T00:00:00Z","request_count":1,"usage_usd":0.1,"input_tokens":50,"output_tokens":5,
		 "groups":[{"model":"a","request_count":1,"usage_usd":0.1,"input_tokens":50,"output_tokens":5}]}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	// Model a: two days add up; the second day reports no cached tokens at all.
	b.Want(t, 3, kit.MetricRequestsTotal, "model", "a")
	b.Want(t, 0.7, kit.MetricSpendUSD, "model", "a", "window", "month")
	b.Want(t, 350, kit.MetricTokensTotal, "model", "a", "token_type", "input") // (700-400) + 50
	b.Want(t, 400, kit.MetricTokensTotal, "model", "a", "token_type", "cached_input")
	b.Want(t, 65, kit.MetricTokensTotal, "model", "a", "token_type", "output")
	// The rest of day one: total minus the listed group.
	b.Want(t, 1, kit.MetricRequestsTotal, "model", "other")
	b.Want(t, 0.3, kit.MetricSpendUSD, "model", "other", "window", "month")
	b.Want(t, 300, kit.MetricTokensTotal, "model", "other", "token_type", "input")
	b.Want(t, 0, kit.MetricTokensTotal, "model", "other", "token_type", "cached_input")
	b.Want(t, 30, kit.MetricTokensTotal, "model", "other", "token_type", "output")
}

// Rounding in the provider's figures can make the groups add up to slightly more than the total.
// That is not usage of "other".
func TestUsageRoundingNeverMakesAnOtherModel(t *testing.T) {
	b, err := recordUsage(t, `{"granularity":"day","buckets":[
		{"from":"2026-12-01T00:00:00Z","request_count":2,"usage_usd":0.3,"input_tokens":10,"output_tokens":4,
		 "groups":[{"model":"a","request_count":3,"usage_usd":0.30000001,"input_tokens":11,"output_tokens":4}]}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Find(kit.MetricRequestsTotal, "model", "other"); ok {
		t.Errorf("a negative difference became model other: %v", b.Series())
	}
	b.Want(t, 3, kit.MetricRequestsTotal, "model", "a")
}

func TestUsageRefusals(t *testing.T) {
	for name, answer := range map[string]string{
		"hourly buckets":                `{"granularity":"hour","buckets":[]}`,
		"no granularity":                `{"buckets":[{"from":"2026-12-01T00:00:00Z"}]}`,
		"no buckets":                    `{"granularity":"day","buckets":[]}`,
		"a history that starts late":    `{"granularity":"day","buckets":[{"from":"2026-12-03T00:00:00Z","request_count":1}]}`,
		"a bucket with a broken time":   `{"granularity":"day","buckets":[{"from":"1 December","request_count":1}]}`,
		"a bucket without a start time": `{"granularity":"day","buckets":[{"request_count":1}]}`,
	} {
		if _, err := recordUsage(t, answer); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func f(v float64) *float64 { return &v }

func TestMetricsArithmetic(t *testing.T) {
	total := metrics{RequestCount: 5, UsageUSD: f(1), InputTokens: f(100), OutputTokens: f(10)}
	part := metrics{RequestCount: 2, UsageUSD: f(0.4), InputTokens: f(30), CachedInputTokens: f(5)}

	sum := total.plus(part)
	if sum.RequestCount != 7 || *sum.UsageUSD != 1.4 || *sum.InputTokens != 130 || *sum.CachedInputTokens != 5 || *sum.OutputTokens != 10 {
		t.Errorf("plus: %+v", sum)
	}
	if got := (metrics{}).plus(metrics{}); got.UsageUSD != nil || got.InputTokens != nil {
		t.Errorf("a figure neither side reports must stay absent: %+v", got)
	}

	rest := total.minus(part)
	if rest.RequestCount != 3 || *rest.UsageUSD != 0.6 || *rest.InputTokens != 70 || *rest.OutputTokens != 10 {
		t.Errorf("minus: %+v", rest)
	}
	// Only the part reports cached tokens: the difference would be negative, so it is zero.
	if rest.CachedInputTokens == nil || *rest.CachedInputTokens != 0 {
		t.Errorf("minus must clamp at zero: %+v", rest.CachedInputTokens)
	}
	if got := part.minus(total); got.RequestCount != 0 || *got.UsageUSD != 0 {
		t.Errorf("a part minus the total is zero: %+v", got)
	}

	for name, c := range map[string]struct {
		m    metrics
		want bool
	}{
		"nothing":        {metrics{}, false},
		"explicit zeros": {metrics{UsageUSD: f(0), InputTokens: f(0), CachedInputTokens: f(0), OutputTokens: f(0)}, false},
		"requests":       {metrics{RequestCount: 1}, true},
		"money":          {metrics{UsageUSD: f(0.01)}, true},
		"input tokens":   {metrics{InputTokens: f(1)}, true},
		"cached tokens":  {metrics{CachedInputTokens: f(1)}, true},
		"output tokens":  {metrics{OutputTokens: f(1)}, true},
	} {
		if got := c.m.nonZero(); got != c.want {
			t.Errorf("nonZero(%s) = %v", name, got)
		}
	}
}
