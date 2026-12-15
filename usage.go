package main

import (
	"errors"
	"fmt"

	kit "github.com/vinitu/llm-usage-kit"
)

// GET /api/usage?range=30d&group_by=model: requests, and on current plans spend and tokens.

// otherModel collects the requests Ollama does not attribute to one of the models it lists
// (it returns the top models only, plus an optional remainder).
const otherModel = "other"

// metrics is the figure set Ollama reports for a total, a bucket, a group or the remainder.
// Legacy plans report request_count only; the other fields are then absent.
type metrics struct {
	RequestCount      float64  `json:"request_count"`
	UsageUSD          *float64 `json:"usage_usd"`
	InputTokens       *float64 `json:"input_tokens"` // includes cached_input_tokens
	CachedInputTokens *float64 `json:"cached_input_tokens"`
	OutputTokens      *float64 `json:"output_tokens"`
}

type group struct {
	Model string `json:"model"`
	metrics
}

type bucket struct {
	From  string `json:"from"`
	Until string `json:"until"`
	metrics
	Groups    []group  `json:"groups"`
	Remainder *metrics `json:"remainder"`
}

type usageAnswer struct {
	Range       string   `json:"range"`
	Granularity string   `json:"granularity"`
	Buckets     []bucket `json:"buckets"`
}

// record adds every daily bucket since the start of the calendar month (UTC). Ollama lists the
// top models per bucket; whatever the listed models and the remainder do not explain goes to
// model "other", so the per-model figures always add up to the bucket total.
func (r usageAnswer) record(b *kit.Batch) error {
	if r.Granularity != "day" {
		return fmt.Errorf("usage: expected daily buckets, got %q", r.Granularity)
	}
	start := kit.MonthStart(b.Now())
	reached := false
	for _, bk := range r.Buckets {
		from, err := kit.ParseTime(bk.From)
		if err != nil {
			return err
		}
		if from.IsZero() {
			// No start time: counting it as "before this month" would drop its usage in silence.
			return errors.New("usage: a bucket has no start time")
		}
		if !from.After(start) {
			reached = true
		}
		if from.Before(start) {
			continue
		}
		var listed metrics
		for _, g := range bk.Groups {
			model := g.Model
			if model == "" {
				model = otherModel
			}
			add(b, model, g.metrics)
			listed = listed.plus(g.metrics)
		}
		if bk.Remainder != nil {
			add(b, otherModel, *bk.Remainder)
			listed = listed.plus(*bk.Remainder)
		}
		if rest := bk.minus(listed); rest.nonZero() {
			add(b, otherModel, rest)
		}
	}
	if !reached {
		return errors.New("usage: the daily buckets do not reach back to the start of the month")
	}
	return nil
}

func add(b *kit.Batch, model string, m metrics) {
	u := kit.Usage{Model: model}
	b.MonthRequests(u, m.RequestCount)
	if m.UsageUSD != nil {
		b.Spend(kit.WindowMonth, u, *m.UsageUSD)
	}
	if m.InputTokens != nil {
		cached := 0.0
		if m.CachedInputTokens != nil {
			cached = *m.CachedInputTokens
		}
		b.MonthTokens(u, kit.TokenInput, *m.InputTokens-cached)
		b.MonthTokens(u, kit.TokenCachedInput, cached)
	}
	if m.OutputTokens != nil {
		b.MonthTokens(u, kit.TokenOutput, *m.OutputTokens)
	}
}

func opt(a, c *float64, sign float64) *float64 {
	if a == nil && c == nil {
		return nil
	}
	v := 0.0
	if a != nil {
		v = *a
	}
	if c != nil {
		v += sign * *c
	}
	return &v
}

func (m metrics) plus(o metrics) metrics {
	return metrics{
		RequestCount:      m.RequestCount + o.RequestCount,
		UsageUSD:          opt(m.UsageUSD, o.UsageUSD, 1),
		InputTokens:       opt(m.InputTokens, o.InputTokens, 1),
		CachedInputTokens: opt(m.CachedInputTokens, o.CachedInputTokens, 1),
		OutputTokens:      opt(m.OutputTokens, o.OutputTokens, 1),
	}
}

// minus returns what the bucket total holds beyond the listed groups. Rounding in the provider's
// figures can make a difference slightly negative; it is dropped then.
func (m metrics) minus(o metrics) metrics {
	clamp := func(p *float64) *float64 {
		if p != nil && *p < 1e-9 {
			z := 0.0
			return &z
		}
		return p
	}
	d := metrics{
		RequestCount:      m.RequestCount - o.RequestCount,
		UsageUSD:          clamp(opt(m.UsageUSD, o.UsageUSD, -1)),
		InputTokens:       clamp(opt(m.InputTokens, o.InputTokens, -1)),
		CachedInputTokens: clamp(opt(m.CachedInputTokens, o.CachedInputTokens, -1)),
		OutputTokens:      clamp(opt(m.OutputTokens, o.OutputTokens, -1)),
	}
	if d.RequestCount < 0 {
		d.RequestCount = 0
	}
	return d
}

func (m metrics) nonZero() bool {
	nz := func(p *float64) bool { return p != nil && *p > 0 }
	return m.RequestCount > 0 || nz(m.UsageUSD) || nz(m.InputTokens) || nz(m.CachedInputTokens) || nz(m.OutputTokens)
}
