import { Text, View } from "nsh";
import { Input } from "nsh/base";
import { tr } from "../i18n";
import type { AgentProfile, EngineKind, Member } from "../types";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { Avatar } from "./Avatar";

const engines: Record<EngineKind, string> = {
  agy: "Antigravity",
  codex: "Codex",
  claude: "Claude Code",
  pi: "Pi",
  acp: "ACP",
  openai: "OpenAI API",
  ollama: "Ollama",
  demo: "Demo",
};

export function engineName(engine: EngineKind) {
  return engines[engine] || engine;
}

export function memberSubtitle(member: Member) {
  const engine = engineName(member.engine);
  return [engine, member.model !== member.alias && member.model !== engine ? member.model : ""]
    .filter(Boolean)
    .join(" · ");
}

export function agentSubtitle(a: AgentProfile): string {
  const engine = engineName(a.engine);
  return [engine, a.model && a.model !== a.name && a.model !== engine ? a.model : "", a.effort ? tr().thinkingShort(a.effort) : ""]
    .filter(Boolean)
    .join(" · ");
}

export function searchAgents(agents: AgentProfile[], query: string) {
  const q = query.trim().toLowerCase();
  if (!q) return agents;
  return agents.filter((a) =>
    [a.name, a.engine, engines[a.engine], a.engine === "openai" ? "api" : "", a.model, a.soul].join(" ").toLowerCase().includes(q),
  );
}

export function AgentSearch(props: { value: () => string; change: (value: string) => void }) {
  return (
    <View
      style={continuousSurface(11)}
      class="shrink-0 h-9 bg-muted/80 px-3 flex-row items-center gap-2 border border-border/70 focus-within:border-foreground/35"
    >
      <Icon name="search" size={15} tone="muted" />
      <Input
        value={props.value()}
        placeholder={tr().searchAgentsPlaceholder}
        onChange={({ value }) => props.change(value)}
        class="flex-1 text-[13px] text-foreground"
      />
      {props.value() ? (
        <View
          role="button"
          accessibilityLabel={tr().resetAgentSearch}
          onPress={() => props.change("")}
          class="h-6 w-6 items-center justify-center rounded-full hover:bg-accent active:bg-foreground/10"
        >
          <Icon name="close" size={12} tone="muted" />
        </View>
      ) : null}
    </View>
  );
}

export function AgentFace(props: { agent: () => AgentProfile; size: number }) {
  return (
    <Avatar
      color={() => props.agent().avatar_color}
      glyph={() => props.agent().avatar_glyph}
      seedHint={() => props.agent().name}
      size={props.size}
      animate={false}
    />
  );
}

export function AgentEmptySearch() {
  return (
    <View class="items-center justify-center gap-2 py-7">
      <Icon name="search" size={20} tone="muted" />
      <Text class="text-[13px] text-muted-foreground">{tr().noAgentMatches}</Text>
    </View>
  );
}
