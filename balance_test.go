package main

import (
	"encoding/json"
	"testing"

	kit "github.com/vinitu/llm-usage-kit"
	"github.com/vinitu/llm-usage-kit/kittest"
)

// recordBalance maps one /api/balance answer onto a fresh batch.
func recordBalance(t *testing.T, answer string) (kittest.Batch, error) {
	t.Helper()
	var r balanceAnswer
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

func TestBalanceLegacyShapes(t *testing.T) {
	// Only the weekly limit, and no purchased block at all.
	b, err := recordBalance(t, `{"included":{"weekly":{"remaining_percent":25,"resets_at":"2026-12-19T00:00:00Z"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 1, kit.MetricPlanInfo, "plan", "legacy")
	b.Want(t, 0.75, kit.MetricLimitUsedRatio, "limit", "weekly", "window", "week")
	b.Want(t, 1797638400, kit.MetricLimitResetTimestamp, "limit", "weekly", "window", "week")
	b.WantNone(t, kit.MetricBalanceUSD)
	if len(b.Series()) != 3 {
		t.Errorf("unexpected series: %v", b.Series())
	}

	// A limit without a percentage is skipped; one without a reset time has no reset series.
	b, err = recordBalance(t, `{"included":{"session":{"resets_at":"2026-12-15T13:00:00Z"},"weekly":{"remaining_percent":100}}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 0, kit.MetricLimitUsedRatio, "limit", "weekly", "window", "week")
	b.WantNone(t, kit.MetricLimitResetTimestamp)
	if _, ok := b.Find(kit.MetricLimitUsedRatio, "limit", "session", "window", "session"); ok {
		t.Error("a session limit without a percentage was recorded")
	}

	// More used than the plan holds: the ratio goes above 1 instead of being cut.
	b, err = recordBalance(t, `{"included":{"session":{"remaining_percent":-10}}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 1.1, kit.MetricLimitUsedRatio, "limit", "session", "window", "session")
}

func TestBalanceCreditShapes(t *testing.T) {
	// No allowance: the balance is known, the used share is not.
	b, err := recordBalance(t, `{"included":{"balance_usd":7.5},"purchased":{"balance_usd":1}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 1, kit.MetricPlanInfo, "plan", "credits")
	b.Want(t, 7.5, kit.MetricBalanceUSD, "kind", "included")
	b.Want(t, 1, kit.MetricBalanceUSD, "kind", "purchased")
	b.WantNone(t, kit.MetricLimitUsedRatio)

	// An allowance of zero would divide by zero: no used share then.
	b, err = recordBalance(t, `{"included":{"balance_usd":0,"allowance_usd":0}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.WantNone(t, kit.MetricLimitUsedRatio)

	// An allowance without a period: the used share, no reset time.
	b, err = recordBalance(t, `{"included":{"balance_usd":5,"allowance_usd":20}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 0.75, kit.MetricLimitUsedRatio, "limit", "included", "window", "month")
	b.WantNone(t, kit.MetricLimitResetTimestamp)

	// The full shape.
	b, err = recordBalance(t, `{"included":{"balance_usd":5,"allowance_usd":20,"period":{"from":"2026-11-23T00:00:00Z","until":"2026-12-23T00:00:00Z"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	b.Want(t, 1797984000, kit.MetricLimitResetTimestamp, "limit", "included", "window", "month")
}

func TestBalanceRefusals(t *testing.T) {
	for name, answer := range map[string]string{
		"an empty answer":            `{}`,
		"only purchased credits":     `{"purchased":{"balance_usd":3}}`,
		"a session reset time":       `{"included":{"session":{"remaining_percent":50,"resets_at":"soon"}}}`,
		"a weekly reset time":        `{"included":{"weekly":{"remaining_percent":50,"resets_at":"2026-12-19"}}}`,
		"a period end that is wrong": `{"included":{"balance_usd":5,"allowance_usd":20,"period":{"until":"next month"}}}`,
	} {
		if _, err := recordBalance(t, answer); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
