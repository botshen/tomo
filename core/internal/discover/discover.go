package discover

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tomo.dev/core/internal/model"
)

// CLIStatus summarizes whether a local CLI runtime was detected.
type CLIStatus struct {
	Engine    model.EngineKind `json:"engine"`
	Label     string           `json:"label"`
	Binary    string           `json:"binary"`
	Path      string           `json:"path,omitempty"`
	Available bool             `json:"available"`
}

var (
	cacheMu     sync.Mutex
	cachedPiAt  time.Time
	cachedPiOut []model.CatalogItem
)

// FindBinary looks up a CLI binary in PATH and common user-local directories.
func FindBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", name),
		filepath.Join(home, ".npm-global", "bin", name),
		filepath.Join(home, ".bun", "bin", name),
		filepath.Join(home, ".cargo", "bin", name),
		"/opt/homebrew/bin/" + name,
		"/usr/local/bin/" + name,
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// ProbeCLIs returns detection status for all supported local agent CLIs.
func ProbeCLIs() []CLIStatus {
	specs := []struct {
		engine model.EngineKind
		label  string
		bin    string
	}{
		{model.EngineCodex, "Codex CLI", "codex"},
		{model.EngineClaude, "Claude Code", "claude"},
		{model.EnginePi, "Pi CLI", "pi"},
		{model.EngineAntigravity, "Antigravity CLI", "agy"},
		{model.EngineOllama, "Ollama", "ollama"},
	}
	out := make([]CLIStatus, 0, len(specs))
	for _, sp := range specs {
		p := FindBinary(sp.bin)
		out = append(out, CLIStatus{
			Engine:    sp.engine,
			Label:     sp.label,
			Binary:    sp.bin,
			Path:      p,
			Available: p != "",
		})
	}
	return out
}

// Catalog discovers real local CLIs, local Pi models, Ollama models, and user
// OpenAI-compatible endpoints, plus built-in Demo bots for zero-key testing.
func Catalog(cfg model.LocalConfig) []model.CatalogItem {
	var items []model.CatalogItem

	// 1. Codex CLI
	codexBin := FindBinary("codex")
	codexSub := "Codex CLI"
	if codexBin == "" {
		codexSub = "Codex CLI (未检测到)"
	}
	items = append(items,
		model.CatalogItem{
			ID: "codex:default", Name: "Codex (默认)", Alias: "codex",
			Engine: model.EngineCodex, EngineLabel: "Codex CLI",
			Model: "", Subtitle: codexSub,
			AvatarColor: "#10B981", AvatarGlyph: "⬡", Available: codexBin != "",
		},
		model.CatalogItem{
			ID: "codex:gpt-5.4", Name: "GPT-5.4", Alias: "gpt-5.4",
			Engine: model.EngineCodex, EngineLabel: "Codex CLI",
			Model: "gpt-5.4", Subtitle: codexSub,
			AvatarColor: "#059669", AvatarGlyph: "⬢", Available: codexBin != "",
		},
	)

	// 2. Claude Code CLI
	claudeBin := FindBinary("claude")
	claudeSub := "Claude Code CLI"
	if claudeBin == "" {
		claudeSub = "Claude Code (未检测到)"
	}
	items = append(items,
		model.CatalogItem{
			ID: "claude:sonnet", Name: "Claude Sonnet", Alias: "claude-sonnet",
			Engine: model.EngineClaude, EngineLabel: "Claude Code",
			Model: "sonnet", Subtitle: claudeSub,
			AvatarColor: "#D97706", AvatarGlyph: "✳", Available: claudeBin != "",
		},
		model.CatalogItem{
			ID: "claude:opus", Name: "Claude Opus", Alias: "claude-opus",
			Engine: model.EngineClaude, EngineLabel: "Claude Code",
			Model: "opus", Subtitle: claudeSub,
			AvatarColor: "#B45309", AvatarGlyph: "✦", Available: claudeBin != "",
		},
	)

	// 3. Antigravity CLI (agy)
	agyBin := FindBinary("agy")
	agySub := "Antigravity CLI"
	if agyBin == "" {
		agySub = "Antigravity (未检测到)"
	}
	items = append(items,
		model.CatalogItem{
			ID: "agy:default", Name: "Antigravity (默认)", Alias: "agy",
			Engine: model.EngineAntigravity, EngineLabel: "Antigravity",
			Model: "", Subtitle: agySub,
			AvatarColor: "#2563EB", AvatarGlyph: "◈", Available: agyBin != "",
		},
	)

	// 4. Pi CLI (dynamically queries `pi --list-models` on the user's machine)
	piBin := FindBinary("pi")
	if piBin != "" {
		piModels := listPiModels(piBin)
		if len(piModels) > 0 {
			items = append(items, piModels...)
		} else {
			items = append(items, model.CatalogItem{
				ID: "pi:default", Name: "Pi (默认)", Alias: "pi",
				Engine: model.EnginePi, EngineLabel: "Pi CLI",
				Model: "", Subtitle: "Pi CLI",
				AvatarColor: "#8B5CF6", AvatarGlyph: "π", Available: true,
			})
		}
	}

	// 5. User-configured OpenAI-compatible endpoints (from ~/.tomo/config.json + env)
	if envKey := strings.TrimSpace(os.Getenv("TOMO_OPENAI_API_KEY")); envKey != "" {
		mod := strings.TrimSpace(os.Getenv("TOMO_OPENAI_MODEL"))
		if mod == "" {
			mod = "gpt-4o-mini"
		}
		items = append(items, model.CatalogItem{
			ID: "openai:env:" + mod, Name: mod, Alias: shortModelAlias(mod),
			Engine: model.EngineOpenAI, EngineLabel: "OpenAI API",
			Model: mod, Subtitle: "Env TOMO_OPENAI_API_KEY",
			AvatarColor: "#0EA5E9", AvatarGlyph: "◎", Available: true,
		})
	}
	for _, ep := range cfg.OpenAIEndpoints {
		for idx, mod := range ep.Models {
			items = append(items, model.CatalogItem{
				ID: "openai:" + ep.ID + ":" + mod, Name: mod, Alias: shortModelAlias(mod),
				Engine: model.EngineOpenAI, EngineLabel: ep.Name,
				EndpointID: ep.ID, Model: mod, Subtitle: ep.BaseURL,
				AvatarColor: pickColor(idx), AvatarGlyph: "◎", Available: true,
			})
		}
	}

	// 6. Ollama local daemon (best-effort fast probe)
	if ollamaModels := listOllamaModels(); len(ollamaModels) > 0 {
		items = append(items, ollamaModels...)
	}

	// 7. Built-in offline Demo squad (always available with zero config)
	items = append(items,
		model.CatalogItem{
			ID: "demo:tomo-lead", Name: "Tomo Lead (演示)", Alias: "tomo-lead",
			Engine: model.EngineDemo, EngineLabel: "内置演示",
			Model: "tomo-demo-fast", Subtitle: "免配置模拟流式",
			AvatarColor: "#22C55E", AvatarGlyph: "◉", Available: true,
		},
		model.CatalogItem{
			ID: "demo:tomo-spark", Name: "Tomo Spark (演示)", Alias: "tomo-spark",
			Engine: model.EngineDemo, EngineLabel: "内置演示",
			Model: "tomo-demo-creative", Subtitle: "免配置并发协作者",
			AvatarColor: "#3B82F6", AvatarGlyph: "✦", Available: true,
		},
		model.CatalogItem{
			ID: "demo:tomo-scout", Name: "Tomo Scout (演示)", Alias: "tomo-scout",
			Engine: model.EngineDemo, EngineLabel: "内置演示",
			Model: "tomo-demo-scout", Subtitle: "免配置调研助手",
			AvatarColor: "#F97316", AvatarGlyph: "◈", Available: true,
		},
	)

	return items
}

