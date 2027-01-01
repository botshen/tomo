export type BotShape =
  | "visor"
  | "pod"
  | "core"
  | "prism"
  | "neko"
  | "nimbus"
  | "cube"
  | "halo";

export type BotEyeStyle = "cyber" | "orbit" | "classic" | "spark" | "smile";

export type BotFinish = "3d" | "2d";

export type BotMood = "idle" | "thinking" | "speaking" | "happy" | "error";

export type BotPresetId =
  | "obsidian-visor"
  | "mint-pod"
  | "violet-halo"
  | "coral-neko"
  | "glacier-core"
  | "amber-cube"
  | "indigo-prism"
  | "titanium-nimbus";

export interface BotLook {
  shape: BotShape;
  eyes: BotEyeStyle;
  finish: BotFinish;
  color: string;
  /** When set, renders the handcrafted 3D Studio Companion portrait for this preset. */
  presetId?: BotPresetId;
}

export interface BotPreset {
  id: BotPresetId;
  zh: string;
  en: string;
  look: BotLook & { presetId: BotPresetId };
}

export const BOT_SHAPES: ReadonlyArray<{ id: BotShape; zh: string; en: string }> = [
  { id: "visor", zh: "护目机甲", en: "Visor" },
  { id: "pod", zh: "耳机胶囊", en: "Pod" },
  { id: "core", zh: "星环球体", en: "Core" },
  { id: "prism", zh: "棱镜晶体", en: "Prism" },
  { id: "neko", zh: "猫耳终端", en: "Neko" },
  { id: "nimbus", zh: "云核精灵", en: "Nimbus" },
  { id: "cube", zh: "方块智核", en: "Cube" },
  { id: "halo", zh: "光环智灵", en: "Halo" },
];

export const BOT_EYES: ReadonlyArray<{ id: BotEyeStyle; zh: string; en: string }> = [
  { id: "classic", zh: "胶囊", en: "Pill" },
  { id: "cyber", zh: "光条", en: "Visor" },
  { id: "orbit", zh: "双星", en: "Orbit" },
  { id: "spark", zh: "星芒", en: "Spark" },
  { id: "smile", zh: "弯月", en: "Smile" },
];

export const BOT_COLORS: ReadonlyArray<{ hex: string; zh: string; en: string }> = [
  { hex: "#1B1C22", zh: "曜石黑", en: "Obsidian" },
  { hex: "#F2EFE8", zh: "暖陶白", en: "Ivory" },
  { hex: "#6FA894", zh: "鼠尾草", en: "Sage" },
  { hex: "#5C9BB0", zh: "冰川蓝", en: "Glacier" },
  { hex: "#9A8DC2", zh: "鸢尾紫", en: "Iris" },
  { hex: "#E06B60", zh: "珊瑚陶", en: "Coral" },
  { hex: "#D99438", zh: "琥珀金", en: "Amber" },
  { hex: "#3B4774", zh: "深靛蓝", en: "Indigo" },
  { hex: "#8A8D96", zh: "钛银灰", en: "Titanium" },
  { hex: "#3F7D58", zh: "松林绿", en: "Pine" },
];

/** Handcrafted 3D Studio Companion presets (Grok-Bot minimalism × tactile ceramic & titanium). */
export const BOT_PRESETS: ReadonlyArray<BotPreset> = [
  {
    id: "obsidian-visor",
    zh: "曜石护目",
    en: "Obsidian",
    look: { presetId: "obsidian-visor", shape: "visor", eyes: "cyber", finish: "3d", color: "#1B1C22" },
  },
  {
    id: "mint-pod",
    zh: "鼠尾草耳机",
    en: "Sage Pod",
    look: { presetId: "mint-pod", shape: "pod", eyes: "classic", finish: "3d", color: "#6FA894" },
  },
  {
    id: "violet-halo",
    zh: "鸢尾光环",
    en: "Iris Halo",
    look: { presetId: "violet-halo", shape: "halo", eyes: "orbit", finish: "3d", color: "#9A8DC2" },
  },
  {
    id: "coral-neko",
    zh: "珊瑚猫耳",
    en: "Coral Neko",
    look: { presetId: "coral-neko", shape: "neko", eyes: "smile", finish: "3d", color: "#E06B60" },
  },
  {
    id: "glacier-core",
    zh: "冰川星核",
    en: "Glacier",
    look: { presetId: "glacier-core", shape: "core", eyes: "orbit", finish: "3d", color: "#5C9BB0" },
  },
  {
    id: "amber-cube",
    zh: "琥珀机甲",
    en: "Amber",
    look: { presetId: "amber-cube", shape: "cube", eyes: "cyber", finish: "3d", color: "#D99438" },
  },
  {
    id: "indigo-prism",
    zh: "靛蓝圆镜",
    en: "Indigo",
    look: { presetId: "indigo-prism", shape: "prism", eyes: "spark", finish: "3d", color: "#3B4774" },
  },
  {
    id: "titanium-nimbus",
    zh: "钛银云核",
    en: "Cloud",
    look: { presetId: "titanium-nimbus", shape: "nimbus", eyes: "classic", finish: "3d", color: "#8A8D96" },
  },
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

/**
 * Decodes `avatar_glyph` + `avatar_color` into a full BotLook.
 * - `v2:studio:<presetId>` -> renders the handcrafted 3D Studio Companion portrait.
 * - Legacy built-in `v1:<shape>:<eyes>:3d` presets seamlessly upgrade to their matching 3D portrait.
 * - Custom `v1:...` looks use the upgraded procedural Canvas studio renderer.
 * - Legacy Unicode glyphs (`◉`, `◇`, etc.) map deterministically to a distinct 3D Studio Companion.
 */
export function resolveBotLook(glyph?: string, color?: string, seedHint?: string): BotLook {
  const safeColor = color && color.startsWith("#") ? color : "#1B1C22";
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

export function randomBotLook(exclude?: BotShape | BotPresetId): BotLook {
  const candidates = BOT_PRESETS.filter((p) => p.id !== exclude && p.look.shape !== exclude);
  const pick = candidates[Math.floor(Math.random() * candidates.length)] ?? BOT_PRESETS[0];
  return { ...pick.look };
}

/** Lighten or darken a #RRGGBB hex color for 3D specular / shadow stops. */
export function shiftHex(hex: string, amount: number): string {
  const clean = hex.replace("#", "");
  if (clean.length !== 6) return hex;
  const r = Math.max(0, Math.min(255, parseInt(clean.slice(0, 2), 16) + amount));
  const g = Math.max(0, Math.min(255, parseInt(clean.slice(2, 4), 16) + amount));
  const b = Math.max(0, Math.min(255, parseInt(clean.slice(4, 6), 16) + amount));
  const toHex = (n: number) => n.toString(16).padStart(2, "0");
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

export function isDarkHex(hex: string): boolean {
  const clean = hex.replace("#", "");
  if (clean.length !== 6) return true;
  const r = parseInt(clean.slice(0, 2), 16);
  const g = parseInt(clean.slice(2, 4), 16);
  const b = parseInt(clean.slice(4, 6), 16);
  const lum = 0.299 * r + 0.587 * g + 0.114 * b;
  return lum < 138;
}
