import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { AgentProfile, CatalogItem, EngineKind } from "../types";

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

interface AgentFormDialogProps {
  open: () => boolean;
  editing: () => AgentProfile | null;
  catalog: () => CatalogItem[];
  onClose: () => void;
  onRefreshCatalog: () => void;
  onSubmit: (
    data: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
    editId?: string,
  ) => void;
  onDelete?: (id: string) => void;
}

export function AgentFormDialog(props: AgentFormDialogProps) {
  const name = signal("");
  const engine = signal<EngineKind>("codex");
  const endpointId = signal("");
  const model = signal("");
  const effort = signal("");
  const soul = signal("");
  const avatarColor = signal("#10B981");
  const avatarGlyph = signal("◉");
  const modelQuery = signal("");
  const nameTouched = signal(false);

  const runtimeTabs = computed(() => {
    const map = new Map<string, { key: string; engine: EngineKind; endpointId: string; label: string }>();
    for (const item of props.catalog()) {
      const key = `${item.engine}:${item.endpoint_id ?? ""}`;
      if (!map.has(key)) {
        map.set(key, {
          key,
          engine: item.engine,
          endpointId: item.endpoint_id ?? "",
          label: item.engine_label,
        });
      }
    }
    return Array.from(map.values());
  });

  effect(() => {
    if (!props.open()) return;
    const ed = props.editing();
    modelQuery.set("");
    if (ed) {
      nameTouched.set(true);
      name.set(ed.name);
      engine.set(ed.engine);
      endpointId.set(ed.endpoint_id ?? "");
      model.set(ed.model);
      effort.set(ed.effort ?? "");
      soul.set(ed.soul ?? "");
      avatarColor.set(ed.avatar_color || "#10B981");
      avatarGlyph.set(ed.avatar_glyph || "◉");
    } else {
      nameTouched.set(false);
      const first = props.catalog()[0];
      name.set(first?.alias ?? "");
      engine.set(first?.engine ?? "codex");
      endpointId.set(first?.endpoint_id ?? "");
      model.set(first?.model ?? "");
      effort.set(first?.default_effort ?? "");
      soul.set("");
      avatarColor.set(first?.avatar_color ?? "#10B981");
      avatarGlyph.set(first?.avatar_glyph ?? "◉");
    }
  });

  const modelsForRuntime = computed(() => {
    const eng = engine();
    const ep = endpointId();
    const q = modelQuery().trim().toLowerCase();
    return props.catalog().filter((c) => {
      if (c.engine !== eng || (c.endpoint_id ?? "") !== ep) return false;
      if (!q) return true;
      return `${c.name} ${c.model} ${c.subtitle}`.toLowerCase().includes(q);
    });
  });

  const effortOptions = () => [
    { id: "", label: tr().effortDefault },
    { id: "low", label: tr().effortLow },
    { id: "medium", label: tr().effortMedium },
    { id: "high", label: tr().effortHigh },
    { id: "xhigh", label: tr().effortXHigh },
  ];

  const handleSave = () => {
    const trimmed = name().trim();
    if (!trimmed) return;
    props.onSubmit(
      {
        name: trimmed,
        engine: engine(),
        endpoint_id: endpointId(),
        model: model(),
        effort: effort(),
        soul: soul().trim(),
        avatar_color: avatarColor(),
        avatar_glyph: avatarGlyph(),
      },
      props.editing()?.id,
    );
    props.onClose();
  };

  return (
    <Dialog
      open={props.open()}
      onCancel={props.onClose}
      backdropClass="bg-black/35"
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View class="w-[580px] max-w-full h-[620px] max-h-full bg-background rounded-2xl border border-border overflow-hidden flex-col shadow-xl">
        {/* Header */}
        <View class="shrink-0 flex-row items-center justify-between px-5 pt-4 pb-3 border-b border-border/70">
          <View class="flex-row items-center gap-2.5">
            <Avatar color={avatarColor()} glyph={avatarGlyph()} size={26} />
            <Text class="text-base font-semibold text-foreground">
              {props.editing() ? tr().editAgentTitle(props.editing()!.name) : tr().createAgentTitle}
            </Text>
          </View>
          <View
            role="button"
            accessibilityLabel={tr().cancel}
            onPress={props.onClose}
            class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">✕</Text>
          </View>
        </View>

        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-4 py-4">
          {/* Name */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().agentNameLabel}</Text>
            <View class="bg-background rounded-xl px-3 h-9 justify-center border border-border">
              <Input
                value={name()}
                placeholder={tr().agentNamePlaceholder}
                onChange={({ value }) => {
                  nameTouched.set(true);
                  name.set(value);
                }}
                class="text-sm text-foreground"
              />
            </View>
          </View>

          {/* Runtime selector + refresh */}
          <View class="gap-1.5">
            <View class="flex-row items-center justify-between">
              <Text class="text-xs font-medium text-foreground">{tr().runtimeLabel}</Text>
              <View role="button" onPress={props.onRefreshCatalog}>
                <Text class="text-xs text-primary">↻ {tr().refresh}</Text>
              </View>
            </View>
            <View class="flex-row flex-wrap gap-1.5">
              {runtimeTabs().map((tab) => {
                const on = engine() === tab.engine && endpointId() === tab.endpointId;
                return (
                  <View
                    role="button"
                    onPress={() => {
                      engine.set(tab.engine);
                      endpointId.set(tab.endpointId);
                      const first = props
                        .catalog()
                        .find(
                          (c) => c.engine === tab.engine && (c.endpoint_id ?? "") === tab.endpointId,
                        );
                      if (first) {
                        model.set(first.model);
                        effort.set(first.default_effort ?? "");
                        if (!props.editing()) {
                          avatarColor.set(first.avatar_color);
                          avatarGlyph.set(first.avatar_glyph);
                          if (!nameTouched()) {
                            name.set(first.alias);
                          }
                        }
                      }
                    }}
                    class={`px-3 h-7 rounded-lg border items-center justify-center ${
                      on ? "bg-accent border-primary/55" : "bg-muted/50 border-border/80"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${on ? "text-primary" : "text-foreground"}`}>
                      {tab.label}
                    </Text>
                  </View>
                );
              })}
            </View>
          </View>

          {/* Model list for chosen runtime */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().modelLabel}</Text>
            <View class="bg-muted/50 rounded-xl px-3 h-8 justify-center border border-border/70">
              <Input
                value={modelQuery()}
                placeholder={tr().searchModelPlaceholder}
                onChange={({ value }) => modelQuery.set(value)}
                class="text-xs text-foreground"
              />
            </View>
            <View class="flex-row flex-wrap gap-1.5 pt-0.5">
              {modelsForRuntime().map((item) => {
                const on = model() === item.model;
                return (
                  <View
                    role="button"
                    accessibilityLabel={item.name}
                    onPress={() => {
                      model.set(item.model);
                      if (!props.editing()) {
                        avatarColor.set(item.avatar_color);
                        avatarGlyph.set(item.avatar_glyph);
                        if (!nameTouched()) {
                          name.set(item.alias);
                        }
                      }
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

          {/* Soul */}
          <View class="gap-1.5">
            <Text class="text-xs font-medium text-foreground">{tr().soulLabel}</Text>
            <View class="bg-background rounded-xl px-3 py-2 border border-border">
              <Input
                value={soul()}
                placeholder={tr().soulPlaceholder}
                multiline
                onChange={({ value }) => soul.set(value)}
                class="text-sm text-foreground min-h-[58px]"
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
                    <Avatar color={avatarColor()} glyph={g} size={26} />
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
                    <View class="w-4 h-4 rounded-full" style={{ backgroundColor: c }} />
                  </View>
                );
              })}
            </View>
          </View>
        </Scroll>

        {/* Footer */}
        <View class="shrink-0 px-5 py-3 border-t border-border/70 flex-row items-center justify-between">
          <View>
            {props.editing() && props.onDelete ? (
              <View
                role="button"
                onPress={() => {
                  props.onDelete?.(props.editing()!.id);
                  props.onClose();
                }}
                class="px-3 h-8 rounded-lg bg-destructive/10 items-center justify-center"
              >
                <Text class="text-xs font-medium text-destructive">{tr().deleteBtn}</Text>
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
              onPress={handleSave}
              class={`px-4 h-8 rounded-lg items-center justify-center ${
                name().trim() ? "bg-primary active:bg-primary/90" : "bg-muted opacity-50"
              }`}
            >
              <Text
                class={`text-sm font-medium ${
                  name().trim() ? "text-primary-foreground" : "text-muted-foreground"
                }`}
              >
                {props.editing() ? tr().save : tr().create}
              </Text>
            </View>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
