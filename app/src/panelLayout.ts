import { development } from "./api";
import { signal, Storage } from "nsh";

// The native split group owns the drag. Persist only user resize events,
// never the transient sizes reported by a window or a hidden panel.
const defaults = { sidebar: 268, preview: 372, tasks: 350, settings: 328, terminal: 500, dock: 500 };
type Panel = keyof typeof defaults;
const key = (development ? "dev." : "") + "tomo.splitters.v1";
type Layout = Partial<Record<Panel, number>> & { ratios?: Record<string, number[]> };

export const handleClass =
  "bg-transparent group-hover:bg-sky-400/70 group-active:bg-sky-500 group-focus-visible:bg-sky-500";
export const thumbClass =
  "w-1 h-8 rounded-full bg-transparent group-hover:bg-sky-400 group-active:bg-sky-500";
const valid = (n: unknown): n is number => typeof n === "number" && Number.isFinite(n) && n > 0;

export function createPanelLayout() {
  const prefs = signal<Layout>({});
  let changed = false;
  void Storage.getItem(key)
    .then((raw) => {
      if (!raw || changed) return;
      const data: Layout = JSON.parse(raw);
      if (!data || typeof data !== "object") return;
      const saved: Layout = {};
      for (const name of Object.keys(defaults) as Panel[]) {
        if (valid(data[name])) saved[name] = data[name];
      }
      if (data.ratios && typeof data.ratios === "object") saved.ratios = data.ratios;
      prefs.set(saved);
    })
    .catch(() => {});
  function save(next: Layout) {
    changed = true;
    prefs.set(next);
    void Storage.setItem(key, JSON.stringify(next)).catch(() => {});
  }
  const size = (panel: Panel) => prefs()[panel] ?? defaults[panel];
  const resize = (panel: Panel, size: number) => {
    if (valid(size)) save({ ...prefs(), [panel]: Math.round(size) });
  };
  const proportions = (axis: "row" | "col", sizes: number[]) => {
    if (sizes.length < 2 || !sizes.every(valid)) return;
    const total = sizes.reduce((sum, n) => sum + n, 0);
    const current = prefs();
    const ratios = { ...current.ratios, [axis + sizes.length]: sizes.map((n) => n / total) };
    save({ ...current, ratios });
  };
  const share = (axis: "row" | "col", count: number, index: number, length: number) => {
    const v = prefs().ratios?.[axis + count];
    if (
      !valid(length) ||
      !Array.isArray(v) ||
      v.length !== count ||
      !v.every(valid) ||
      !valid(v[index]) ||
      v[index] > 1
    )
      return;
    return v[index] * length;
  };
  return { size, resize, proportions, share, dock: () => prefs().dock };
}

// New windows in a batch share the current display. Each window keeps its
// own restoreBounds entry, so a user-arranged window takes precedence.
export type WindowFrame = { origin: { x: number; y: number }; size: { width: number; height: number } };
export function conversationFrames(area: WindowFrame | undefined, count: number): WindowFrame[] {
  if (!area || count < 2) return [];
  const gap = 12,
    titleBar = 36;
  const { width, height } = area.size;
  const maxColumns = Math.floor((width - gap) / (350 + gap));
  const maxRows = Math.floor((height - gap) / (350 + titleBar + gap));
  if (maxColumns < 1 || maxRows < 1) return [];
  const columns = Math.min(
    maxColumns,
    Math.max(Math.ceil(count / maxRows), count <= 3 ? count : Math.ceil(count / 2)),
  );
  const rows = Math.min(maxRows, Math.ceil(count / columns));
  const w = Math.min(660, Math.floor((width - (columns + 1) * gap) / columns));
  const h = Math.min(730, Math.floor((height - (rows + 1) * gap) / rows) - titleBar);
  const x = area.origin.x + Math.floor((width - columns * w - (columns - 1) * gap) / 2);
  const y = area.origin.y + Math.floor((height - rows * (h + titleBar) - (rows - 1) * gap) / 2);
  return Array.from({ length: Math.min(count, columns * rows) }, (_, i) => ({
    origin: { x: x + (i % columns) * (w + gap), y: y + Math.floor(i / columns) * (h + titleBar + gap) },
    size: { width: w, height: h },
  }));
}
