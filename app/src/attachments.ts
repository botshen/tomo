import { signal, type InputRef, type PasteEvent } from "nsh";
import { FileDialog } from "nsh/desktop";
import { readFile, stat } from "fs/promises";
import { createHash } from "crypto";
import { local } from "./i18n";
import type { Attachment } from "./types";

export const maxFile = 16 * 1024 * 1024;
const maxTotal = 2 * maxFile;
const maxCount = 8;
const limit = () => local("最多 8 个附件，单个 16 MB，合计 32 MB", "Up to 8 files, 16 MB each and 32 MB total");
const unreadable = () => local("无法读取文件，请用回形针重新选择", "Couldn’t read this file. Select it with the paperclip.");

export interface DraftFile extends Attachment {
  file: File;
}
interface Batch {
  files: DraftFile[];
  loading: number;
  error: string;
}
export interface PreviewFile extends Attachment {
  file?: File;
  room?: string;
  message?: string;
}
export const isPicture = (a: Attachment) => /^(image\/(png|jpeg|webp|gif))$/i.test(a.type);
export function fileSize(n: number) {
  if (n < 1024) return n + " B";
  return n < 1048576 ? Math.ceil(n / 1024) + " KB" : (n / 1048576).toFixed(1) + " MB";
}
function fileType(name: string) {
  if (/\.jpe?g$/i.test(name)) return "image/jpeg";
  const ext = name.match(/\.(png|webp|gif)$/i)?.[1];
  if (ext) return "image/" + ext.toLowerCase();
  if (/\.(txt|md|mdx|csv|tsv|json|ndjson|js|ts|jsx|tsx|css|py|go|rs|sql|yaml|yml|xml|toml|log|diff|patch|sh|html)$/i.test(name)) return "text/plain";
  return "application/octet-stream";
}

function filePath(uri: string) {
  const url = new URL(uri);
  if (url.protocol !== "file:" || (url.hostname && url.hostname !== "localhost")) throw new Error("local files only");
  return decodeURIComponent(url.pathname).replace(/^\/([a-z]:\/)/i, "$1");
}

