package discover

import (
	"bufio"
	"cmp"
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
	probeMu      sync.Mutex
	cacheMu      sync.Mutex
	cachedAt     time.Time
	cachedCodex  []model.CatalogItem
	cachedAgy    []model.CatalogItem
	cachedPi     []model.CatalogItem
	cachedOllama []model.CatalogItem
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
		{model.EngineCodex, "Codex 订阅", "codex"},
		{model.EngineAntigravity, "Antigravity (agy)", "agy"},
		{model.EnginePi, "Pi", "pi"},
		{model.EngineClaude, "Claude Code", "claude"},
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

// InvalidateCache clears the model discovery cache so the next Catalog call re-probes CLIs.
func InvalidateCache() {
	cacheMu.Lock()
	cachedAt = time.Time{}
	cacheMu.Unlock()
}

// Catalog dynamically discovers all real models available from the user's local CLIs
// (Codex via app-server JSON-RPC model/list, Antigravity via `agy models`, Pi via
// `pi --list-models`, Claude Code, Ollama) and configured OpenAI-compatible endpoints.
func Catalog(cfg model.LocalConfig) []model.CatalogItem {
	codexItems, agyItems, piItems, ollamaItems := probeDynamicCLIs()

	var items []model.CatalogItem
	items = append(items, codexItems...)
	items = append(items, agyItems...)
	items = append(items, piItems...)

	// Claude Code CLI models (only shown when local `claude` binary is installed)
	if FindBinary("claude") != "" {
		items = append(items,
			model.CatalogItem{
				ID: "claude:sonnet", Name: "Claude Sonnet", Alias: "claude-sonnet",
				Engine: model.EngineClaude, EngineLabel: "Claude Code",
				Model: "sonnet", Subtitle: "Claude Code CLI",
				Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium",
				AvatarColor: "#D97706", AvatarGlyph: "✳", Available: true,
			},
			model.CatalogItem{
				ID: "claude:opus", Name: "Claude Opus", Alias: "claude-opus",
				Engine: model.EngineClaude, EngineLabel: "Claude Code",
				Model: "opus", Subtitle: "Claude Code CLI",
				Efforts: []string{"low", "medium", "high"}, DefaultEffort: "high",
				AvatarColor: "#B45309", AvatarGlyph: "✦", Available: true,
			},
			model.CatalogItem{
				ID: "claude:haiku", Name: "Claude Haiku", Alias: "claude-haiku",
				Engine: model.EngineClaude, EngineLabel: "Claude Code",
				Model: "haiku", Subtitle: "Claude Code CLI",
				AvatarColor: "#F59E0B", AvatarGlyph: "◈", Available: true,
			},
		)
	}

	// User-configured OpenAI-compatible endpoints (env var + ~/.tomo/config.json)
	if envKey := strings.TrimSpace(os.Getenv("TOMO_OPENAI_API_KEY")); envKey != "" {
		mod := cmp.Or(strings.TrimSpace(os.Getenv("TOMO_OPENAI_MODEL")), "gpt-4o-mini")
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

	items = append(items, ollamaItems...)
	return items
}

// Warm-up, settings and multiple windows can request the same discovery.
// Serialize refreshes and also cache an empty result: an outage must not
// start a new set of CLI processes on every read. A manual refresh during
// a probe joins it without waiting on cacheMu for network or process I/O.
func probeDynamicCLIs() ([]model.CatalogItem, []model.CatalogItem, []model.CatalogItem, []model.CatalogItem) {
	return cachedProbe(discoverModels)
}

func cachedProbe(probe func() ([]model.CatalogItem, []model.CatalogItem, []model.CatalogItem, []model.CatalogItem)) (codex, agy, pi, ollama []model.CatalogItem) {
	probeMu.Lock()
	defer probeMu.Unlock()
	cacheMu.Lock()
	if time.Since(cachedAt) < time.Minute {
		c1 := append([]model.CatalogItem(nil), cachedCodex...)
		c2 := append([]model.CatalogItem(nil), cachedAgy...)
		c3 := append([]model.CatalogItem(nil), cachedPi...)
		c4 := append([]model.CatalogItem(nil), cachedOllama...)
		cacheMu.Unlock()
		return c1, c2, c3, c4
	}
	cacheMu.Unlock()

	codex, agy, pi, ollama = probe()

	cacheMu.Lock()
	cachedAt = time.Now()
	cachedCodex = append([]model.CatalogItem(nil), codex...)
	cachedAgy = append([]model.CatalogItem(nil), agy...)
	cachedPi = append([]model.CatalogItem(nil), pi...)
	cachedOllama = append([]model.CatalogItem(nil), ollama...)
	cacheMu.Unlock()
	return codex, agy, pi, ollama
}

func discoverModels() (codex, agy, pi, ollama []model.CatalogItem) {
	var wg sync.WaitGroup
	if bin := FindBinary("codex"); bin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codex = listCodexModels(bin)
		}()
	}
	if bin := FindBinary("agy"); bin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			agy = listAgyModels(bin)
		}()
	}
	if bin := FindBinary("pi"); bin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pi = listPiModels(bin)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ollama = listOllamaModels()
	}()
	wg.Wait()
	return
}

