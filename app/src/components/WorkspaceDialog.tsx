import { computed, effect, List, signal, Text, untracked, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { listDirs, pickDirectory, type ListDirsResult } from "../api";
import { word } from "../collabText";
import { local, tr } from "../i18n";
import type { Room } from "../types";
import { ToolbarAction, hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";

interface WorkspaceDialogProps {
  open: () => boolean;
  room: () => Room | undefined;
  connected: () => boolean;
  onClose: () => void;
  onSave: (id: string, dir: string) => Promise<void>;
}

export function WorkspaceDialog(props: WorkspaceDialogProps) {
  const dir = signal("");
  const listing = signal<ListDirsResult>();
  const filter = signal("");
  const loading = signal(false);
  const unreadable = signal(false);
  const picking = signal(false);
  const saving = signal(false);
  const errorMsg = signal("");
  const roomId = computed(() => (props.open() ? props.room()?.id : undefined));
  const busy = () => saving() || picking() || !props.connected();
  const close = () => {
    if (!saving()) props.onClose();
  };
  let session = 0;
  let request = 0;

  // A slower response from the previous folder must never replace the
  // current location or a path the user has since typed into the input.
  const browse = async (path: string, select = true) => {
    if (!props.connected() || saving()) return;
    const id = ++request;
    if (select) dir.set(path);
    errorMsg.set("");
    filter.set("");
    loading.set(true);
    unreadable.set(false);
    try {
      const next = await listDirs(path);
      if (id !== request) return;
      listing.set(next);
      if (select && path && dir() === path) dir.set(next.path);
    } catch {
      if (id === request) unreadable.set(true);
    } finally {
      if (id === request) loading.set(false);
    }
  };

  // Subscribe to identity only. Room snapshots, including streamed replies,
  // should not reinitialize the controls or re-read a directory.
  effect(() => {
    const id = roomId();
    ++session;
    ++request;
    picking.set(false);
    saving.set(false);
    loading.set(false);
    listing.set(undefined);
    filter.set("");
    unreadable.set(false);
    errorMsg.set("");
    if (id) dir.set(untracked(() => props.room()?.work_dir ?? ""));
  });
  effect(() => {
    if (roomId() && props.connected()) untracked(() => void browse(dir(), false));
  });

  const openFinder = async () => {
    if (busy()) return;
    const id = session;
    picking.set(true);
    errorMsg.set("");
    try {
      const res = await pickDirectory();
      if (id === session && !res.cancelled && res.path) void browse(res.path);
    } catch (err) {
      if (id === session) errorMsg.set(String(err));
    } finally {
      if (id === session) picking.set(false);
    }
  };
  const save = async (path = dir().trim()) => {
    const room = roomId();
    if (!room || busy()) return;
    const id = session;
    saving.set(true);
    errorMsg.set("");
    try {
      await props.onSave(room, path);
      if (id === session) props.onClose();
    } catch {
      if (id === session) errorMsg.set(tr().workspaceError);
    } finally {
      if (id === session) saving.set(false);
    }
  };
  const visible = computed(() => {
    const q = filter().trim().toLowerCase();
    const items = listing()?.dirs ?? [];
    return q ? items.filter((item) => item.name.toLowerCase().includes(q)) : items;
  });
  const status = () => {
    if (!props.connected()) return word("reconnect");
    if (loading()) return local("正在读取文件夹…", "Loading folders…");
    if (unreadable())
      return local("无法打开此目录，请检查路径和读取权限。", "Check the path and access to this folder.");
    if (visible().length) return "";
    return filter().trim()
      ? local("没有匹配的文件夹", "No matching folders")
      : local("此目录没有子文件夹", "No subfolders here");
  };

  return (
    <Dialog
      open={props.open()}
      onCancel={close}
      closeOnBackdropPress={!saving()}
      closeOnEscape={!saving()}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View
        style={continuousSurface(20)}
        class="w-[560px] max-w-full h-[534px] max-h-full bg-card border border-border overflow-hidden shadow-xl"
      >
        <View class="shrink-0 flex-row items-center gap-2 h-[52px] px-5">
          <Icon name="folder" size={17} />
          <Text class="flex-1 text-[15px] font-semibold text-foreground">
            {local("选择工作目录", "Choose workspace")}
          </Text>
          <Text class="shrink max-w-[260px] text-xs text-muted-foreground line-clamp-1">
            {props.room()?.title}
          </Text>
        </View>
        <View class="shrink-0 px-5 pb-3 gap-3">
          <View class="flex-row items-center gap-2">
            <View
              style={continuousSurface(10)}
              class="flex-1 bg-muted/55 px-3 h-9 justify-center border border-border focus-within:border-foreground/35"
            >
              <Input
                testID="workspace-path"
                accessibilityLabel={local("目录路径", "Folder path")}
                value={dir()}
                placeholder={local("输入路径，按回车浏览…", "Enter a path and press Return…")}
                onChange={({ value }) => {
                  dir.set(value);
                  errorMsg.set("");
                }}
                onSubmit={() => void browse(dir().trim())}
                submitBehavior="submit"
                class="text-[13px] text-foreground"
              />
            </View>
            <View
              role="button"
              accessibilityLabel={local("系统访达选择", "Browse Finder")}
              accessibilityState={{ disabled: busy() }}
              onPress={() => void openFinder()}
              style={continuousSurface(10)}
              class="px-3.5 h-9 bg-muted hover:bg-accent active:bg-foreground/10 items-center justify-center"
            >
              <Text class="text-[13px] font-medium text-foreground">
                {picking() ? local("打开中…", "Opening…") : local("访达选择…", "Finder…")}
              </Text>
            </View>
          </View>
          {listing()?.shortcuts?.length ? (
            <View class="flex-row flex-wrap items-center gap-1">
              {(listing()?.shortcuts ?? []).map((sc) => (
                <View
                  role="button"
                  accessibilityLabel={sc.name}
                  onPress={() => void browse(sc.path)}
                  style={continuousSurface(8)}
                  class={`px-2.5 h-7 justify-center ${
                    listing()?.path === sc.path ? "bg-accent" : "hover:bg-muted active:bg-accent"
                  }`}
                >
                  <Text class="text-xs font-medium text-foreground">{sc.name}</Text>
                </View>
              ))}
            </View>
          ) : null}
        </View>
        <View class="shrink-0 flex-row items-center gap-2 pl-3 pr-5 h-[46px] border-t border-b border-border/70">
          {listing()?.parent ? (
            <ToolbarAction
              label={local("上一级", "Parent folder")}
              icon="arrow-up"
              onPress={() => void browse(listing()!.parent)}
            />
          ) : null}
          <Text
            tooltip={hint(listing()?.path || dir())}
            class="flex-1 min-w-0 text-xs text-muted-foreground line-clamp-1"
          >
            {listing()?.path || dir()}
          </Text>
          <View
            style={continuousSurface(8)}
            class="shrink w-[180px] h-7 bg-muted/70 px-2 flex-row gap-1.5 items-center"
          >
            <Icon name="search" size={13} tone="muted" />
            <Input
              testID="workspace-filter"
              value={filter()}
              placeholder={local("筛选文件夹…", "Filter folders…")}
              onChange={({ value }) => filter.set(value)}
              class="flex-1 text-xs text-foreground"
            />
            {filter() ? (
              <View
                role="button"
                accessibilityLabel={tr().resetAgentSearch}
                class="w-5 h-6 items-center justify-center"
                onPress={() => filter.set("")}
              >
                <Icon name="close" size={12} tone="muted" />
              </View>
            ) : null}
          </View>
        </View>
        {status() ? (
          <View class="flex-1 px-5 items-center justify-center gap-2.5">
            <Icon name={filter().trim() ? "search" : "folder"} size={23} tone="muted" />
            <Text class={`text-[13px] ${unreadable() ? "text-destructive" : "text-muted-foreground"}`}>
              {status()}
            </Text>
          </View>
        ) : (
          <List
            each={visible()}
            keyExtractor={(item) => item.path}
            estimatedItemSize={38}
            class="flex-1 overflow-hidden"
            contentStyle={{ paddingHorizontal: 10, paddingVertical: 8 }}
          >
            {(item) => (
              <View
                role="button"
                accessibilityLabel={item().name}
                onPress={() => void browse(item().path)}
                style={continuousSurface(9)}
                class="px-3 h-[38px] flex-row items-center gap-2.5 hover:bg-muted active:bg-accent"
              >
                <Icon name="folder" size={15} tone={item().is_git ? "foreground" : "muted"} />
                <Text class="shrink text-[13px] text-foreground line-clamp-1">{item().name}</Text>
                {item().is_git ? <Text class="text-[11px] font-mono text-muted-foreground">Git</Text> : null}
                <View class="flex-1" />
                <Icon name="chevron-right" size={13} tone="muted" />
              </View>
            )}
          </List>
        )}
        <View class="shrink-0 px-5 py-3 border-t border-border/70 gap-2">
          {errorMsg() ? <Text class="text-xs text-destructive">{errorMsg()}</Text> : null}
          <View class="flex-row items-center gap-2">
            {props.room()?.work_dir ? (
              <View
                role="button"
                accessibilityState={{ disabled: busy() }}
                onPress={() => void save("")}
                style={continuousSurface(9)}
                class="px-2.5 h-8 justify-center hover:bg-muted active:bg-accent"
              >
                <Text class="text-[13px] text-muted-foreground">
                  {local("移除工作目录", "Remove workspace")}
                </Text>
              </View>
            ) : null}
            <View class="flex-1" />
            <View
              role="button"
              onPress={close}
              style={continuousSurface(9)}
              class="px-4 h-8 bg-muted hover:bg-accent active:bg-foreground/10 justify-center"
            >
              <Text class="text-[13px] text-foreground">{tr().cancel}</Text>
            </View>
            <View
              role="button"
              accessibilityLabel={tr().save}
              accessibilityState={{ disabled: busy() }}
              onPress={() => void save()}
              style={continuousSurface(9)}
              class={`px-4 h-8 justify-center bg-primary active:bg-primary/90 ${busy() ? "opacity-60" : ""}`}
            >
              <Text class="text-[13px] font-medium text-primary-foreground">{saving() ? "…" : tr().save}</Text>
            </View>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
