import { computed, effect, Scroll, signal, Text, untracked, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { encodeBotGlyph, resolveBotLook } from "../botAppearance";
import { dialogSubmit } from "../dialogSubmit";
import { tr } from "../i18n";
import type { AgentProfile, CatalogItem, EngineKind } from "../types";
import { ToolbarAction, hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { Avatar } from "./Avatar";
import { BotLookPicker } from "./BotLookPicker";

export interface AgentFormDialogProps {
  open: () => boolean;
  editing: () => AgentProfile | null;
  initialTab?: () => "basic" | "look";
  member?: boolean;
  footer?: () => ReturnType<typeof View>;
  catalog: () => CatalogItem[];
  onClose: () => void;
  onRefreshCatalog: () => Promise<void>;
  onSubmit: (
    data: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
    editId?: string,
  ) => void | Promise<void>;
}

function Choice(props: { label: string; detail?: string; on: boolean; choose: () => void }) {
  return (
    <View
      role="button"
      accessibilityLabel={props.label}
      accessibilityState={{ selected: props.on }}
      onPress={props.choose}
      tooltip={props.detail ? hint(props.detail) : undefined}
      style={continuousSurface(9)}
      class={`max-w-full px-2.5 h-[30px] border flex-row items-center gap-1 ${
        props.on ? "bg-accent border-foreground/40" : "border-border/80 hover:bg-muted active:bg-accent"
      }`}
    >
      {props.on ? <Icon name="check" size={13} strokeWidth={2} /> : null}
      <Text
        class={`shrink text-xs line-clamp-1 ${props.on ? "font-medium text-foreground" : "text-foreground/90"}`}
      >
        {props.label}
      </Text>
    </View>
  );
}

// Reusable profiles and chat-local settings share one editor. Changing the
// runtime must never rename a member or reset a deliberately chosen portrait.
export function createAgentEditor(props: AgentFormDialogProps) {
  const tab = signal<"basic" | "look">("basic");
  const name = signal("");
  const engine = signal<EngineKind>("codex");
  const endpointId = signal("");
  const model = signal("");
  const effort = signal("");
  const soul = signal("");
  const avatarColor = signal("");
  const avatarGlyph = signal("");
  const query = signal("");
  const more = signal(false);
  const refreshing = signal(false);
  const refreshError = signal(false);
  let nameTouched = false;
  let lookTouched = false;
  let session = 0;
  const submission = dialogSubmit(props.onClose);
  const snapshot = () => JSON.stringify([name(), engine(), endpointId(), model(), effort(), soul(), avatarColor(), avatarGlyph()]);
  let original = "";
  const title = () =>
    props.member
      ? tr().memberProfileTitle(props.editing()?.name ?? "")
      : props.editing()
        ? tr().editAgentTitle(props.editing()!.name)
        : tr().createAgentTitle;

  const matchesEngine = (item: CatalogItem) =>
    item.engine === engine() && (item.endpoint_id ?? "") === endpointId();
  const runtimes = computed(() => {
    const choices = new Map<string, CatalogItem>();
    for (const item of props.catalog()) {
      const key = item.engine + ":" + (item.endpoint_id ?? "");
      if (!choices.has(key)) choices.set(key, item);
    }
    return [...choices.values()];
  });
  const models = computed(() => {
    const q = query().trim().toLowerCase();
    return props
      .catalog()
      .filter(
        (c) => matchesEngine(c) && (!q || [c.name, c.model, c.subtitle].join(" ").toLowerCase().includes(q)),
      );
  });
  const shownModels = computed(() => {
    if (more() || models().length <= 8) return models();
    const first = models().slice(0, 8);
    const selected = models().find((m) => m.model === model());
    if (selected && !first.includes(selected)) first[7] = selected;
    return first;
  });
  const select = (item: CatalogItem) => {
    if (!matchesEngine(item)) {
      query.set("");
      more.set(false);
      effort.set(item.default_effort ?? "");
    }
    engine.set(item.engine);
    endpointId.set(item.endpoint_id ?? "");
    model.set(item.model);
    if (!nameTouched) name.set(item.alias);
    if (!lookTouched) {
      avatarColor.set(item.avatar_color);
      avatarGlyph.set(item.avatar_glyph);
    }
  };

  effect(() => {
    session++;
    if (!props.open()) return;
    const ed = props.editing();
    const first = untracked(() => props.catalog()[0]);
    tab.set(props.initialTab?.() ?? "basic");
    query.set("");
    more.set(false);
    refreshing.set(false);
    refreshError.set(false);
    nameTouched = lookTouched = !!ed;
    name.set(ed?.name ?? first?.alias ?? "");
    engine.set(ed?.engine ?? first?.engine ?? "codex");
    endpointId.set(ed ? (ed.endpoint_id ?? "") : (first?.endpoint_id ?? ""));
    model.set(ed?.model ?? first?.model ?? "");
    effort.set(ed ? (ed.effort ?? "") : (first?.default_effort ?? ""));
    soul.set(ed?.soul ?? "");
    avatarColor.set(ed?.avatar_color || first?.avatar_color || "#10B981");
    avatarGlyph.set(
      ed
        ? encodeBotGlyph(resolveBotLook(ed.avatar_glyph, ed.avatar_color, ed.name))
        : first?.avatar_glyph || "◉",
    );
    original = untracked(snapshot);
  });

  const listed = () => props.catalog().some((c) => matchesEngine(c) && c.model === model());
  const refresh = async () => {
    if (refreshing()) return;
    const id = session;
    refreshing.set(true);
    refreshError.set(false);
    try {
      await props.onRefreshCatalog();
      const first = props.catalog()[0];
      if (id === session && !props.editing() && !model() && !listed() && first) select(first);
    } catch {
      if (id === session) refreshError.set(true);
    } finally {
      if (id === session) refreshing.set(false);
    }
  };

  const canSave = () => !!name().trim() && !submission.pending() && (!!props.editing() || listed());
  const save = () => {
    if (!canSave()) return;
    const trimmed = name().trim();
    const look = resolveBotLook(avatarGlyph(), avatarColor(), trimmed);
    void submission.run(() =>
      props.onSubmit(
        {
          name: trimmed,
          engine: engine(),
          endpoint_id: endpointId(),
          model: model(),
          effort: effort(),
          soul: soul().trim(),
          avatar_color: avatarColor(),
          avatar_glyph: encodeBotGlyph(look),
        },
        props.editing()?.id,
      ),
    );
  };

  const tabs = () => (
    <View
      style={continuousSurface(10)}
      class="flex-row items-center p-0.5 bg-muted border border-border/60"
    >
      {(["basic", "look"] as const).map((key) => (
        <View
          role="button"
          onPress={() => tab.set(key)}
          accessibilityState={{ selected: tab() === key }}
          style={continuousSurface(8)}
          class={`px-3 h-7 items-center justify-center ${
            tab() === key ? "bg-background shadow-sm" : "hover:bg-accent"
          }`}
        >
          <Text
            class={`text-xs font-medium ${tab() === key ? "text-foreground" : "text-muted-foreground"}`}
          >
            {key === "basic" ? tr().profileBasic : tr().agentLook}
          </Text>
        </View>
      ))}
    </View>
  );
  const fields = () => (
    <View class="flex-1 min-h-0 min-w-0">
      {tab() === "look" ? (
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="py-4">
          <BotLookPicker
            seedHint={name}
            color={avatarColor}
            glyph={avatarGlyph}
            onChange={(color, glyph) => {
              lookTouched = true;
              avatarColor.set(color);
              avatarGlyph.set(glyph);
            }}
          />
        </Scroll>
      ) : (
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-4 py-4">
          <View class="gap-1.5">
            <Text class="text-[13px] font-medium text-foreground">
              {props.member ? tr().memberAliasLabel : tr().agentNameLabel}
            </Text>
            <View
              style={continuousSurface(10)}
              class="bg-background px-3 h-9 justify-center border border-border"
            >
              <Input
                value={name()}
                accessibilityLabel={props.member ? tr().memberAliasLabel : tr().agentNameLabel}
                placeholder={tr().agentNamePlaceholder}
                class="text-sm text-foreground"
                onChange={({ value }) => {
                  nameTouched = true;
                  name.set(value);
                }}
              />
            </View>
          </View>

          <View class="gap-1.5">
            <View class="flex-row items-center justify-between">
              <Text class="text-[13px] font-medium text-foreground">{tr().runtimeLabel}</Text>
              <View
                role="button"
                accessibilityLabel={tr().refresh}
                onPress={() => void refresh()}
                class="flex-row items-center h-6 px-1 gap-1 rounded-lg hover:bg-muted active:bg-accent"
              >
                <Icon name="refresh" size={13} tone="muted" />
                <Text class="text-xs text-muted-foreground">{refreshing() ? "…" : tr().refresh}</Text>
              </View>
            </View>
            {refreshError() ? <Text class="text-xs text-destructive">{tr().refreshError}</Text> : null}
            <View class="flex-row flex-wrap gap-1.5">
              {runtimes().map((item) => (
                <Choice
                  label={item.engine_label}
                  on={matchesEngine(item)}
                  detail={item.engine_label}
                  choose={() => {
                    if (!matchesEngine(item)) select(item);
                  }}
                />
              ))}
            </View>
            {!runtimes().length ? (
              <Text class="text-xs text-muted-foreground">{tr().missingRuntime}</Text>
            ) : null}
          </View>

          <View class="gap-2">
            <View class="flex-row gap-2">
              <Text class="text-[13px] font-medium text-foreground">{tr().modelLabel}</Text>
              <Text class="flex-1 text-xs text-muted-foreground line-clamp-1">{model()}</Text>
            </View>
            {props.catalog().length > 6 ? (
              <View
                style={continuousSurface(10)}
                class="flex-row items-center gap-2 bg-muted/70 px-3 h-8 border border-border/60"
              >
                <Icon name="search" size={14} tone="muted" />
                <Input
                  value={query()}
                  placeholder={tr().searchModelPlaceholder}
                  onChange={({ value }) => {
                    query.set(value);
                    more.set(false);
                  }}
                  class="flex-1 text-[13px] text-foreground"
                />
                {query() ? (
                  <View
                    role="button"
                    accessibilityLabel={tr().resetAgentSearch}
                    onPress={() => query.set("")}
                    class="h-6 w-6 items-center justify-center rounded-lg hover:bg-accent"
                  >
                    <Icon name="close" size={13} tone="muted" />
                  </View>
                ) : null}
              </View>
            ) : null}
            <View class="flex-row flex-wrap gap-1.5">
              {shownModels().map((item) => (
                <Choice
                  label={item.name}
                  detail={item.model}
                  on={model() === item.model}
                  choose={() => select(item)}
                />
              ))}
              {models().length > 8 ? (
                <View
                  role="button"
                  onPress={() => more.update((v) => !v)}
                  class="flex-row h-[30px] gap-1 items-center px-2 rounded-lg hover:bg-muted"
                >
                  <Text class="text-xs text-muted-foreground">
                    {more() ? tr().fewerModels : tr().moreModels(models().length)}
                  </Text>
                  <Icon name={more() ? "chevron-up" : "chevron-down"} size={12} tone="muted" />
                </View>
              ) : null}
            </View>
            {!models().length && runtimes().length > 0 ? (
              <Text class="text-xs text-muted-foreground">{tr().noModels}</Text>
            ) : null}
          </View>

          <View class="gap-2">
            <Text class="text-[13px] font-medium text-foreground">{tr().effortLabel}</Text>
            <View class="flex-row flex-wrap gap-1.5">
              {[
                ["", tr().effortDefault],
                ["low", tr().effortLow],
                ["medium", tr().effortMedium],
                ["high", tr().effortHigh],
                ["xhigh", tr().effortXHigh],
              ].map(([id, label]) => (
                <Choice label={label} on={effort() === id} choose={() => effort.set(id)} />
              ))}
            </View>
          </View>

          <View class="gap-1.5">
            <Text class="text-[13px] font-medium text-foreground">{tr().soulLabel}</Text>
            <View style={continuousSurface(10)} class="bg-background px-3 py-2 border border-border">
              <Input
                value={soul()}
                accessibilityLabel={tr().soulLabel}
                placeholder={tr().soulPlaceholder}
                multiline
                onChange={({ value }) => soul.set(value)}
                class="text-[13px] text-foreground min-h-[64px]"
              />
            </View>
          </View>
        </Scroll>
      )}

      {submission.error() ? (
        <Text class="shrink-0 px-5 py-2 text-xs text-destructive line-clamp-3">{submission.error()}</Text>
      ) : null}
      <View class="shrink-0 px-5 py-3.5 border-t border-border/70 flex-row items-center gap-2">
        <View class="flex-1 min-w-0">{props.footer?.()}</View>
        <View
          role="button"
          onPress={submission.close}
          style={continuousSurface(9)}
          class="px-4 h-8 justify-center hover:bg-muted active:bg-accent"
        >
          <Text class="text-[13px] font-medium text-foreground">{tr().cancel}</Text>
        </View>
        <View
          role="button"
          testID="save-profile"
          onPress={save}
          accessibilityState={{ disabled: !canSave() }}
          style={continuousSurface(9)}
          class={`px-4 h-8 justify-center ${canSave() ? "bg-primary active:bg-primary/80" : "bg-muted"}`}
        >
          <Text
            class={`text-[13px] font-medium ${canSave() ? "text-primary-foreground" : "text-muted-foreground"}`}
          >
            {submission.pending() ? "…" : props.editing() ? tr().save : tr().create}
          </Text>
        </View>
      </View>
    </View>
  );
  return {
    title, tabs, fields, avatarColor, avatarGlyph, name, close: submission.close, pending: submission.pending,
    dirty: () => props.open() && snapshot() !== original,
  };
}

// A chat member only changes inside that conversation. Reusable agents are
// edited in the settings panel using the exact same controls and validation.
export function AgentFormDialog(props: AgentFormDialogProps) {
  const editor = createAgentEditor(props);
  return (
    <Dialog
      open={props.open()}
      onCancel={editor.close}
      closeOnBackdropPress={!editor.pending()}
      closeOnEscape={!editor.pending()}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View
        style={continuousSurface(20)}
        class="w-[590px] max-w-full h-[620px] max-h-full bg-card border border-border overflow-hidden shadow-xl"
      >
        <View class="shrink-0 flex-row items-center h-[52px] pl-5 pr-3 gap-2.5 border-b border-border/70">
          <Avatar color={editor.avatarColor} glyph={editor.avatarGlyph} seedHint={editor.name} size={34} animate={false} />
          <View class="flex-1 min-w-0 gap-0.5">
            <Text class="text-[15px] font-semibold text-foreground line-clamp-1">{editor.title()}</Text>
            {props.member ? <Text class="text-xs text-muted-foreground">{tr().memberSettingHint}</Text> : null}
          </View>
          {editor.tabs()}
          <ToolbarAction label={tr().close} icon="close" onPress={editor.close} />
        </View>
        {editor.fields()}
      </View>
    </Dialog>
  );
}