// listCodexModels speaks standard JSON-RPC to `codex app-server` (`initialize` -> `model/list`)
// to fetch all real subscription models available to the local Codex CLI.
func listCodexModels(codexBin string) []model.CatalogItem {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, codexBin, "app-server")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fallbackCodexItem()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fallbackCodexItem()
	}
	if err := cmd.Start(); err != nil {
		return fallbackCodexItem()
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	writeMsg := func(v any) error {
		raw, _ := json.Marshal(v)
		_, werr := stdin.Write(append(raw, '\n'))
		return werr
	}

	_ = writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"clientInfo": map[string]any{"name": "tomo", "version": "0.3.0"},
		},
	})

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)

	readUntilID := func(wantID int) (json.RawMessage, bool) {
		for scanner.Scan() {
			var env struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &env); err != nil {
				continue
			}
			if env.ID == wantID {
				return env.Result, true
			}
		}
		return nil, false
	}

	if _, ok := readUntilID(1); !ok {
		return fallbackCodexItem()
	}
	_ = writeMsg(map[string]any{"jsonrpc": "2.0", "method": "initialized"})
	_ = writeMsg(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "model/list",
		"params":  map[string]any{"includeHidden": false, "limit": 50},
	})

	raw, ok := readUntilID(2)
	if !ok {
		return fallbackCodexItem()
	}

	var page struct {
		Data []struct {
			ID                      string          `json:"id"`
			Model                   string          `json:"model"`
			DisplayName             string          `json:"displayName"`
			DefaultReasoningEffort  string          `json:"defaultReasoningEffort"`
			SupportedReasoningFlags json.RawMessage `json:"supportedReasoningEfforts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Data) == 0 {
		return fallbackCodexItem()
	}

	out := make([]model.CatalogItem, 0, len(page.Data))
	seen := make(map[string]bool)
	for i, m := range page.Data {
		modID := cmp.Or(m.Model, m.ID)
		if modID == "" || seen[modID] {
			continue
		}
		seen[modID] = true
		display := cmp.Or(strings.TrimSpace(m.DisplayName), modID)
		efforts := parseCodexEfforts(m.SupportedReasoningFlags)
		if len(efforts) == 0 {
			efforts = []string{"low", "medium", "high"}
		}
		out = append(out, model.CatalogItem{
			ID:            "codex:" + modID,
			Name:          display,
			Alias:         shortModelAlias(modID),
			Engine:        model.EngineCodex,
			EngineLabel:   "Codex 订阅",
			Model:         modID,
			Subtitle:      "Codex 订阅",
			Efforts:       efforts,
			DefaultEffort: cmp.Or(m.DefaultReasoningEffort, "medium"),
			AvatarColor:   pickColor(i),
			AvatarGlyph:   pickGlyph(i),
			Available:     true,
		})
	}
	if len(out) == 0 {
		return fallbackCodexItem()
	}
	return out
}

func parseCodexEfforts(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var strList []string
	if err := json.Unmarshal(raw, &strList); err == nil && len(strList) > 0 {
		return strList
	}
	var objList []struct {
		Effort string `json:"reasoningEffort"`
		Value  string `json:"value"`
		ID     string `json:"id"`
	}
	if err := json.Unmarshal(raw, &objList); err == nil && len(objList) > 0 {
		var out []string
		for _, o := range objList {
			if v := cmp.Or(o.Effort, o.Value, o.ID); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	return nil
}

func fallbackCodexItem() []model.CatalogItem {
	return []model.CatalogItem{
		{
			ID: "codex:default", Name: "Codex", Alias: "codex",
			Engine: model.EngineCodex, EngineLabel: "Codex 订阅",
			Model: "", Subtitle: "Codex 订阅",
			Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium",
			AvatarColor: "#10B981", AvatarGlyph: "◉", Available: true,
		},
	}
}

// listAgyModels runs `agy models` and groups effort variants (e.g. `gemini-4-neon-high`,
// `-xhigh`, `-medium`, `-low`) into clean base model cards with supported effort options.
func listAgyModels(agyBin string) []model.CatalogItem {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, agyBin, "models").Output()
	if err != nil {
		return nil
	}

	type agyGroup struct {
		baseID  string
		display string
		efforts []string
		defEff  string
	}
	var order []string
	groups := make(map[string]*agyGroup)

	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Fetching") || !strings.Contains(line, "\t") {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		id := strings.TrimSpace(parts[0])
		label := strings.TrimSpace(parts[1])
		if id == "" {
			continue
		}

		baseID, eff := splitEffortSuffix(id)
		cleanLabel := stripEffortParen(label)
		g, ok := groups[baseID]
		if !ok {
			g = &agyGroup{
				baseID:  baseID,
				display: cmp.Or(cleanLabel, baseID),
				defEff:  eff,
			}
			groups[baseID] = g
			order = append(order, baseID)
		}
		if eff != "" && !contains(g.efforts, eff) {
			g.efforts = append(g.efforts, eff)
		}
	}

	out := make([]model.CatalogItem, 0, len(order))
	for i, key := range order {
		g := groups[key]
		out = append(out, model.CatalogItem{
			ID:            "agy:" + g.baseID,
			Name:          g.display,
			Alias:         shortModelAlias(g.baseID),
			Engine:        model.EngineAntigravity,
			EngineLabel:   "Antigravity (agy)",
			Model:         g.baseID,
			Subtitle:      "Antigravity (agy)",
			Efforts:       sortEfforts(g.efforts),
			DefaultEffort: g.defEff,
			AvatarColor:   pickColor(i + 2),
			AvatarGlyph:   pickGlyph(i + 2),
			Available:     true,
		})
	}
	return out
}

func splitEffortSuffix(id string) (base, effort string) {
	for _, suf := range []string{"-xhigh", "-high", "-medium", "-low", "-max", "-none"} {
		if strings.HasSuffix(id, suf) {
			return strings.TrimSuffix(id, suf), strings.TrimPrefix(suf, "-")
		}
	}
	return id, ""
}

func stripEffortParen(label string) string {
	for _, suf := range []string{" (XHigh)", " (High)", " (Medium)", " (Low)", " (Max)", " (None)"} {
		if strings.HasSuffix(label, suf) {
			return strings.TrimSpace(strings.TrimSuffix(label, suf))
		}
	}
	return label
}

func sortEfforts(in []string) []string {
	rank := map[string]int{"none": 0, "low": 1, "medium": 2, "high": 3, "xhigh": 4, "max": 5}
	out := append([]string(nil), in...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if rank[out[j]] < rank[out[i]] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func listPiModels(piBin string) []model.CatalogItem {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, piBin, "--list-models").Output()
	if err != nil {
		return nil
	}

	var out []model.CatalogItem
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(raw), "\n") {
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
		var efforts []string
		if len(fields) >= 5 && strings.EqualFold(fields[4], "yes") {
			efforts = []string{"low", "medium", "high"}
		}
		out = append(out, model.CatalogItem{
			ID:            "pi:" + full,
			Name:          short,
			Alias:         short,
			Engine:        model.EnginePi,
			EngineLabel:   "Pi",
			Model:         full,
			Subtitle:      provider,
			Efforts:       efforts,
			DefaultEffort: "medium",
			AvatarColor:   pickColor(len(out) + 4),
			AvatarGlyph:   pickGlyph(len(out) + 4),
			Available:     true,
		})
	}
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
			AvatarColor: pickColor(i + 1),
			AvatarGlyph: pickGlyph(i + 1),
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
	palette := []string{"#10B981", "#3B82F6", "#F97316", "#8B5CF6", "#EC4899", "#0EA5E9", "#14B8A6", "#F59E0B"}
	return palette[i%len(palette)]
}

func pickGlyph(i int) string {
	glyphs := []string{"◉", "✦", "◈", "⬡", "✳", "◎", "●", "★"}
	return glyphs[i%len(glyphs)]
}
