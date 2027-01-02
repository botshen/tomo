import { Clipboard, computed, effect, keymap, Scroll, signal, Text, View, windowSize } from "nsh";
import { Dialog, DiffView, Input, type DiffViewRef } from "nsh/base";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { readDiffQuote, type AddDiffQuote } from "../diffQuote";
import { quoteOutput } from "../terminal";
import { getChanges, getWorkspaceDiff, setCopyAccess, type DiffReview } from "../api";
import { isBusy } from "../collaboration";
import { word } from "../collabText";
import type { Room } from "../types";

export function CopyAccess(props: { room: () => Room | undefined; onUpdate: (room: Room) => void }) {
  const confirming = signal(false);
  const pending = signal(false);
  const issue = signal("");
  const allowed = () => props.room()?.copy_grant;
  const disabled = () =>
    pending() || !props.room()?.work_dir || isBusy(props.room()) || props.room()?.team_mode === "off";
  const toggle = async () => {
    const room = props.room();
    if (!room || disabled()) return;
    if (!allowed() && !confirming()) {
      confirming.set(true);
      return;
    }
    pending.set(true);
    issue.set("");
    try {
      props.onUpdate(await setCopyAccess(room.id, !allowed()));
      confirming.set(false);
    } catch (err) {
      issue.set(String(err));
    } finally {
      pending.set(false);
    }
  };
  return (
    <View class="bg-background rounded-2xl p-3 border border-border/75 gap-2">
      <View class="flex-row gap-2 items-center">
        <Text class="flex-1 text-sm text-foreground font-semibold">{word("copies")}</Text>
        <View
          role="button"
          accessibilityLabel={
            word("copies") + " " + word(allowed() ? "off" : confirming() ? "confirmEnable" : "enable")
          }
          onPress={() => void toggle()}
          accessibilityState={{ disabled: disabled() }}
          class={`px-2.5 h-7 rounded-lg justify-center ${disabled() ? "opacity-50" : ""} ${allowed() ? "bg-emerald-500/10" : confirming() ? "bg-primary" : "bg-muted"}`}
        >
          <Text
            class={`text-xs font-medium ${!allowed() && confirming() ? "text-primary-foreground" : "text-foreground"}`}
          >
            {pending() ? "…" : word(allowed() ? "off" : confirming() ? "confirmEnable" : "enable")}
          </Text>
        </View>
      </View>
      {allowed() ? (
        <Text class="text-xs text-emerald-600">
          {word("enabled")} · {word("copyHead")} {allowed()?.slice(0, 8)}
        </Text>
      ) : null}
      <Text class="text-xs text-muted-foreground">
        {word(
          !props.room()?.work_dir ? "copySetup" : isBusy(props.room()) ? "waitSettings" : "copyNotice",
        )}
      </Text>
      {issue() ? <Text class="text-xs text-destructive">{issue()}</Text> : null}
      {confirming() && !allowed() ? (
        <View
          role="button"
          onPress={() => {
            confirming.set(false);
            issue.set("");
          }}
          class="py-1 self-start"
        >
          <Text class="text-xs text-muted-foreground">{word("cancel")}</Text>
        </View>
      ) : null}
    </View>
  );
}

export function ChangesButton(props: { room: () => Room | undefined; onQuote: AddDiffQuote }) {
  const open = signal(false);
  const room = props.room;
  return (
    <View>
      <View
        role="button"
        accessibilityLabel={word("changes") + " " + room()?.title}
        onPress={() => {
          if (room()?.copy_ready) open.set(true);
        }}
        accessibilityState={{ disabled: !room()?.copy_ready }}
        class="flex-row items-center gap-1.5 rounded-lg px-2.5 h-7 border bg-accent/50 border-border active:bg-accent"
      >
        <Text class="text-xs font-medium text-foreground">
          {room()?.copy_ready
            ? "± " + word("changes")
            : word(isBusy(room()) ? "copyCreating" : "copyFailed")}
        </Text>
      </View>
      {open() && room() ? (
        <ReviewDialog room={room()!} onQuote={props.onQuote} close={() => open.set(false)} />
      ) : null}
    </View>
  );
}

