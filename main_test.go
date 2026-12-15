package main

import (
	"testing"

	kit "github.com/vinitu/llm-usage-kit"
)

func TestMainExitsWithTheCodeOfTheRun(t *testing.T) {
	old := exit
	defer func() { exit = old }()
	code := -1
	exit = func(c int) { code = c }
	// Nothing configured: a configuration error, so nothing is read and nothing is sent.
	for _, name := range []string{"OLLAMA_API_KEY", "METRICS_URL", "DRY_RUN"} {
		t.Setenv(name, "")
	}
	main()
	if code != kit.ExitConfig {
		t.Fatalf("exit code %d", code)
	}
}

func TestExporterDescription(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "v9.9.9"
	e := exporter()
	if e.Provider != "ollama" || e.Version != "v9.9.9" || e.Setup == nil {
		t.Fatalf("%+v", e)
	}
	version = ""
	if exporter().Version == "" {
		t.Fatal("no version without ldflags")
	}
}
