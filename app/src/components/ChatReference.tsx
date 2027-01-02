import { Clipboard, computed, signal, Scroll, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { local } from "../i18n";
import { resultStatus } from "../activity";
import { hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { plainPreview, roomLabel, shortTitle, descendants } from "../collaboration";
import { statusDotClass, word } from "../collabText";
import { quoteOutput } from "../terminal";
import type { Message, Room } from "../types";

export interface ChatActions {
  focusDraft: () => string;
  sourceName?: (id: string) => string;
  cite: (message: Message) => void;
  source: (message: Message) => void;
}

export function referenceTarget(msg: Message) {
  return {
    room: msg.source_room_id ?? "",
    message: msg.in_reply_to || msg.reply_message_id || msg.source_message_id || "",
    label: msg.in_reply_to
      ? word("viewQuestion")
      : msg.reply_message_id
        ? word("viewAnswer")
        : word("source"),
  };
}

export function canCite(m: Message) {
  return (
    (m.author_kind === "bot" || m.author_kind === "relay") &&
    m.status === "done" &&
    !m.error &&
    m.delivery !== "queued" &&
    m.delivery !== "cancelled" &&
    !!m.content.trim()
  );
}

// An editable quote may also go to a directly linked chat. Merely showing
// two rooms side by side does not link them or include a link's neighbors.
export function draftRooms(rooms: Room[], source: string, shown: string[]) {
  const byId = new Map(rooms.map((r) => [r.id, r]));
  const path: string[] = [];
  let item = byId.get(source);
  while (item) {
    if (path.includes(item.id)) return [];
    path.push(item.id);
    if (!item.parent_id) break;
    item = byId.get(item.parent_id);
  }
  if (!item) return [];
  const group = new Map([item, ...descendants(rooms, item.id)].map((r) => [r.id, r]));
  for (const id of byId.get(source)?.linked_room_ids ?? []) {
    const linked = byId.get(id);
    if (linked?.linked_room_ids?.includes(source)) group.set(id, linked);
  }
  const ordered = new Set([...path.slice(1), ...shown, source, ...group.keys()]);
  return [...ordered].flatMap((id) => (group.has(id) ? [group.get(id)!] : []));
}

export function CopyButton(props: { text: () => string }) {
  const copied = signal(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const copy = async () => {
    const body = props.text().trim();
    if (!body) return;
    try {
      const res = await Clipboard.writeText(body);
      if (res === "failed") return;
      copied.set(true);
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => copied.set(false), 1600);
    } catch {
      // Ignore clipboard unavailability in headless tests.
    }
  };
  return (
    <>
      {props.text().trim() ? (
        <View
          role="button"
          accessibilityLabel={local("复制消息", "Copy message")}
          tooltip={hint(copied() ? local("已复制", "Copied") : local("复制消息", "Copy message"))}
          onPress={() => void copy()}
          class="flex-row items-center gap-1 px-1.5 py-1 -ml-1.5 rounded-md hover:bg-muted active:bg-accent"
        >
          <Icon name={copied() ? "check" : "copy"} size={13} tone={copied() ? "emerald" : "muted"} />
          {copied() ? (
            <Text class="text-xs font-medium text-emerald-600">{local("已复制", "Copied")}</Text>
          ) : null}
        </View>
      ) : null}
    </>
  );
}

export function CitationButton(props: { message: () => Message; actions: ChatActions }) {
  const label = () => word("cite") + " · " + shortTitle(plainPreview(props.message().content), 16);
  return (
    <>
      {canCite(props.message()) ? (
        <View
          role="button"
          accessibilityLabel={label()}
          class="flex-row gap-1 items-center pr-1.5 py-1 rounded-md hover:bg-muted active:bg-accent"
          onPress={() => props.actions.cite(props.message())}
        >
          <Icon name="quote" size={13} tone="muted" />
          <Text class="text-xs text-muted-foreground">{word("cite")}</Text>
        </View>
      ) : null}
    </>
  );
}

export function SourceButton(props: { message: () => Message; actions: ChatActions }) {
  const target = () => referenceTarget(props.message());
  return target().room ? (
    <View
      role="button"
      accessibilityLabel={target().label + " · " + props.message().author_name}
      tooltip={hint(props.actions.sourceName?.(target().room) || target().label)}
      onPress={() => props.actions.source(props.message())}
      class="px-1 py-1 rounded-md flex-row items-center gap-1 hover:bg-muted active:bg-accent"
    >
      <Text class="text-xs text-muted-foreground">{target().label}</Text>
      <Icon name="external" size={12} tone="muted" />
    </View>
  ) : null;
}

export function ChatReference(props: {
  message: Message;
  rooms: Room[];
  shown: string[];
  close: () => void;
  fork?: (message: Message) => void;
  add: (room: string, quote: string) => void;
}) {
  const msg = props.message;
  const list = draftRooms(props.rooms, msg.room_id, props.shown);
  const source = roomLabel(
    list.find((r) => r.id === msg.source_room_id) ?? list.find((r) => r.id === msg.room_id),
    props.rooms,
  );
  const caption = source + " · " + msg.author_name;
  const draftText = signal(msg.content);
  const selected = signal(list[0]?.id ?? "");
  const query = signal("");
  const issue = signal("");
  const title = (r: Room) => roomLabel(r, props.rooms);
  const targets = computed(() =>
    list.filter((r) =>
      (title(r) + " " + r.members.map((m) => m.alias).join(" "))
        .toLowerCase()
        .includes(query().trim().toLowerCase()),
    ),
  );
  const ready = () => !!draftText().trim() && !!selected() && targets().some((r) => r.id === selected());
  const submit = () => {
    if (!ready()) return;
    try {
      props.add(selected(), quoteOutput(caption, draftText()));
      props.close();
    } catch (e) {
      issue.set(String(e));
    }
  };
  return (
    <Dialog
      open
      onCancel={props.close}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/35"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-4"
    >
      <View style={continuousSurface(20)} class="w-[590px] max-w-full h-[520px] max-h-full overflow-hidden bg-card border border-border shadow-xl">
        <View class="shrink-0 flex-row items-center px-5 h-[52px] border-b border-border/70 gap-3">
          <Text class="text-[15px] text-foreground font-semibold">{word("citeChat")}</Text>
          <Text class="flex-1 min-w-0 text-xs text-muted-foreground line-clamp-1">{caption}</Text>
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={props.close}
            style={continuousSurface(8)}
            class="items-center justify-center w-7 h-7 active:bg-muted"
          >
            <Icon name="close" size={14} tone="muted" />
          </View>
        </View>
        <View class="flex-1 min-h-0 mx-5 mt-4 p-3 bg-muted/40 border border-border rounded-xl">
          <Input
            multiline
            accessibilityLabel={word("excerptEdit")}
            value={draftText()}
            onChange={({ value }) => {
              draftText.set(value);
              issue.set("");
            }}
            class="flex-1 text-sm text-foreground"
          />
        </View>
        <View class="flex-row gap-3 items-center px-5 py-3">
          <Text class="text-sm font-semibold text-foreground">{word("citeDestination")}</Text>
          {list.length > 5 ? (
            <Input
              accessibilityLabel={word("citeFind")}
              placeholder={word("citeFind")}
              value={query()}
              onChange={({ value }) => query.set(value)}
              class="flex-1 min-w-0 h-8 px-3 bg-muted/70 rounded-lg text-xs text-foreground"
            />
          ) : null}
        </View>
        <Scroll class="flex-1 min-h-0 px-5" contentClass="gap-1 pb-2">
          {targets().map((r) => (
            <View
              role="button"
              accessibilityLabel={word("citeDestination") + " · " + title(r)}
              onPress={() => {
                selected.set(r.id);
                issue.set("");
              }}
              class={`flex-row items-center h-9 px-3 gap-2.5 rounded-lg border ${selected() === r.id ? "bg-accent border-primary/35" : "active:bg-muted border-transparent"}`}
            >
              <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(resultStatus(r))}`} />
              <Text class="flex-1 text-sm text-foreground line-clamp-1">{title(r)}</Text>
              {r.id === msg.room_id ? (
                <Text class="text-xs text-muted-foreground">{word("citeHere")}</Text>
              ) : null}
              <Text class="text-xs text-muted-foreground line-clamp-1">
                {r.parent_id ? r.members[0]?.alias : word("mainChat")}
              </Text>
              {selected() === r.id ? <Icon name="check" size={14} tone="foreground" /> : <View class="w-3.5" />}
            </View>
          ))}
          {!targets().length ? (
            <Text class="text-xs text-muted-foreground">{word("unavailable")}</Text>
          ) : null}
        </Scroll>
        <View class="flex-row shrink-0 items-center px-5 py-3 gap-3 border-t border-border">
          <Text class={`flex-1 text-xs ${issue() ? "text-destructive" : "text-muted-foreground"}`}>
            {issue() || word("citeHint")}
          </Text>
          {props.fork ? (
            <View role="button" accessibilityLabel={word("fork")}
              onPress={() => { props.close(); props.fork?.(msg); }}
              class="h-9 px-3 rounded-lg justify-center bg-muted active:bg-accent">
              <Text class="text-sm font-medium text-foreground">{word("fork")}</Text>
            </View>
          ) : null}
          <View
            role="button"
            accessibilityLabel={word("excerptAdd")}
            onPress={submit}
            class={`h-9 px-4 items-center justify-center rounded-lg bg-primary ${ready() ? "" : "opacity-40"}`}
          >
            <Text class="text-sm font-medium text-primary-foreground">{word("excerptAdd")}</Text>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