function splitDiffPath(path: string): { name: string; dir: string } {
  const idx = path.lastIndexOf("/");
  if (idx < 0) return { name: path, dir: "" };
  return { name: path.slice(idx + 1), dir: path.slice(0, idx) };
}

export function ReviewDialog(props: {
  room: Room;
  close: () => void;
  onQuote: AddDiffQuote;
  workspace?: boolean;
  file?: string;
}) {
  const room = props.room;
  const activeFile = signal(props.file ?? "");
  const allFiles = signal<DiffReview["files"]>([]);
  const patchTruncated = signal(false);
  const loading = signal(true);
  const error = signal("");
  const copied = signal("");
  const split = signal(windowSize().width > 980);
  const revision = signal(0);
  let loadedAllRev = -1;
  let view: DiffViewRef | null = null;
  const selected = signal(false);
  const working = signal(false);
  const snippet = signal<{ title: string; text: string } | null>(null);
  const canQuote = () => selected() && !working() && !loading() && !snippet();
  const quote = async () => {
    if (!canQuote() || !view) return;
    const source = view;
    error.set("");
    working.set(true);
    try {
      const draft = await readDiffQuote(source, room.title, room.copy_base ?? "");
      if (source === view) snippet.set(draft);
    } catch (e) {
      error.set(String(e));
    } finally {
      working.set(false);
    }
  };
  keymap.bind("mod+alt+l", () => void quote());
  const review = signal<DiffReview | null>(null);
  const sidebarFiles = computed(() => (allFiles().length > 0 ? allFiles() : (review()?.files ?? [])));
  const showSidebar = computed(() => Boolean(props.workspace) && sidebarFiles().length > 0 && windowSize().width >= 760);
  const displayedFile = computed(() => activeFile() || review()?.patch_file || "");
  const activeIsBinary = computed(() => {
    const current = displayedFile();
    if (!current) return false;
    return sidebarFiles().some((f) => f.path === current && f.binary);
  });
  const stats = computed(() =>
    sidebarFiles().reduce(
      (sum, file) => ({
        added: sum.added + file.added,
        removed: sum.removed + file.removed,
      }),
      { added: 0, removed: 0 },
    ),
  );
  effect(() => {
    const rev = revision();
    const filter = activeFile();
    selected.set(false);
    snippet.set(null);
    const controller = new AbortController();
    loading.set(true);
    error.set("");
    copied.set("");
    if (props.workspace && filter && loadedAllRev !== rev) {
      void getWorkspaceDiff(room.id, undefined, controller.signal, false)
        .then((meta) => {
          if (!controller.signal.aborted) {
            loadedAllRev = rev;
            allFiles.set(meta.files ?? []);
          }
        })
        .catch(() => {});
    }
    const load = props.workspace
      ? getWorkspaceDiff(room.id, filter || undefined, controller.signal)
      : getChanges(room.id, controller.signal);
    void load
      .then((data) => {
        if (!controller.signal.aborted) {
          review.set(data);
          if (!props.workspace || !filter) {
            loadedAllRev = rev;
            allFiles.set(data.files ?? []);
          }
          if (!filter) {
            patchTruncated.set(Boolean(data.patch_truncated));
          }
        }
      })
      .catch((e) => {
        if (!controller.signal.aborted) error.set(String(e));
      })
      .finally(() => {
        if (!controller.signal.aborted) loading.set(false);
      });
    return () => controller.abort();
  });
  const copy = async (which: "patch" | "path") => {
    error.set("");
    const text = which === "patch" ? review()?.patch : room.work_dir;
    if (!text || loading()) return;
    try {
      if ((await Clipboard.writeText(text)) === "failed") throw new Error(word("copyError"));
      copied.set(which);
    } catch (e) {
      error.set(String(e));
    }
  };
  return (
    <Dialog
      open
      onCancel={props.close}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View style={continuousSurface(20)} class="flex-col w-[1160px] h-[780px] max-w-full max-h-full border border-border bg-card overflow-hidden shadow-xl">
        <View class="shrink-0 h-[56px] flex-row items-center gap-3 px-5 border-b border-border/70">
          <View class="flex-1 min-w-0 gap-0.5">
            <Text class="text-[15px] text-foreground font-semibold line-clamp-1">
              {displayedFile() ? splitDiffPath(displayedFile()).name : room.title}
            </Text>
            <Text class="text-xs font-mono text-muted-foreground line-clamp-1">
              {props.workspace
                ? (room.work_dir || room.title) + (review()?.base ? " · " + review()!.base.slice(0, 8) : "")
                : word("copyMode") + " · " + (room.copy_base?.slice(0, 8) ?? "")}
            </Text>
          </View>
          {props.workspace && activeFile() && !showSidebar() ? (
            <View
              role="button"
              onPress={() => activeFile.set("")}
              style={continuousSurface(8)}
              class="px-2.5 h-8 bg-muted justify-center active:bg-accent"
            >
              <Text class="text-xs font-medium text-foreground">{word("allChanges")}</Text>
            </View>
          ) : null}
          <View
            role="button"
            accessibilityLabel={word("diffRefresh")}
            onPress={() => revision.update((n) => n + 1)}
            style={continuousSurface(8)}
            class="px-2.5 h-8 flex-row gap-1.5 items-center justify-center active:bg-muted"
          >
            <Icon name="refresh" size={13} tone="foreground" />
            <Text class="text-xs font-medium text-foreground">{word("diffRefresh")}</Text>
          </View>
          <View
            role="button"
            onPress={() => split.update((v) => !v)}
            style={continuousSurface(8)}
            class="px-3 h-8 bg-muted justify-center active:bg-accent"
          >
            <Text class="text-xs font-medium text-foreground">
              {word(split() ? "unified" : "sideBySide")}
            </Text>
          </View>
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={props.close}
            style={continuousSurface(8)}
            class="w-8 h-8 items-center justify-center active:bg-muted"
          >
            <Icon name="close" size={14} tone="muted" />
          </View>
        </View>
        <View class="shrink-0 px-5 py-2.5 flex-row items-center gap-3 bg-muted/40 border-b border-border/70">
          <Text class="text-xs font-medium text-foreground">
            {word("changedFiles")} · {sidebarFiles().length}
          </Text>
          <Text class="text-xs font-mono font-medium text-emerald-600">+{stats().added}</Text>
          <Text class="text-xs font-mono font-medium text-destructive">−{stats().removed}</Text>
          <Text class="text-xs font-mono text-muted-foreground flex-1 line-clamp-1">
            {displayedFile() || sidebarFiles().map((f) => f.path).join("   ")}
          </Text>
          {review()?.patch && stats().added + stats().removed > 1 ? (
            <View class="flex-row items-center gap-1">
              <View
                role="button"
                accessibilityLabel={word("prevDiff")}
                onPress={() => void view?.previousHunk()}
                style={continuousSurface(6)}
                class="h-7 w-7 bg-background justify-center items-center active:bg-accent"
              >
                <Icon name="arrow-up" size={13} tone="foreground" />
              </View>
              <View
                role="button"
                accessibilityLabel={word("nextDiff")}
                onPress={() => void view?.nextHunk()}
                style={continuousSurface(6)}
                class="h-7 w-7 bg-background justify-center items-center active:bg-accent"
              >
                <Icon name="arrow-down" size={13} tone="foreground" />
              </View>
            </View>
          ) : null}
        </View>
        {error() ? <Text class="shrink-0 text-xs text-destructive px-5 py-2">{error()}</Text> : null}
        <View class="flex-1 min-h-0 flex-row">
          {showSidebar() ? (
            <View class="w-[244px] shrink-0 border-r border-border/70 bg-muted/20 flex-col">
              {!patchTruncated() && sidebarFiles().length > 1 ? (
                <View
                  role="button"
                  onPress={() => activeFile.set("")}
                  class={`px-3 py-2 border-b border-border/60 flex-row items-center gap-2 ${
                    !activeFile() ? "bg-accent/90 border-l-2 border-l-primary" : "active:bg-accent/40"
                  }`}
                >
                  <Text class="flex-1 text-xs font-medium text-foreground">{word("allChanges")}</Text>
                  <Text class="text-[11px] font-mono text-muted-foreground">{sidebarFiles().length}</Text>
                </View>
              ) : null}
              <Scroll class="flex-1 min-h-0">
                <View class="flex-col">
                  {sidebarFiles().map((file) => {
                    const info = splitDiffPath(file.path);
                    const isSelected = displayedFile() === file.path;
                    return (
                      <View
                        role="button"
                        onPress={() => activeFile.set(file.path)}
                        class={`px-3 py-2 border-b border-border/30 gap-0.5 ${
                          isSelected ? "bg-accent/90 border-l-2 border-l-primary" : "active:bg-accent/40"
                        }`}
                      >
                        <View class="flex-row items-center gap-1.5">
                          <Text class={`flex-1 min-w-0 text-xs line-clamp-1 ${isSelected ? "font-semibold text-foreground" : "font-medium text-foreground/90"}`}>
                            {info.name}
                          </Text>
                          {file.binary ? (
                            <Text class="shrink-0 text-[10px] font-mono text-muted-foreground">BIN</Text>
                          ) : (
                            <View class="shrink-0 flex-row items-center gap-1">
                              {file.added > 0 ? (
                                <Text class="text-[10.5px] font-mono text-emerald-600">+{file.added}</Text>
                              ) : null}
                              {file.removed > 0 ? (
                                <Text class="text-[10.5px] font-mono text-destructive">−{file.removed}</Text>
                              ) : null}
                            </View>
                          )}
                        </View>
                        {info.dir ? (
                          <Text class="text-[10px] font-mono text-muted-foreground line-clamp-1">
                            {info.dir}
                          </Text>
                        ) : null}
                      </View>
                    );
                  })}
                </View>
              </Scroll>
            </View>
          ) : null}
          <View class="flex-1 min-w-0 min-h-0 flex-col">
            {review()?.patch_truncated && !loading() ? (
              <View class="shrink-0 px-4 py-1.5 bg-amber-500/10 border-b border-amber-500/20 flex-row items-center gap-2">
                <Text class="text-[11.5px] text-amber-700 flex-1 line-clamp-1">
                  {word("diffTruncatedHint")}
                </Text>
              </View>
            ) : null}
            {loading() || !review()?.patch ? (
              <View class="flex-1 items-center justify-center px-6">
                <Text class="text-sm text-muted-foreground">
                  {loading() ? "…" : error() ? "" : activeIsBinary() ? word("binaryNoPreview") : word("noChanges")}
                </Text>
              </View>
            ) : (
              <DiffView
                ref={(ref) => {
                  view = ref;
                }}
                onLineSelectionChange={({ range }) => {
                  selected.set(range !== null);
                  error.set("");
                }}
                patch={review()?.patch}
                layout={split() ? "split" : "unified"}
                indicators="classic"
                fontSize={13}
                lineHeight={21}
                lineNumbers
                class="flex-1 min-w-0"
              />
            )}
          </View>
        </View>
        {review()?.patch && !loading() ? (
          <View class="shrink-0 px-5 py-2 border-t border-border/70 bg-muted/20 flex-row items-center gap-3">
            <Text class="flex-1 text-xs text-muted-foreground">{word("lineHint")}</Text>
            <View
              role="button"
              accessibilityLabel={word("quoteLines")}
              accessibilityState={{ disabled: !canQuote() }}
              onPress={() => void quote()}
              style={continuousSurface(8)}
              class={`px-3 h-8 flex-row gap-2 items-center ${canQuote() ? "bg-accent border border-border" : "bg-muted opacity-50"}`}
            >
              <Icon name="quote" size={13} tone="foreground" />
              <Text class="text-xs font-medium text-foreground">{word("quoteLines")}</Text>
              <Text class="text-[11px] font-mono text-muted-foreground">{keymap.label("mod+alt+l")}</Text>
            </View>
          </View>
        ) : null}
        {snippet() ? (
          <DiffDraft
            title={snippet()!.title}
            text={snippet()!.text}
            room={room}
            close={() => snippet.set(null)}
            onQuote={(id, quote) => {
              props.onQuote(id, quote);
              props.close();
            }}
          />
        ) : null}
        <View class="shrink-0 px-5 py-3 border-t border-border flex-row items-center gap-3 flex-wrap">
          <View class="flex-1 min-w-0 gap-1">
            <Text class="text-xs text-foreground">
              {word(props.workspace ? "workspaceDiffHint" : "stagedHint")}
            </Text>
            <Text class="text-xs text-muted-foreground line-clamp-1">{room.work_dir}</Text>
          </View>
          <View
            role="button"
            accessibilityLabel={word("path")}
            onPress={() => void copy("path")}
            class="px-3 h-8 bg-muted rounded-lg justify-center"
          >
            <Text class="text-xs font-medium text-foreground">
              {word(copied() === "path" ? "copied" : "path")}
            </Text>
          </View>
          {review()?.patch ? (
            <View
              role="button"
              accessibilityLabel={word("patch")}
              onPress={() => void copy("patch")}
              class="px-3 h-8 bg-primary rounded-lg justify-center"
            >
              <Text class="text-xs font-medium text-primary-foreground">
                {word(copied() === "patch" ? "copied" : "patch")}
              </Text>
            </View>
          ) : null}
        </View>
      </View>
    </Dialog>
  );
}

