import { computed, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { CatalogItem } from "../types";

interface PickerDialogProps {
  open: () => boolean;
  mode: () => "create" | "invite";
  catalog: () => CatalogItem[];
  existingModels: () => string[];
  onClose: () => void;
  onRefresh?: () => void;
  onConfirm: (title: string, picked: CatalogItem[]) => void;
}

interface EngineGroup {
  id: string;
  label: string;
  items: CatalogItem[];
}

export function PickerDialog(props: PickerDialogProps) {
  const groupName = signal("");
  const query = signal("");
  const activeEngine = signal("all");
  const selectedIds = signal<string[]>([]);

  const groups = computed<EngineGroup[]>(() => {
    const map = new Map<string, EngineGroup>();
    for (const item of props.catalog()) {
      const key = `${item.engine}:${item.engine_label}`;
      const existing = map.get(key);
      if (existing) {
        existing.items.push(item);
      } else {
        map.set(key, {
          id: key,
          label: item.engine_label,
          items: [item],
        });
      }
    }
    return Array.from(map.values());
  });

  const filteredGroups = computed<EngineGroup[]>(() => {
    const q = query().trim().toLowerCase();
    const eng = activeEngine();
    const out: EngineGroup[] = [];
    for (const g of groups()) {
      if (eng !== "all" && g.id !== eng) continue;
      const items = g.items.filter((it) => {
        if (!q) return true;
        return `${it.name} ${it.alias} ${it.model} ${it.engine_label} ${it.subtitle}`
          .toLowerCase()
          .includes(q);
      });
      if (items.length > 0) {
        out.push({ ...g, items });
      }
    }
    return out;
  });

  const pickedItems = computed<CatalogItem[]>(() => {
    const byId = new Map(props.catalog().map((c) => [c.id, c]));
    return selectedIds()
      .map((id) => byId.get(id))
      .filter((x): x is CatalogItem => Boolean(x));
  });

  const toggle = (id: string) => {
    selectedIds.update((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  const resetAndClose = () => {
    groupName.set("");
    query.set("");
    activeEngine.set("all");
    selectedIds.set([]);
    props.onClose();
  };

  const submit = () => {
    const picked = pickedItems();
    if (picked.length === 0) return;
    props.onConfirm(groupName().trim(), picked);
    resetAndClose();
  };

  return (
    <Dialog
      open={props.open()}
      onCancel={resetAndClose}
      backdropClass="bg-black/35"
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View class="w-[660px] max-w-full h-[590px] max-h-full bg-background rounded-2xl border border-border overflow-hidden flex-col shadow-xl">
        {/* Header */}
        <View class="shrink-0 flex-row items-center justify-between px-5 pt-4 pb-3 border-b border-border/70">
          <View class="flex-row items-center gap-2.5">
            <Text class="text-base font-semibold text-foreground">
              {props.mode() === "create" ? tr().newGroupTitle : tr().inviteTitle}
            </Text>
            {props.onRefresh ? (
              <View
                role="button"
                onPress={props.onRefresh}
                class="px-2 h-6 rounded-md bg-muted/70 border border-border/70 items-center justify-center active:bg-muted"
              >
                <Text class="text-xs text-muted-foreground">↻ {tr().refresh}</Text>
              </View>
            ) : null}
          </View>
          <View
            role="button"
            accessibilityLabel={tr().cancel}
            onPress={resetAndClose}
            class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">✕</Text>
          </View>
        </View>

        {/* Top search & optional group name */}
        <View class="shrink-0 px-5 pt-3 pb-2.5 gap-2.5 border-b border-border/40">
          <View class="flex-row gap-2.5">
            {props.mode() === "create" ? (
              <View class="flex-1 bg-muted/70 rounded-xl px-3 h-9 justify-center border border-border/80">
                <Input
                  value={groupName()}
                  placeholder={tr().groupNamePlaceholder}
                  onChange={({ value }) => groupName.set(value)}
                  class="text-sm text-foreground"
                />
              </View>
            ) : null}
            <View class="flex-1 bg-muted/70 rounded-xl px-3 h-9 justify-center border border-border/80">
              <Input
                value={query()}
                placeholder={tr().searchPlaceholder}
                onChange={({ value }) => query.set(value)}
                class="text-sm text-foreground"
              />
            </View>
          </View>

          {/* Engine filter tabs */}
          <View class="flex-row flex-wrap gap-1.5">
            <View
              role="button"
              onPress={() => activeEngine.set("all")}
              class={`px-3 h-7 rounded-full flex-row items-center gap-1 border ${
                activeEngine() === "all"
                  ? "bg-accent border-primary/45"
                  : "bg-muted/60 border-border/80"
              }`}
            >
              <Text
                class={`text-xs font-medium ${
                  activeEngine() === "all" ? "text-primary" : "text-foreground"
                }`}
              >
                {tr().all} {props.catalog().length}
              </Text>
            </View>
            {groups().map((g) => {
              const on = activeEngine() === g.id;
              return (
                <View
                  role="button"
                  onPress={() => activeEngine.set(g.id)}
                  class={`px-3 h-7 rounded-full flex-row items-center gap-1 border ${
                    on ? "bg-accent border-primary/45" : "bg-muted/60 border-border/80"
                  }`}
                >
                  <Text class={`text-xs font-medium ${on ? "text-primary" : "text-foreground"}`}>
                    {g.label} {g.items.length}
                  </Text>
                </View>
              );
            })}
          </View>
        </View>

        {/* Grouped 2-column card grid with clean spacing */}
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-4 pt-3 pb-4">
          {filteredGroups().map((g) => {
            const rows: CatalogItem[][] = [];
            for (let i = 0; i < g.items.length; i += 2) {
              rows.push(g.items.slice(i, i + 2));
            }
            return (
              <View class="gap-2">
                <View class="flex-row items-center gap-2">
                  <View class="w-2 h-2 rounded-full bg-primary" />
                  <Text class="text-xs font-semibold text-foreground">{g.label}</Text>
                  <Text class="text-xs text-muted-foreground">
                    {g.items.length} {tr().availableSuffix}
                  </Text>
                  <View class="flex-1 h-[1px] bg-border/70" />
                </View>

                <View class="gap-2.5">
                  {rows.map((pair) => (
                    <View class="flex-row gap-2.5">
                      {pair.map((item) => {
                        const alreadyIn =
                          props.mode() === "invite" &&
                          props.existingModels().includes(`${item.engine}:${item.model}`);
                        const disabled = alreadyIn || !item.available;
                        const checked = selectedIds().includes(item.id);
                        return (
                          <View
                            role="button"
                            accessibilityLabel={item.name}
                            onPress={() => {
                              if (!disabled) toggle(item.id);
                            }}
                            class={`flex-1 flex-row items-center gap-2.5 px-3 py-2.5 rounded-xl border ${
                              disabled
                                ? "bg-muted/45 border-border/50 opacity-55"
                                : checked
                                  ? "bg-accent border-primary"
                                  : "bg-background border-border"
                            }`}
                          >
                            <Avatar color={item.avatar_color} glyph={item.avatar_glyph} size={32} />
                            <View class="flex-1 gap-0.5">
                              <Text class="text-sm font-medium text-foreground line-clamp-1">
                                {item.name}
                              </Text>
                              <Text class="text-xs text-muted-foreground line-clamp-1">
                                {item.subtitle}
                              </Text>
                            </View>
                            {alreadyIn ? (
                              <View class="px-1.5 py-0.5 rounded bg-muted">
                                <Text class="text-xs text-muted-foreground">{tr().inRoom}</Text>
                              </View>
                            ) : !item.available ? (
                              <View class="px-1.5 py-0.5 rounded bg-muted">
                                <Text class="text-xs text-muted-foreground">{tr().notDetected}</Text>
                              </View>
                            ) : (
                              <View
                                class={`w-5 h-5 rounded-full items-center justify-center border ${
                                  checked
                                    ? "bg-primary border-primary"
                                    : "bg-background border-border"
                                }`}
                              >
                                {checked ? (
                                  <Text class="text-xs text-white font-bold">✓</Text>
                                ) : null}
                              </View>
                            )}
                          </View>
                        );
                      })}
                      {pair.length === 1 ? <View class="flex-1" /> : null}
                    </View>
                  ))}
                </View>
              </View>
            );
          })}
        </Scroll>

        {/* Selected chips preview */}
        {pickedItems().length > 0 ? (
          <View class="px-5 py-2 border-t border-border/60 flex-row flex-wrap gap-1.5">
            {pickedItems().map((item) => (
              <View
                role="button"
                onPress={() => toggle(item.id)}
                class="flex-row items-center gap-1.5 pl-1.5 pr-2.5 h-6 rounded-full bg-accent border border-primary/35"
              >
                <Avatar color={item.avatar_color} glyph={item.avatar_glyph} size={16} />
                <Text class="text-xs font-medium text-foreground">{item.name}</Text>
                <Text class="text-xs text-muted-foreground">×</Text>
              </View>
            ))}
          </View>
        ) : null}

        {/* Footer */}
        <View class="px-5 py-3 border-t border-border/70 flex-row items-center justify-between">
          <View class="flex-row items-center gap-3">
            <Text class="text-xs text-muted-foreground">
              {tr().selectedCount(selectedIds().length)}
            </Text>
            {selectedIds().length > 0 ? (
              <View role="button" onPress={() => selectedIds.set([])}>
                <Text class="text-xs font-medium text-primary">{tr().clear}</Text>
              </View>
            ) : null}
          </View>
          <View class="flex-row items-center gap-2">
            <View
              role="button"
              onPress={resetAndClose}
              class="px-4 h-8 rounded-lg border border-border items-center justify-center active:bg-muted"
            >
              <Text class="text-sm text-foreground">{tr().cancel}</Text>
            </View>
            <View
              role="button"
              onPress={submit}
              class={`px-4 h-8 rounded-lg items-center justify-center ${
                selectedIds().length > 0
                  ? "bg-primary active:bg-primary/90"
                  : "bg-muted opacity-50"
              }`}
            >
              <Text
                class={`text-sm font-medium ${
                  selectedIds().length > 0 ? "text-primary-foreground" : "text-muted-foreground"
                }`}
              >
                {props.mode() === "create" ? tr().createGroup : tr().inviteJoin}
              </Text>
            </View>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
