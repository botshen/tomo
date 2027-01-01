import { computed, effect, Image, keymap, Scroll, signal, Text, View, type ScrollRef } from "nsh";
import { Dialog } from "nsh/base";
import { FileDialog } from "nsh/desktop";
import { writeFile } from "fs/promises";
import type { Message } from "../types";
import { attachmentBlob } from "../api";
import { fileSize, isPicture, type AttachmentDrafts, type PreviewFile } from "../attachments";
import { local } from "../i18n";
import { hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";

export function createFileViewer() {
  const showing = signal<{ files: PreviewFile[], index: number } | null>(null);
  const current = computed(() => {
    const v = showing();
    return v?.files[v.index];
  });
  const open = (files: PreviewFile[], id: string) => {
    const index = files.findIndex(f => f.id === id);
    if (index >= 0) showing.set({ files, index });
  };
  const move = (offset: number) => {
    const v = showing();
    if (v) showing.set({ ...v, index: (v.index + v.files.length + offset) % v.files.length });
  };
  return { showing, current, open, move, close: () => showing.set(null) };
}

type Viewer = ReturnType<typeof createFileViewer>;
const unavailable = () => local("附件无法打开，请重新粘贴原文件", "Attachment unavailable. Paste the original again.");
const previewLabel = (f: PreviewFile) => (isPicture(f) ? local("放大图片 ", "Enlarge image ") : local("预览附件 ", "Preview file ")) + f.name;

// Only mounted thumbnails hold a URL. In the transcript they use the small
// preview endpoint. The original is fetched just when the viewer opens.
function useFile(file: () => PreviewFile | undefined, thumbnail: boolean) {
  const url = signal("");
  const error = signal("");
  const data = signal<Blob | null>(null);
  const excerpt = signal("");
  effect(() => {
    const f = file();
    url.set("");
    error.set("");
    data.set(null);
    excerpt.set("");
    if (!f || (thumbnail && !isPicture(f))) return;
    const ctrl = new AbortController();
    let src = "";
    const load = async () => {
      try {
        const blob = f.file ?? await attachmentBlob(f.room!, f.message!, f.id, thumbnail, ctrl.signal);
        if (ctrl.signal.aborted) return;
        if (!thumbnail) data.set(blob);
        if (isPicture(f)) {
          src = URL.createObjectURL(blob);
          url.set(src);
        } else if (/^text\/|^application\/(json|xml)/.test(f.type)) {
          const text = await blob.slice(0, 65536).text();
          if (!ctrl.signal.aborted) excerpt.set(text + (blob.size > 65536 ? "\n…" : ""));
        }
      } catch {
        if (!ctrl.signal.aborted) error.set(unavailable());
      }
    };
    void load();
    return () => {
      ctrl.abort();
      if (src) URL.revokeObjectURL(src);
    };
  });
  return { data, url, error, excerpt };
}

function FileBadge(props: { file: () => PreviewFile }) {
  const ext = () => props.file().name.match(/\.([a-z0-9]{1,5})$/i)?.[1].toUpperCase() ?? "FILE";
  return (
    <View class="shrink-0 items-center justify-center bg-sky-500/10 w-10 h-10" style={continuousSurface(10)}>
      <Text class="text-[10px] font-semibold text-sky-600">{ext()}</Text>
    </View>
  );
}

function Thumbnail(props: { file: () => PreviewFile, open: () => void, remove?: () => void, single?: boolean, mixed?: boolean }) {
  const f = props.file;
  const img = useFile(f, true);
  const draft = !!props.remove;
  const large = () => !draft && !!props.single;
  // Drafts do not necessarily have pixel dimensions yet. Keep the whole
  // screenshot legible (especially its edges) without decoding it twice.
  const pictureSize = () => {
    if (draft) return { width: 82, height: 56 };
    const item = f();
    const ratio = item.width && item.height ? item.width / item.height : 1;
    if (large()) return { width: 192, height: Math.max(84, Math.min(214, Math.round(192 / ratio))) };
    const height = props.mixed ? 56 : 88;
    return { width: Math.max(56, Math.min(152, Math.round(height * ratio))), height };
  };
  return (
    <View class={draft ? "relative pt-1.5 pr-1.5 shrink-0" : "shrink-0"}>
      <View role="button" accessibilityLabel={previewLabel(f())} onPress={props.open}
        class="bg-muted/65 overflow-hidden border border-border/65 active:bg-accent"
        style={continuousSurface(draft ? 11 : 14)}>
        {isPicture(f()) && !img.error() ? (
          <View class="items-center justify-center" style={pictureSize()}>
            {img.url() ? (
              <Image src={img.url()} class="w-full h-full" style={{ objectFit: "contain" }}
                fadeDuration={100} onError={() => img.error.set(unavailable())} />
            ) : <Text class="text-xs text-muted-foreground">…</Text>}
          </View>
        ) : (
          <View class="flex-row items-center gap-2 px-2 h-14" style={{ width: draft ? 165 : 188 }}>
            <FileBadge file={f} />
            <View class="flex-1 min-w-0 gap-0.5">
              <Text class="text-[13px] text-foreground font-medium line-clamp-1">{f().name}</Text>
              <Text class="text-[11px] text-muted-foreground">{fileSize(f().size)}</Text>
            </View>
          </View>
        )}
      </View>
      {props.remove ? (
        <View role="button" accessibilityLabel={local("移除附件 ", "Remove attachment ") + f().name}
          onPress={props.remove} class="absolute top-0 right-0 w-5 h-5 items-center justify-center rounded-full bg-background border border-border shadow-sm active:bg-accent">
          <Icon name="close" size={11} tone="foreground" strokeWidth={2} />
        </View>
      ) : null}
    </View>
  );
}

export function AttachButton(props: { id: () => string, drafts: AttachmentDrafts, focus: () => void }) {
  return (
    <View role="button" accessibilityLabel={local("添加图片或文件", "Add images or files")}
      tooltip={hint(local("添加图片或文件", "Add images or files"))}
      class="shrink-0 w-8 h-8 items-center justify-center rounded-full hover:bg-foreground/5 active:bg-foreground/10"
      onPress={() => {
        const id = props.id();
        void props.drafts.pick(id).then(() => { if (id === props.id()) props.focus(); });
      }}>
      <Icon name="paperclip" size={18} tone="muted" />
    </View>
  );
}

export function DraftAttachments(props: { id: () => string, drafts: AttachmentDrafts, viewer: Viewer }) {
  const batch = () => props.drafts.read(props.id());
  return (
    <>
      {batch().files.length || batch().loading ? (
        <Scroll horizontal class="h-[68px] shrink-0 overflow-hidden" contentClass="flex-row gap-1.5 items-center pr-1">
          <Each of={batch().files} key={f => f.id}>
            {f => (
              <Thumbnail file={f} open={() => props.viewer.open(batch().files, f().id)}
                remove={() => props.drafts.remove(props.id(), f().id)} />
            )}
          </Each>
          {batch().loading ? <Text class="text-xs text-muted-foreground">{local("正在读取文件…", "Reading files…")}</Text> : null}
        </Scroll>
      ) : null}
      {batch().error ? (
        <View class="flex-row gap-2 items-center">
          <Text class="flex-1 text-xs text-destructive">{batch().error}</Text>
          <View role="button" accessibilityLabel={local("关闭附件提示", "Dismiss file warning")}
            onPress={() => props.drafts.clearError(props.id())} class="items-center justify-center h-6 w-6">
            <Icon name="close" size={12} />
          </View>
        </View>
      ) : null}
    </>
  );
}

export function MessageAttachments(props: { message: () => Message, viewer: Viewer }) {
  const files = computed(() => (props.message().attachments ?? []).map(f => ({
    ...f, room: props.message().room_id, message: props.message().id,
  })));
  return (
    <>
      {files().length ? (
        <View class="max-w-full flex-row flex-wrap justify-end gap-1.5">
          <Each of={files()} key={f => f.id}>
            {f => <Thumbnail file={f} single={files().length === 1} mixed={files().some(item => !isPicture(item))}
              open={() => props.viewer.open(files(), f().id)} />}
          </Each>
        </View>
      ) : null}
    </>
  );
}

export function AttachmentViewer(props: { viewer: Viewer }) {
  const viewer = props.viewer;
  const f = viewer.current;
  const { data, url, error, excerpt } = useFile(f, false);
  const area = signal({ width: 0, height: 0 });
  const save = async () => {
    const blob = data();
    const item = f();
    if (!blob || !item) return;
    try {
      const path = await FileDialog.saveFile({ fileName: item.name });
      if (path) await writeFile(path, await blob.bytes());
    } catch {
      if (item === f()) error.set(local("文件未保存，请重新选择位置", "Couldn’t save the file. Choose another location."));
    }
  };
  let scroll: ScrollRef | null = null;
  let zoom = 1;
  effect(() => {
    if ((viewer.showing()?.files.length ?? 0) < 2) return;
    return keymap.bind({left: () => viewer.move(-1), right: () => viewer.move(1)}, {overFocused:true});
  });
  return (
    <>
      {f() ? (
        <Dialog open onCancel={viewer.close} backdropClass="bg-black/60" backdropTestID="attachment-backdrop"
          style={{ pointerEvents: "box-none" }} class="flex-1 w-full h-full items-center justify-center p-6">
          <View class="w-[1120px] max-w-full h-[810px] max-h-full bg-card border border-border overflow-hidden shadow-xl"
            style={continuousSurface(20)}>
            <View class="flex-row items-center h-14 gap-3 px-4 border-b border-border/70">
              <Text class="flex-1 min-w-0 text-sm font-semibold text-foreground line-clamp-1">{f()?.name}</Text>
              <Text class="text-xs text-muted-foreground">{fileSize(f()?.size ?? 0)}</Text>
              {(viewer.showing()?.files.length ?? 0) > 1 ? (
                <View class="flex-row items-center gap-1">
                  <View role="button" accessibilityLabel={local("上一个附件", "Previous attachment")}
                    class="w-7 h-7 items-center justify-center" onPress={() => viewer.move(-1)}>
                    <Icon name="chevron-left" size={14} />
                  </View>
                  <Text class="text-xs text-muted-foreground">{(viewer.showing()?.index ?? 0)+1} / {viewer.showing()?.files.length}</Text>
                  <View role="button" accessibilityLabel={local("下一个附件", "Next attachment")}
                    class="w-7 h-7 items-center justify-center" onPress={() => viewer.move(1)}>
                    <Icon name="chevron-right" size={14} />
                  </View>
                </View>
              ) : null}
              {data() && f()?.message ? (
                <View role="button" accessibilityLabel={local("另存附件", "Save attachment as")} onPress={() => void save()}
                  class="p-2 rounded-xl active:bg-muted">
                  <Icon name="arrow-down" size={16} tone="foreground" />
                </View>
              ) : null}
              <View role="button" accessibilityLabel={local("关闭预览", "Close preview")} onPress={viewer.close}
                class="items-center justify-center w-7 h-7 rounded-full bg-muted active:bg-accent">
                <Icon name="close" size={14} tone="foreground" />
              </View>
            </View>
            <View class="flex-1 min-h-0 overflow-hidden" onLayout={({bounds}) => area.set(bounds.size)}>
              {error() ? (
                <View class="flex-1 items-center justify-center"><Text class="text-sm text-destructive">{error()}</Text></View>
              ) : url() ? (
                <Scroll ref={el => { scroll = el; zoom = 1; }} class="flex-1" minimumZoomScale={1} maximumZoomScale={5}
                  onScroll={event => { zoom = event.zoomScale; }}>
                  <View style={{width: area().width, height: area().height}} role="button"
                    accessibilityLabel={local("切换图片缩放", "Toggle image zoom")}
                    onPress={() => scroll?.zoomTo({ scale: zoom > 1.1 ? 1 : 2, animated: true })}>
                    <Image src={url()} class="w-full h-full" style={{objectFit: "contain"}}
                      onError={() => error.set(unavailable())} />
                  </View>
                </Scroll>
              ) : excerpt() ? (
                <Scroll class="flex-1" contentClass="p-6">
                  <View selectable><Text class="font-mono text-[13px] text-foreground">{excerpt()}</Text></View>
                </Scroll>
              ) : (
                <View class="flex-1 items-center justify-center gap-3">
                  <FileBadge file={() => f()!} />
                  <Text class="text-sm text-muted-foreground">{data() ? f()?.name : local("加载中…", "Loading…")}</Text>
                </View>
              )}
            </View>
          </View>
        </Dialog>
      ) : null}
    </>
  );
}