function DiffDraft(props: {
  title: string;
  text: string;
  room: Room;
  onQuote: AddDiffQuote;
  close: () => void;
}) {
  const content = signal(props.text);
  const issue = signal("");
  const add = (id?: string) => {
    if (!id || !content().trim()) return;
    try {
      props.onQuote(id, quoteOutput(props.title, content()));
    } catch (err) {
      issue.set(String(err));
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
      <View style={continuousSurface(20)} class="w-[634px] max-w-full h-[396px] max-h-full p-5 gap-3 bg-card border border-border shadow-xl">
        <View class="flex-row items-center gap-2">
          <Text class="text-[15px] font-semibold text-foreground flex-1">{word("quoteLines")}</Text>
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={props.close}
            style={continuousSurface(8)}
            class="w-7 h-7 items-center justify-center active:bg-muted"
          >
            <Icon name="close" size={14} tone="muted" />
          </View>
        </View>
        <Text class="text-xs text-foreground font-mono">{props.title}</Text>
        <View class="flex-1 rounded-xl p-3 border border-border bg-muted/30">
          <Input
            multiline
            value={content()}
            onChange={({ value }) => {
              content.set(value);
              issue.set("");
            }}
            accessibilityLabel={word("excerptEdit")}
            class="flex-1 text-sm font-mono text-foreground"
          />
        </View>
        <Text class="text-xs text-muted-foreground">{word("excerptReview")}</Text>
        {issue() ? <Text class="text-xs text-destructive">{issue()}</Text> : null}
        <View class="flex-row items-center gap-2 justify-end flex-wrap">
          <View
            role="button"
            accessibilityLabel={word("quoteToChild")}
            accessibilityState={{ disabled: !content().trim() }}
            onPress={() => add(props.room.id)}
            class="px-3 h-9 rounded-lg justify-center bg-muted"
          >
            <Text class="text-xs font-medium text-foreground">{word("quoteToChild")}</Text>
          </View>
          {props.room.parent_id ? (
            <View
              role="button"
              accessibilityLabel={word("quoteToParent")}
              accessibilityState={{ disabled: !content().trim() }}
              onPress={() => add(props.room.parent_id)}
              class="px-3 h-9 rounded-lg justify-center bg-primary"
            >
              <Text class="text-xs font-medium text-primary-foreground">{word("quoteToParent")}</Text>
            </View>
          ) : null}
        </View>
      </View>
    </Dialog>
  );
}
