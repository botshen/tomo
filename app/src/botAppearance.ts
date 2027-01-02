export type BotShape = "visor" | "pod" | "core" | "prism" | "neko" | "nimbus" | "cube" | "halo";
export type BotEyeStyle = "cyber" | "orbit" | "classic" | "spark" | "smile";
export type BotFinish = "3d" | "2d";
export type BotMood = "idle" | "thinking" | "working" | "speaking" | "waiting" | "happy" | "error";

// These IDs live in profiles, room members and historical message snapshots.
// Keep the wire format and ordering independent of the artwork.
export type BotPresetId =
  | "obsidian-visor" | "mint-pod" | "violet-halo" | "coral-neko"
  | "glacier-core" | "amber-cube" | "indigo-prism" | "titanium-nimbus";

export interface BotLook {
  shape: BotShape;
  eyes: BotEyeStyle;
  finish: BotFinish;
  color: string;
  presetId?: BotPresetId;
}

export interface BotPreset {
  id: BotPresetId;
  zh: string;
  en: string;
  look: BotLook & { presetId: BotPresetId };
}

export const BOT_SHAPES: ReadonlyArray<{ id: BotShape; zh: string; en: string }> = [
  { id: "visor", zh: "气泡", en: "Bubble" },
  { id: "pod", zh: "萌芽", en: "Seed" },
  { id: "halo", zh: "行星", en: "Planet" },
  { id: "neko", zh: "猫耳", en: "Cat" },
  { id: "core", zh: "鲸鱼", en: "Whale" },
  { id: "cube", zh: "方舟", en: "Rover" },
  { id: "prism", zh: "星芒", en: "Star" },
  { id: "nimbus", zh: "积云", en: "Cloud" },
];

export const BOT_EYES: ReadonlyArray<{ id: BotEyeStyle; zh: string; en: string }> = [
  { id: "classic", zh: "圆润", en: "Oval" },
  { id: "cyber", zh: "光柱", en: "Beam" },
  { id: "orbit", zh: "双星", en: "Orbit" },
  { id: "spark", zh: "闪耀", en: "Spark" },
  { id: "smile", zh: "弯月", en: "Smile" },
];

export const BOT_COLORS: ReadonlyArray<{ hex: string; zh: string; en: string }> = [
  { hex: "#1543F3", zh: "群青", en: "Ultramarine" },
  { hex: "#25C59D", zh: "薄荷", en: "Mint" },
  { hex: "#9771F4", zh: "藤紫", en: "Lilac" },
  { hex: "#FF7254", zh: "珊瑚", en: "Coral" },
  { hex: "#309DF0", zh: "海蓝", en: "Azure" },
  { hex: "#FFB333", zh: "琥珀", en: "Amber" },
  { hex: "#4654EC", zh: "钴蓝", en: "Cobalt" },
  { hex: "#C6D5EB", zh: "月白", en: "Pearl" },
  { hex: "#FC86AE", zh: "山茶", en: "Bloom" },
  { hex: "#267678", zh: "松青", en: "Lagoon" },
];

function preset(id: BotPresetId, zh: string, en: string, shape: BotShape, eyes: BotEyeStyle, color: string): BotPreset {
  return { id, zh, en, look: { presetId: id, shape, eyes, finish: "3d", color } };
}

export const BOT_PRESETS: ReadonlyArray<BotPreset> = [
  preset("obsidian-visor", "灵光", "Glim", "visor", "cyber", "#1543F3"),
  preset("mint-pod", "初芽", "Sprig", "pod", "classic", "#25C59D"),
  preset("violet-halo", "星环", "Astra", "halo", "orbit", "#9771F4"),
  preset("coral-neko", "绯耳", "Ember", "neko", "smile", "#FF7254"),
  preset("glacier-core", "潮汐", "Tide", "core", "orbit", "#309DF0"),
  preset("amber-cube", "小满", "Pico", "cube", "cyber", "#FFB333"),
  preset("indigo-prism", "极星", "Polaris", "prism", "spark", "#4654EC"),
  preset("titanium-nimbus", "云絮", "Cirrus", "nimbus", "classic", "#C6D5EB"),
];

const LEGACY_PRESET_COLORS: Record<BotPresetId, ReadonlyArray<string>> = {
  "obsidian-visor": ["#1b1c22", "#141418"],
  "mint-pod": ["#6fa894", "#10b981"],
  "violet-halo": ["#9a8dc2", "#8b5cf6"],
  "coral-neko": ["#e06b60", "#f43f5e"],
  "glacier-core": ["#5c9bb0", "#06b6d4"],
  "amber-cube": ["#d99438", "#f59e0b"],
  "indigo-prism": ["#3b4774", "#4f46e5"],
  "titanium-nimbus": ["#8a8d96", "#52525b"],
};

const PRESET_BY_ID = new Map<BotPresetId, BotPreset>(BOT_PRESETS.map((p) => [p.id, p]));

export function encodeBotGlyph(look: Pick<BotLook, "shape" | "eyes" | "finish" | "presetId">): string {
  if (look.presetId && PRESET_BY_ID.has(look.presetId)) {
    return `v2:studio:${look.presetId}`;
  }
  return `v1:${look.shape}:${look.eyes}:${look.finish}`;
}

function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return Math.abs(h);
}

export function resolveBotLook(glyph?: string, color?: string, seedHint?: string): BotLook {
  const safeColor = color && /^#[0-9a-fA-F]{6}$/.test(color) ? color : "#1B1C22";
  const raw = (glyph ?? "").trim();

  if (raw.startsWith("v2:studio:")) {
    const id = raw.slice("v2:studio:".length) as BotPresetId;
    const preset = PRESET_BY_ID.get(id);
    if (preset) return { ...preset.look };
  }

  if (raw.startsWith("v1:")) {
    const [, shape, eyes, finish] = raw.split(":");
    const validShape = BOT_SHAPES.some((s) => s.id === shape) ? (shape as BotShape) : "visor";
    const validEyes = BOT_EYES.some((e) => e.id === eyes) ? (eyes as BotEyeStyle) : "classic";
    const validFinish: BotFinish = finish === "2d" ? "2d" : "3d";
    if (validFinish === "3d") {
      const lower = safeColor.toLowerCase();
      const matched = BOT_PRESETS.find(
        (p) =>
          p.look.shape === validShape &&
          p.look.eyes === validEyes &&
          LEGACY_PRESET_COLORS[p.id].includes(lower),
      );
      if (matched) return { ...matched.look };
    }
    return { shape: validShape, eyes: validEyes, finish: validFinish, color: safeColor };
  }

  const h = hashString(`${raw}|${safeColor}|${seedHint ?? ""}`);
  const preset = BOT_PRESETS[h % BOT_PRESETS.length];
  return { ...preset.look };
}

function pick<T>(items: readonly T[]): T {
  return items[Math.floor(Math.random() * items.length)];
}

// The stored glyph and color fully specify a generated look on any device.
export function randomBotLook(current: BotLook): BotLook {
  return {
    shape: pick(BOT_SHAPES.filter(s => s.id !== current.shape)).id,
    eyes: pick(BOT_EYES).id,
    color: pick(BOT_COLORS.filter(c => c.hex.toLowerCase() !== current.color.toLowerCase())).hex,
    finish: current.finish,
  };
}