func listPiModels(piBin string) []model.CatalogItem {
	cacheMu.Lock()
	if time.Since(cachedPiAt) < 60*time.Second && len(cachedPiOut) > 0 {
		out := append([]model.CatalogItem(nil), cachedPiOut...)
		cacheMu.Unlock()
		return out
	}
	cacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, piBin, "--list-models").Output()
	if err != nil {
		return nil
	}

	var out []model.CatalogItem
	seen := make(map[string]bool)
	lines := strings.Split(string(raw), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] == "provider" || strings.HasPrefix(fields[0], "-") {
			continue
		}
		provider, modID := fields[0], fields[1]
		full := provider + "/" + modID
		if seen[full] {
			continue
		}
		seen[full] = true
		short := shortModelAlias(modID)
		out = append(out, model.CatalogItem{
			ID:          "pi:" + full,
			Name:        short,
			Alias:       short,
			Engine:      model.EnginePi,
			EngineLabel: "Pi CLI",
			Model:       full,
			Subtitle:    provider,
			AvatarColor: pickColor(len(out)),
			AvatarGlyph: "π",
			Available:   true,
		})
		if len(out) >= 24 {
			break
		}
	}

	cacheMu.Lock()
	cachedPiAt = time.Now()
	cachedPiOut = append([]model.CatalogItem(nil), out...)
	cacheMu.Unlock()
	return out
}

func listOllamaModels() []model.CatalogItem {
	client := &http.Client{Timeout: 350 * time.Millisecond}
	resp, err := client.Get("http://127.0.0.1:11434/api/tags")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}
	out := make([]model.CatalogItem, 0, len(payload.Models))
	for i, m := range payload.Models {
		if m.Name == "" {
			continue
		}
		out = append(out, model.CatalogItem{
			ID:          "ollama:" + m.Name,
			Name:        m.Name,
			Alias:       shortModelAlias(m.Name),
			Engine:      model.EngineOllama,
			EngineLabel: "Ollama",
			Model:       m.Name,
			Subtitle:    "Local Ollama",
			AvatarColor: pickColor(i + 2),
			AvatarGlyph: "●",
			Available:   true,
		})
	}
	return out
}

func shortModelAlias(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}
	r := []rune(s)
	if len(r) > 26 {
		s = string(r[:26])
	}
	return s
}

func pickColor(i int) string {
	palette := []string{"#6366F1", "#EC4899", "#0EA5E9", "#10B981", "#F59E0B", "#8B5CF6", "#14B8A6", "#F97316"}
	return palette[i%len(palette)]
}
