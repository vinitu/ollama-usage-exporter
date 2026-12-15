// Command ollama-usage-exporter reads the Ollama cloud account's usage and plan limits once,
// pushes them to Prometheus with remote_write, and exits. Configuration is environment only:
// OLLAMA_API_KEY and OLLAMA_BASE_URL here, the shared variables in llm-usage-kit.
package main

import (
	"runtime/debug"

	kit "github.com/vinitu/llm-usage-kit"
)

// version is set at build time with -ldflags "-X main.version=...", else read from the build info.
var version = ""

func main() {
	kit.Main(kit.Exporter{Provider: Provider, Version: buildVersion(), Setup: setup})
}

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
