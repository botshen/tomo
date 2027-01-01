import { computed, effect, keymap, Scroll, signal, Text, View, type ScrollRef } from "nsh";
import { Dialog } from "nsh/base";
import { addressedMembers, mentionedMembers, mentionPrefix, missingMention } from "../collaboration";
import { statusLabel, word } from "../collabText";
import { tr } from "../i18n";
import type { Room } from "../types";
import { ToolbarAction, hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface, floatingGlass, isDarkAppearance } from "../ui/glass";
import { Avatar } from "./Avatar";
import { memberSubtitle } from "./AgentIdentity";
import { engineShortBadge, isDirectApiEngine } from "../workflows";

interface Props {
  room: () => Room | undefined;
  target: () => string;
  draft: () => string;
  onTarget: (id: string) => void;
  compact: () => boolean;
  suffix?: () => string;
}

// An explicit selection applies to this send. Once accepted it becomes the
// conversation's follow-up target. The preview and send share one resolver.
export function Recipients(props: Props) {
  const open = signal(false);
  const members = () => props.room()?.members ?? [];
  const recipients = computed(() => addressedMembers(props.room(), props.target(), props.draft()));
  const mentioned = computed(
    () => recipients().length > 0 && mentionedMembers(members(), props.draft()).length > 0,
  );
  const all = () => recipients().length > 1 && members().length === recipients().length;
  const caption = () =>
    all()
      ? tr().everyone.slice(1)
      : recipients()
          .map((m) => m.alias)
          .join("、");
  const choose = (id: string) => {
    open.set(false);
    props.onTarget(id);
  };
  const label = () => word("recipients") + (props.suffix?.() || "");
  return (
    <View class="flex-1 min-w-0 flex-row gap-1.5 items-center">
      {mentioned() ? (
        <View class="flex-1 min-w-0 flex-row gap-1.5 items-center">
          <Icon name="at" size={12} tone="foreground" />
          <Text class="shrink text-xs font-medium text-foreground line-clamp-1">{caption()}</Text>
          <Text class="text-xs text-muted-foreground">
            {word(recipients().length > 1 ? "groupReplies" : "mentionWins")}
          </Text>
        </View>
      ) : (
        <View
          role="button"
          accessibilityLabel={label()}
          onPress={() => open.set(true)}
          style={continuousSurface(8)}
          class={`shrink max-w-[85%] h-7 flex-row items-center gap-1.5 px-2 active:bg-foreground/10 ${
            props.target() ? "bg-foreground/10" : "bg-foreground/5"
          }`}
        >
          {recipients().length === 1 ? (
            <Avatar
              color={() => recipients()[0]?.avatar_color}
              glyph={() => recipients()[0]?.avatar_glyph}
              seedHint={() => recipients()[0]?.alias}
              size={18}
              animate={false}
            />
          ) : (
            <Icon name="at" size={13} tone="foreground" />
          )}
          <Text class="text-xs font-medium text-foreground shrink line-clamp-1">
            {caption() || word("recipients")}
          </Text>
          {!props.compact() && recipients().length === 1 && engineShortBadge(recipients()[0]?.engine) ? (
            <View
              style={continuousSurface(5)}
              class={`px-1.5 py-0.5 ${isDirectApiEngine(recipients()[0]?.engine) ? "bg-amber-500/12" : "bg-foreground/6"}`}
            >
              <Text
                class={`text-[10px] font-medium ${isDirectApiEngine(recipients()[0]?.engine) ? "text-amber-600" : "text-muted-foreground"}`}
              >
                {engineShortBadge(recipients()[0]?.engine)}
              </Text>
            </View>
          ) : null}
          <Icon name="chevron-down" size={12} tone="muted" />
        </View>
      )}
      {!mentioned() && props.target() ? (
        <View
          role="button"
          accessibilityLabel={word("automatic") + (props.suffix?.() || "")}
          onPress={() => choose("")}
          style={continuousSurface(8)}
          class="h-6 flex-row items-center gap-1 px-1.5 active:bg-foreground/10"
        >
          {!props.compact() ? <Text class="text-xs text-muted-foreground">{word("once")}</Text> : null}
          <Icon name="close" size={11} tone="muted" />
        </View>
      ) : null}
      {open() ? (
        <Dialog
          open
          onCancel={() => open.set(false)}
          backdropTestID="dialog-backdrop"
          backdropClass="bg-black/25"
          style={{ pointerEvents: "box-none" }}
          class="flex-1 w-full h-full items-center justify-center p-4"
        >
          <View
            style={continuousSurface(20)}
            class="w-[390px] max-w-full max-h-[90%] border border-border bg-card overflow-hidden shadow-xl"
          >
            <View class="flex-row h-[52px] pl-5 pr-3 items-center justify-between border-b border-border/70">
              <Text class="text-[15px] font-semibold text-foreground">{word("recipients")}</Text>
              <ToolbarAction label={word("cancel")} icon="close" onPress={() => open.set(false)} />
            </View>
            <Scroll class="shrink overflow-hidden px-3" contentClass="gap-1 py-3">
              <View
                role="button"
                accessibilityLabel={word("automatic")}
                onPress={() => choose("")}
                style={continuousSurface(10)}
                class={`p-2.5 gap-1 active:bg-accent ${!props.target() ? "bg-muted" : "hover:bg-muted/60"}`}
              >
                <View class="flex-row items-center justify-between">
                  <Text class="text-[13px] font-medium text-foreground">{word("automatic")}</Text>
                  {!props.target() ? <Icon name="check" size={14} tone="foreground" /> : null}
                </View>
                <Text class="text-xs text-muted-foreground">{word("automaticHint")}</Text>
              </View>
              <Text class="px-2.5 py-2 text-[11px] font-medium text-muted-foreground">{word("once")}</Text>
              <Each of={members()} key={(m) => m.id}>
                {(m) => {
                  const run = () => props.room()?.active_runs?.find((r) => r.member_id === m().id);
                  return (
                    <View
                      role="button"
                      accessibilityLabel={word("sendChat") + " " + m().alias}
                      tooltip={hint(m().alias + " · " + memberSubtitle(m()))}
                      onPress={() => choose(m().id)}
                      style={continuousSurface(10)}
                      class={`p-2 gap-2.5 flex-row items-center active:bg-accent ${props.target() === m().id ? "bg-muted" : "hover:bg-muted/60"}`}
                    >
                      <Avatar
                        color={() => m().avatar_color}
                        glyph={() => m().avatar_glyph}
                        seedHint={() => m().alias}
                        size={32}
                        animate={false}
                      />
                      <View class="flex-1 min-w-0 gap-0.5">
                        <View class="flex-row items-center gap-1.5">
                          <Text class="shrink text-[13px] font-medium text-foreground line-clamp-1">{m().alias}</Text>
                          {engineShortBadge(m().engine) ? (
                            <View
                              style={continuousSurface(5)}
                              class={`shrink-0 px-1.5 py-0.5 ${isDirectApiEngine(m().engine) ? "bg-amber-500/12" : "bg-foreground/6"}`}
                            >
                              <Text
                                class={`text-[10px] font-medium ${isDirectApiEngine(m().engine) ? "text-amber-600" : "text-muted-foreground"}`}
                              >
                                {engineShortBadge(m().engine)}
                              </Text>
                            </View>
                          ) : null}
                        </View>
                        <Text class="text-xs text-muted-foreground line-clamp-1">
                          {run()?.question || (run() ? statusLabel(run()?.status) : memberSubtitle(m()))}
                        </Text>
                      </View>
                      {m().is_steward ? (
                        <Text class="text-[11px] text-muted-foreground">{tr().steward}</Text>
                      ) : null}
                      {props.target() === m().id ? <Icon name="check" size={14} tone="foreground" /> : null}
                    </View>
                  );
                }}
              </Each>
              <View
                role="button"
                accessibilityLabel={word("sendChat") + " " + tr().everyone}
                onPress={() => choose("all")}
                style={continuousSurface(10)}
                class={`p-2 gap-2.5 flex-row items-center active:bg-accent ${props.target() === "all" ? "bg-muted" : ""}`}
              >
                <View style={continuousSurface(10)} class="w-8 h-8 items-center justify-center bg-muted">
                  <Icon name="at" size={15} tone="foreground" />
                </View>
                <Text class="flex-1 text-[13px] font-medium text-foreground">{tr().everyone}</Text>
                <Text class="text-xs text-muted-foreground">{word("groupReplies")}</Text>
                {props.target() === "all" ? <Icon name="check" size={14} tone="foreground" /> : null}
              </View>
            </Scroll>
          </View>
        </Dialog>
      ) : null}
    </View>
  );
}