// All windows editing the same conversation share a batch. Keep native File
// objects only while drafting or waiting for the server to accept a send.
export function createAttachmentDrafts() {
  const empty: Batch = { files: [], loading: 0, error: "" };
  const batches = signal<Record<string, Batch>>({});
  const read = (id: string) => batches()[id] ?? empty;
  let sequence = 0;
  const update = (id: string, patch: Partial<Batch>) => {
    batches.update((all) => {
      const next = { ...(all[id] ?? empty), ...patch };
      if (next.files.length > maxCount || next.files.reduce((n, f) => n + f.size, 0) > maxTotal) {
        next.error = limit();
      }
      const copy = { ...all };
      if (!next.files.length && !next.loading && !next.error) delete copy[id];
      else copy[id] = next;
      return copy;
    });
  };
  const clearError = (id: string) => update(id, { error: "" });
  const add = (id: string, file: File) => {
    const current = read(id).files;
    if (current.length >= maxCount || file.size > maxFile ||
        current.reduce((n, f) => n + f.size, file.size) > maxTotal) {
      update(id, { error: limit() });
      return;
    }
    const name = file.name || (file.type.startsWith("image/") ? "image.png" : "attachment");
    const type = file.type && file.type !== "application/octet-stream" ? file.type : fileType(name);
    // A native clipboard file can have a type but no name. The multipart
    // field must use the same fallback the user sees in the preview.
    const upload = file.name ? file : new File([file], name, { type });
    update(id, { files: [...current, { id: "draft_" + (++sequence), name, size: file.size, type, file: upload }] });
  };

  // Forgetting an answered question must also invalidate a pending picker or
  // file read. Several paste events may be in flight in the same editor.
  const reads = new Map<string, object>();
  const fromPaths = async (id: string, paths: string[] | (() => Promise<string[]>), urls: boolean, pasted: File[] = []) => {
    if (!id) return;
    const generation = reads.get(id) ?? {};
    reads.set(id, generation);
    const valid = () => reads.get(id) === generation;
    const candidates = pasted.slice(0, maxCount).map(file => ({ file, digest: "" }));
    update(id, { loading: read(id).loading + 1 });
    try {
      const selected = typeof paths === "function" ? await paths() : paths;
      for (const source of selected) {
        if (!valid()) return;
        const full = read(id).files.length >= maxCount;
        if (full && !candidates.length) { update(id, { error: limit() }); break; }
        try {
          const path = urls ? filePath(source) : source;
          const info = await stat(path);
          if (!valid()) return;
          if (!info.isFile()) { update(id, { error: unreadable() }); continue; }
          const matches = candidates.filter(c => c.file.size === info.size);
          const over = full || read(id).files.reduce((sum, f) => sum + f.size, info.size) > maxTotal;
          if (info.size > maxFile || (over && !matches.length)) {
            update(id, { error: limit() });
            if (full) break;
            continue;
          }
          const name = path.split(/[/\\]/).pop() || "attachment";
          const data = await readFile(path);
          if (!valid()) return;
          // Finder may deliver the same image twice. Compare equal-size
          // candidates in native code, once per representation, never across
          // pastes. An eighth file with a matching URL is still only one.
          if (matches.length && data.length === info.size) {
            const digest = createHash("sha256").update(data).digest("hex");
            let duplicate = false;
            for (const c of matches) {
              if (!c.digest) c.digest = createHash("sha256").update(await c.file.bytes()).digest("hex");
              if (!valid()) return;
              if (c.digest !== digest) continue;
              candidates.splice(candidates.indexOf(c), 1);
              duplicate = true;
              break;
            }
            if (duplicate) continue;
          }
          add(id, new File([data], name, { type: fileType(name) }));
        } catch {
          if (valid()) update(id, { error: unreadable() });
        }
      }
    } catch {
      if (valid()) update(id, { error: unreadable() });
    } finally {
      if (valid()) {
        const loading = read(id).loading - 1;
        if (!loading) reads.delete(id);
        update(id, { loading });
      }
    }
  };
  const paste = (id: string, event: PasteEvent, input: InputRef | null) => {
    // Report mode keeps the Finder's filename or an image's fallback URL
    // out of the message. Ordinary text still follows native insertion/undo.
    const urls = event.uris.filter(uri => /^file:/i.test(uri));
    if (!event.files.length && !urls.length && !event.tooLarge.length) {
      if (event.text) input?.insertText(event.text);
      return;
    }
    if (!id) return;
    clearError(id);
    if (event.tooLarge.length) update(id, { error: limit() });
    for (const file of event.files) add(id, file);
    if (urls.length) void fromPaths(id, urls, true, event.files);
  };
  const drop = (id: string, uris: string[]) => {
    clearError(id);
    void fromPaths(id, uris, true);
  };
  const pick = async (id: string) => {
    if (!id) return;
    clearError(id);
    await fromPaths(id, () => FileDialog.openFiles(), false);
  };
  const remove = (id: string, key: string) => update(id, {
    files: read(id).files.filter(f => f.id !== key), error: "",
  });
  const take = (id: string) => {
    const selected = read(id).files;
    if (selected.length) update(id, { files: [], error: "" });
    return selected;
  };
  const restore = (id: string, selected: DraftFile[]) => {
    if (selected.length) update(id, { files: [...selected, ...read(id).files] });
  };
  const forget = (id: string) => {
    reads.delete(id);
    update(id, empty);
  };
  const ready = (id: string) => {
    const b = read(id);
    return !b.loading && !b.error;
  };
  const has = (id: string) => read(id).files.length > 0 || read(id).loading > 0;
  const visible = (id: string) => has(id) || !!read(id).error;
  const rooms = () => Object.keys(batches()).filter(visible);
  return { read, ready, has, visible, rooms, paste, drop, pick, remove, clearError, take, restore, forget };
}
export type AttachmentDrafts = ReturnType<typeof createAttachmentDrafts>;
