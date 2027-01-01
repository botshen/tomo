// Loaded explicitly by pi. The local capability stays in the runtime, never
// in a tool schema, tool result, prompt, or a command line argument.
export default function (pi) {
  const specs = JSON.parse(process.env.TOMO_TOOL_SPECS || "[]");
  const base = process.env.TOMO_API_URL;
  const token = process.env.TOMO_GRANT;
  for (const tool of specs) {
    pi.registerTool({
      ...tool,
      label: tool.name,
      async execute(_id, args, signal) {
        const res = await fetch(base + "/api/agent/tools", {
          method: "POST",
          headers: { "Content-Type": "application/json", Authorization: "Bearer " + token },
          body: JSON.stringify({ name: tool.name, arguments: args }),
          redirect: "error",
          signal,
        });
        const obj = await res.json();
        if (!res.ok) throw new Error(obj.error || "Tomo tool unavailable");
        return { content: [{ type: "text", text: JSON.stringify(obj) }], details: obj };
      },
    });
  }
}