// Each composer owns its caret and its keyboard selection, even when two
// windows edit the same draft. Return goes through native submit so that
// accepting an input-method candidate cannot also send a message.
export function createMentionMenu(props: {
  room: () => Pick<Room, "members"> | undefined;
  target: () => string;
  draft: () => string;
  onPick: (text: string) => void;
}) {
  const focused = signal(false);
  const composing = signal(false);
  const caret = signal<number | undefined>(undefined);
  const selected = signal("");
  const dismissed = signal(false);
  const prefix = computed(() => {
    const text = props.draft();
    if (!focused() || composing() || dismissed() || (caret() !== undefined && caret() !== text.length)) return;
    return mentionPrefix(text);
  });
  const reset = () => {
    selected.set("");
    dismissed.set(false);
    caret.set(undefined);
  };
  const choices = computed(() => {
    const query = prefix();
    const members = props.room()?.members ?? [];
    if (query == null || members.length < 2) return [];
    const used = mentionedMembers(members, props.draft().slice(0, -query.length - 1));
    const lower = query.toLowerCase();
    const items = members.filter((m) => !used.includes(m) && m.alias.toLowerCase().includes(lower));
    const rank = (alias: string) => (alias === lower ? 0 : alias.startsWith(lower) ? 1 : 2);
    if (lower) items.sort((a, b) => rank(a.alias.toLowerCase()) - rank(b.alias.toLowerCase()));
    const handles = items.map((m) => ({
      id: m.id,
      alias: m.alias,
      color: m.avatar_color,
      glyph: m.avatar_glyph,
    }));
    if (!used.length && ["all", "所有人"].some((s) => s.startsWith(lower))) {
      const everyone = { id: "all", alias: tr().everyone.slice(1), color: "", glyph: "" };
      if (lower === "all" || lower === "所有人") handles.unshift(everyone);
      else handles.push(everyone);
    }
    return handles;
  });
  const index = computed(() =>
    Math.max(
      0,
      choices().findIndex((m) => m.id === selected()),
    ),
  );
  const move = (delta: number) => {
    const list = choices();
    if (list.length) selected.set(list[(index() + delta + list.length) % list.length].id);
  };
  const insert = (item = choices()[index()]) => {
    const token = prefix();
    if (token == null || !item) return false;
    const text = props.draft().slice(0, props.draft().length - token.length) + item.alias + " ";
    reset();
    props.onPick(text);
    return true;
  };
  const unknown = computed(
    () =>
      focused() && !composing() && !dismissed() && missingMention(props.room(), props.target(), props.draft()),
  );
  return {
    choices,
    index,
    insert,
    move,
    reset,
    unknown,
    focus: () => {
      reset();
      focused.set(true);
    },
    blur: () => {
      focused.set(false);
      composing.set(false);
    },
    composition: (e: { composing: boolean }) => composing.set(e.composing),
    selection: (e: { start: number; end: number }) => caret.set(e.start === e.end ? e.end : -1),
    dismiss: () => dismissed.set(true),
    submit: () => composing() || insert(),
  };
}

