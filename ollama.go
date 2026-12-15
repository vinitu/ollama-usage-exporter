package main

import (
	"context"
	"net/http"

	kit "github.com/vinitu/llm-usage-kit"
)

// Provider is the value of the provider label.
const Provider = "ollama"

// DefaultBaseURL is the Ollama cloud API.
const DefaultBaseURL = "https://ollama.com"

// setup reads the configuration and returns the two sources: balance (plan limits and credits)
// and usage (month-to-date requests, and on plans that report them, spend and tokens per model).
func setup(env kit.Env, client *kit.HTTP) ([]kit.Source, error) {
	key, err := env.Secret("OLLAMA_API_KEY")
	if err != nil {
		return nil, err
	}
	base, err := env.URL("OLLAMA_BASE_URL", DefaultBaseURL)
	if err != nil {
		return nil, err
	}
	auth := http.Header{"Authorization": {"Bearer " + key}}
	return []kit.Source{
		{Name: "balance", Collect: func(ctx context.Context, b *kit.Batch) error {
			var r balanceAnswer
			if err := client.GetJSON(ctx, base+"/api/balance", auth, &r); err != nil {
				return err
			}
			return r.record(b)
		}},
		{Name: "usage", Collect: func(ctx context.Context, b *kit.Batch) error {
			var r usageAnswer
			if err := client.GetJSON(ctx, base+"/api/usage?range=30d&group_by=model", auth, &r); err != nil {
				return err
			}
			return r.record(b)
		}},
	}, nil
}
