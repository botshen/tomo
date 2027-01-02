// Loaded explicitly by pi for a saved OpenAI-compatible account. The base URL
// points at tomod on loopback; the key is a single-turn Tomo token read from the
// environment, never the account's real credential.
export default function (pi) {
  const cfg = JSON.parse(process.env.TOMO_BRIDGE_PROVIDER || "{}");
  if (!cfg.baseUrl || !cfg.model) return;
  pi.registerProvider("tomo-bridge", {
    name: cfg.name || "Tomo",
    baseUrl: cfg.baseUrl,
    apiKey: "$TOMO_BRIDGE_TOKEN",
    api: "openai-completions",
    models: [
      {
        type: "chat",
        id: cfg.model,
        name: cfg.model,
        reasoning: !!cfg.reasoning,
        input: cfg.images ? ["text", "image"] : ["text"],
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
        contextWindow: cfg.contextWindow || 128000,
        maxTokens: cfg.maxTokens || 16384,
      },
    ],
  });
}
