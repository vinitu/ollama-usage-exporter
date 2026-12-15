package main

import (
	"errors"

	kit "github.com/vinitu/llm-usage-kit"
)

// GET /api/balance: plan limits and credits.

// balanceAnswer covers both shapes of the answer. Current plans report included credits in USD
// (balance_usd, allowance_usd, period); legacy plans report a session and a weekly limit as
// remaining percent. Purchased credits come in both.
type balanceAnswer struct {
	Included struct {
		BalanceUSD   *float64 `json:"balance_usd"`
		AllowanceUSD *float64 `json:"allowance_usd"`
		Period       *struct {
			From  string `json:"from"`
			Until string `json:"until"`
		} `json:"period"`
		Session *legacyWindow `json:"session"`
		Weekly  *legacyWindow `json:"weekly"`
	} `json:"included"`
	Purchased struct {
		BalanceUSD *float64 `json:"balance_usd"`
	} `json:"purchased"`
}

type legacyWindow struct {
	RemainingPercent *float64 `json:"remaining_percent"`
	ResetsAt         string   `json:"resets_at"`
}

func (r balanceAnswer) record(b *kit.Batch) error {
	inc := r.Included
	switch {
	case inc.Session != nil || inc.Weekly != nil:
		b.Plan("legacy", "")
		if err := recordLegacy(b, "session", kit.WindowSession, inc.Session); err != nil {
			return err
		}
		if err := recordLegacy(b, "weekly", kit.WindowWeek, inc.Weekly); err != nil {
			return err
		}
	case inc.BalanceUSD != nil:
		b.Plan("credits", "")
		b.Balance("included", kit.USD, *inc.BalanceUSD)
		if inc.AllowanceUSD != nil && *inc.AllowanceUSD > 0 {
			b.LimitUsed("included", kit.WindowMonth, "", 1 - *inc.BalanceUSD / *inc.AllowanceUSD)
			if inc.Period != nil {
				until, err := kit.ParseTime(inc.Period.Until)
				if err != nil {
					return err
				}
				b.LimitReset("included", kit.WindowMonth, "", until)
			}
		}
	default:
		return errors.New("balance: neither included credits nor legacy limits in the answer")
	}
	if r.Purchased.BalanceUSD != nil {
		b.Balance("purchased", kit.USD, *r.Purchased.BalanceUSD)
	}
	return nil
}

func recordLegacy(b *kit.Batch, limit string, w kit.Window, lw *legacyWindow) error {
	if lw == nil || lw.RemainingPercent == nil {
		return nil
	}
	b.LimitUsed(limit, w, "", (100-*lw.RemainingPercent)/100)
	at, err := kit.ParseTime(lw.ResetsAt)
	if err != nil {
		return err
	}
	b.LimitReset(limit, w, "", at)
	return nil
}