export function MentionSuggestions(props: { menu: ReturnType<typeof createMentionMenu> }) {
  const { choices, index, move, insert, dismiss, unknown } = props.menu;
  const open = computed(() => choices().length > 0);
  let list: ScrollRef | null = null;
  effect(() => {
    if (!open()) return;
    return keymap.bind(
      { up: () => move(-1), down: () => move(1), tab: () => insert(), escape: dismiss },
      { forFocus: true, when: "always" },
    );
  });
  effect(() => {
    const active = index();
    if (open()) list?.scrollTo({ y: Math.max(0, active - 2) * 40, animated: false });
  });
  return (
    <>
      {choices().length ? (
        <View style={floatingGlass(14, isDarkAppearance(), "menu")} class="p-1">
          <Scroll
            ref={(el) => {
              list = el;
            }}
            class="max-h-[168px] overflow-hidden"
          >
            <Each of={choices()} key={(item) => item.id}>
              {(item, i) => (
                <View
                  role="button"
                  focusable={false}
                  accessibilityLabel={"@" + item().alias}
                  accessibilityState={{ selected: i() === index() }}
                  onPress={() => insert(item())}
                  style={continuousSurface(10)}
                  class={`h-10 flex-row items-center gap-2.5 px-2.5 active:bg-foreground/10 ${i() === index() ? "bg-foreground/10" : "hover:bg-foreground/5"}`}
                >
                  {item().id === "all" ? (
                    <View class="w-6 h-6 items-center justify-center">
                      <Icon name="at" size={14} tone="muted" />
                    </View>
                  ) : (
                    <Avatar
                      color={() => item().color}
                      glyph={() => item().glyph}
                      seedHint={() => item().alias}
                      size={24}
                      animate={false}
                    />
                  )}
                  <Text class="flex-1 text-[13px] font-medium text-foreground line-clamp-1">
                    {item().id === "all" ? tr().everyone : item().alias}
                  </Text>
                  {item().id === "all" ? (
                    <Text class="text-xs text-muted-foreground">{word("groupReplies")}</Text>
                  ) : null}
                  {i() === index() ? <Text class="text-sm text-muted-foreground">↵</Text> : null}
                </View>
              )}
            </Each>
          </Scroll>
        </View>
      ) : unknown() ? (
        <Text class="text-xs text-muted-foreground px-2">{word("unknownMention")}</Text>
      ) : null}
    </>
  );
}
