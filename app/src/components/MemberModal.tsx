import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { CatalogItem, EngineKind, Member, MemberPatch } from "../types";

const GLYPHS = ["◉", "✦", "◈", "⬡", "✳", "◎", "●", "★"];
const COLORS = [
  "#2563EB",
  "#10B981",
  "#F97316",
  "#8B5CF6",
  "#0EA5E9",
  "#EC4899",
  "#14B8A6",
  "#EAB308",
];

interface MemberModalProps {
  member: () => Member | null;
  canMakeSteward: () => boolean;
  catalog: () => CatalogItem[];
  onClose: () => void;
  onSave: (memberId: string, patch: MemberPatch) => void;
}

export function MemberModal(props: MemberModalProps) {
  const alias = signal("");
  const soul = signal("");
  const effort = signal("");
  const avatarColor = signal("#2563EB");
  const avatarGlyph = signal("◉");
  const engine = signal<EngineKind>("codex");
  const endpointId = signal("");
  const model = signal("");
  const makeSteward = signal(false);
  const modelQuery = signal("");

  effect(() => {
    const m = props.member();
    if (!m) return;
    alias.set(m.alias);
    soul.set(m.soul ?? "");
    effort.set(m.effort ?? "");
    avatarColor.set(m.avatar_color || "#2563EB");
    avatarGlyph.set(m.avatar_glyph || "◉");
    engine.set(m.engine);
    endpointId.set(m.endpoint_id ?? "");
    model.set(m.model);
    makeSteward.set(m.is_steward);
    modelQuery.set("");
  });

  const engineTabs = computed(() => {
    const seen = new Map<string, { engine: EngineKind; label: string }>();
    for (const item of props.catalog()) {
      if (!seen.has(item.engine)) {
        seen.set(item.engine, { engine: item.engine, label: item.engine_label });
      }
    }
    return Array.from(seen.values());
  });

  const modelsInEngine = computed(() => {
    const eng = engine();
    const q = modelQuery().trim().toLowerCase();
    return props.catalog().filter((c) => {
      if (c.engine !== eng) return false;
      if (!q) return true;
      return `${c.name} ${c.model} ${c.subtitle}`.toLowerCase().includes(q);
    });
  });

  const save = () => {
    const m = props.member();
    if (!m) return;
    props.onSave(m.id, {
      alias: alias().trim() || m.alias,
      soul: soul(),
      effort: effort(),
      avatar_color: avatarColor(),
      avatar_glyph: avatarGlyph(),
      engine: engine(),
      endpoint_id: endpointId(),
      model: model(),
      is_steward: makeSteward() ? true : undefined,
    });
    props.onClose();
  };

  const effortOptions = () => [
    { id: "", label: tr().effortDefault },
    { id: "low", label: tr().effortLow },
    { id: "medium", label: tr().effortMedium },
    { id: "high", label: tr().effortHigh },
    { id: "xhigh", label: tr().effortXHigh },
  ];

  return (
    <Dialog
      open={props.member() !== null}
      onCancel={props.onClose}
      backdropClass="bg-black/35"
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View class="w-[560px] max-w-full h-[610px] max-h-full bg-background rounded-2xl border border-border overflow-hidden flex-col shadow-xl">
        {/* Header */}
        <View class="shrink-0 flex-row items-center justify-between px-5 pt-4 pb-3 border-b border-border/70">
          <Text class="text-base font-semibold text-foreground">
            {tr().memberProfileTitle(props.member()?.alias ?? "")}
          </Text>
          <View
            role="button"
            accessibilityLabel={tr().cancel}
            onPress={props.onClose}
            class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">✕</Text>
          </View>
        </View>

        {/* Body */}
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-4 py-4">
          {/* Alias */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().memberAliasLabel}</Text>
            <View class="bg-background rounded-xl px-3 h-9 justify-center border border-border">
              <Input
                value={alias()}
                onChange={({ value }) => alias.set(value)}
                class="text-sm text-foreground"
              />
            </View>
          </View>

          {/* Soul */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().soulLabel}</Text>
            <View class="bg-background rounded-xl px-3 py-2 border border-border">
              <Input
                value={soul()}
                placeholder={tr().soulPlaceholder}
                multiline
                onChange={({ value }) => soul.set(value)}
                class="text-sm text-foreground min-h-[64px]"
              />
            </View>
          </View>

          {/* Avatar look */}
          <View class="gap-2">
            <Text class="text-xs font-medium text-foreground">{tr().avatarLookLabel}</Text>
            <View class="flex-row flex-wrap gap-2">
              {GLYPHS.map((g) => {
                const on = avatarGlyph() === g;
                return (
                  <View
                    role="button"
                    onPress={() => avatarGlyph.set(g)}
                    class={`p-1 rounded-xl border ${
                      on ? "border-primary bg-accent" : "border-border/70 bg-background"
                    }`}
                  >
                    <Avatar color={avatarColor()} glyph={g} size={28} />
                  </View>
                );
              })}
            </View>
            <View class="flex-row flex-wrap gap-2 pt-0.5">
              {COLORS.map((c) => {
                const on = avatarColor() === c;
                return (
                  <View
                    role="button"
                    onPress={() => avatarColor.set(c)}
                    class={`w-6 h-6 rounded-full items-center justify-center border-2 ${
                      on ? "border-foreground" : "border-transparent"
                    }`}
                  >
                    <View
                      class="w-4 h-4 rounded-full"
                      style={{ backgroundColor: c }}
                    />
                  </View>
                );
              })}
            </View>
          </View>

          {/* Thinking effort */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().effortLabel}</Text>
            <View class="flex-row flex-wrap gap-1.5">
              {effortOptions().map((opt) => {
                const on = effort() === opt.id;
                return (
                  <View
                    role="button"
                    onPress={() => effort.set(opt.id)}
                    class={`px-3 h-7 rounded-lg border items-center justify-center ${
                      on ? "bg-accent border-primary/50" : "bg-muted/50 border-border/80"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${on ? "text-primary" : "text-foreground"}`}>
                      {opt.label}
                    </Text>
                  </View>
                );
              })}
            </View>
          </View>

          {/* Engine & Model */}
          <View class="gap-2">
            <Text class="text-xs font-medium text-foreground">{tr().engineModelLabel}</Text>
            <View class="flex-row flex-wrap gap-1.5">
              {engineTabs().map((tab) => {
                const on = engine() === tab.engine;
                return (
                  <View
                    role="button"
                    onPress={() => {
                      engine.set(tab.engine);
                      const first = props.catalog().find((c) => c.engine === tab.engine);
                      if (first) {
                        model.set(first.model);
                        endpointId.set(first.endpoint_id ?? "");
                        alias.set(first.alias);
                      }
                    }}
                    class={`px-3 h-7 rounded-lg border items-center justify-center ${
                      on ? "bg-accent border-primary/50" : "bg-muted/50 border-border/80"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${on ? "text-primary" : "text-foreground"}`}>
                      {tab.label}
                    </Text>
                  </View>
                );
              })}
            </View>

            <View class="bg-muted/50 rounded-xl px-3 h-8 justify-center border border-border/70">
              <Input
                value={modelQuery()}
                placeholder={tr().searchModelPlaceholder}
                onChange={({ value }) => modelQuery.set(value)}
                class="text-xs text-foreground"
              />
            </View>

            <View class="flex-row flex-wrap gap-1.5">
              {modelsInEngine().map((item) => {
                const on = model() === item.model && engine() === item.engine;
                return (
                  <View
                    role="button"
                    onPress={() => {
                      engine.set(item.engine);
                      model.set(item.model);
                      endpointId.set(item.endpoint_id ?? "");
                      alias.set(item.alias);
                    }}
                    class={`px-2.5 h-7 rounded-lg border items-center justify-center ${
                      on ? "bg-accent border-primary" : "bg-background border-border"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${on ? "text-primary" : "text-foreground"}`}>
                      {item.name}
                    </Text>
                  </View>
                );
              })}
            </View>
          </View>
        </Scroll>

        {/* Footer */}
        <View class="shrink-0 px-5 py-3 border-t border-border/70 flex-row items-center justify-between">
          <View>
            {props.canMakeSteward() && !makeSteward() ? (
              <View
                role="button"
                onPress={() => makeSteward.set(true)}
                class="px-3 h-8 rounded-lg bg-emerald-500/12 border border-emerald-500/30 items-center justify-center"
              >
                <Text class="text-xs font-medium text-emerald-700">{tr().makeSteward}</Text>
              </View>
            ) : null}
          </View>
          <View class="flex-row items-center gap-2">
            <View
              role="button"
              onPress={props.onClose}
              class="px-4 h-8 rounded-lg border border-border items-center justify-center active:bg-muted"
            >
              <Text class="text-sm text-foreground">{tr().cancel}</Text>
            </View>
            <View
              role="button"
              onPress={save}
              class="px-4 h-8 rounded-lg bg-primary items-center justify-center active:bg-primary/90"
            >
              <Text class="text-sm font-medium text-primary-foreground">{tr().save}</Text>
            </View>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
