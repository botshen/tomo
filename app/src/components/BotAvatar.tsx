import { Animated, Canvas, computed, createAnimatedValue, effect, Image, View } from "nsh";
import { motionInWindow } from "../ui/motion";
import type { AnimatedNode, CanvasRenderingContext2D, ImageAsset } from "nsh";
import obsidianVisorImg from "../../assets/bots/obsidian-visor.jpg";
import mintPodImg from "../../assets/bots/mint-pod.jpg";
import violetHaloImg from "../../assets/bots/violet-halo.jpg";
import coralNekoImg from "../../assets/bots/coral-neko.jpg";
import glacierCoreImg from "../../assets/bots/glacier-core.jpg";
import amberCubeImg from "../../assets/bots/amber-cube.jpg";
import indigoPrismImg from "../../assets/bots/indigo-prism.jpg";
import titaniumNimbusImg from "../../assets/bots/titanium-nimbus.jpg";
import {
  isDarkHex,
  resolveBotLook,
  shiftHex,
  type BotEyeStyle,
  type BotLook,
  type BotMood,
  type BotPresetId,
  type BotShape,
} from "../botAppearance";

const STUDIO_PORTRAITS: Record<BotPresetId, ImageAsset> = {
  "obsidian-visor": obsidianVisorImg,
  "mint-pod": mintPodImg,
  "violet-halo": violetHaloImg,
  "coral-neko": coralNekoImg,
  "glacier-core": glacierCoreImg,
  "amber-cube": amberCubeImg,
  "indigo-prism": indigoPrismImg,
  "titanium-nimbus": titaniumNimbusImg,
};

type MaybeGetter<T> = T | (() => T);

function readVal<T>(v: MaybeGetter<T> | undefined, fallback: T): T {
  if (v === undefined) return fallback;
  return typeof v === "function" ? (v as () => T)() : v;
}

export interface BotAvatarProps {
  color?: MaybeGetter<string | undefined>;
  glyph?: MaybeGetter<string | undefined>;
  seedHint?: MaybeGetter<string | undefined>;
  size?: number;
  mood?: MaybeGetter<BotMood>;
  /** The appearance editor opts into a short preview. Chat avatars stay still. */
  animate?: boolean;
  /** Optional subtle presence status dot in bottom-right corner. */
  statusDot?: MaybeGetter<"online" | "busy" | "error" | "none">;
}

function stablePhaseOffset(seed: string): number {
  let h = 0;
  for (let i = 0; i < seed.length; i++) {
    h = (h * 31 + seed.charCodeAt(i)) % 1000;
  }
  return h;
}

function roundedRectPath(
  cx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
) {
  const rr = Math.min(r, w / 2, h / 2);
  cx.beginPath();
  cx.moveTo(x + rr, y);
  cx.lineTo(x + w - rr, y);
  cx.quadraticCurveTo(x + w, y, x + w, y + rr);
  cx.lineTo(x + w, y + h - rr);
  cx.quadraticCurveTo(x + w, y + h, x + w - rr, y + h);
  cx.lineTo(x + rr, y + h);
  cx.quadraticCurveTo(x, y + h, x, y + h - rr);
  cx.lineTo(x, y + rr);
  cx.quadraticCurveTo(x, y, x + rr, y);
  cx.closePath();
}

function traceShape(cx: CanvasRenderingContext2D, shape: BotShape, s: number) {
  const pad = s * 0.055;
  const w = s - pad * 2;
  const h = s - pad * 2;
  const mid = s / 2;

  switch (shape) {
    case "pod":
      roundedRectPath(cx, pad + w * 0.03, pad + h * 0.06, w * 0.94, h * 0.9, w * 0.42);
      break;
    case "visor":
      roundedRectPath(cx, pad, pad + h * 0.03, w, h * 0.94, w * 0.34);
      break;
    case "core":
      cx.beginPath();
      cx.arc(mid, mid, w * 0.48, 0, Math.PI * 2);
      cx.closePath();
      break;
    case "prism": {
      const r = w * 0.5;
      cx.beginPath();
      for (let i = 0; i < 6; i++) {
        const ang = (Math.PI / 3) * i - Math.PI / 2;
        const px = mid + Math.cos(ang) * r;
        const py = mid + Math.sin(ang) * r;
        if (i === 0) cx.moveTo(px, py);
        else cx.lineTo(px, py);
      }
      cx.closePath();
      break;
    }
    case "neko": {
      const topY = pad + h * 0.2;
      const botY = pad + h * 0.98;
      const leftX = pad + w * 0.04;
      const rightX = pad + w * 0.96;
      cx.beginPath();
      cx.moveTo(leftX + w * 0.05, topY + h * 0.12);
      cx.lineTo(leftX + w * 0.1, pad);
      cx.lineTo(leftX + w * 0.34, topY);
      cx.quadraticCurveTo(mid, topY - h * 0.05, rightX - w * 0.34, topY);
      cx.lineTo(rightX - w * 0.1, pad);
      cx.lineTo(rightX - w * 0.05, topY + h * 0.12);
      cx.quadraticCurveTo(rightX + w * 0.04, mid + h * 0.12, rightX - w * 0.15, botY - h * 0.06);
      cx.quadraticCurveTo(mid, botY + h * 0.04, leftX + w * 0.15, botY - h * 0.06);
      cx.quadraticCurveTo(leftX - w * 0.04, mid + h * 0.12, leftX + w * 0.05, topY + h * 0.12);
      cx.closePath();
      break;
    }
    case "nimbus":
      cx.beginPath();
      cx.arc(mid - w * 0.24, mid + h * 0.06, w * 0.27, 0, Math.PI * 2);
      cx.arc(mid + w * 0.24, mid + h * 0.06, w * 0.27, 0, Math.PI * 2);
      cx.arc(mid, mid - h * 0.12, w * 0.33, 0, Math.PI * 2);
      cx.arc(mid, mid + h * 0.14, w * 0.3, 0, Math.PI * 2);
      cx.closePath();
      break;
    case "cube":
      roundedRectPath(cx, pad + w * 0.02, pad + h * 0.02, w * 0.96, h * 0.96, w * 0.24);
      break;
    case "halo":
      roundedRectPath(cx, pad + w * 0.06, pad + h * 0.16, w * 0.88, h * 0.81, w * 0.38);
      break;
  }
}

function drawBody(cx: CanvasRenderingContext2D, look: BotLook, s: number, mood: BotMood) {
  const mid = s / 2;

  if (look.shape === "pod") {
    cx.save();
    cx.strokeStyle = shiftHex(look.color, 28);
    cx.lineWidth = Math.max(1.5, s * 0.058);
    cx.lineCap = "round";
    cx.beginPath();
    cx.arc(mid, s * 0.48, s * 0.44, Math.PI * 1.12, Math.PI * 1.88);
    cx.stroke();
    cx.restore();
  }

  if (look.shape === "halo") {
    cx.save();
    cx.strokeStyle = mood === "error" ? "#FB7185" : shiftHex(look.color, 72);
    cx.lineWidth = Math.max(1.6, s * 0.055);
    cx.beginPath();
    cx.ellipse(mid, s * 0.13, s * 0.25, s * 0.055, 0, 0, Math.PI * 2);
    cx.stroke();
    cx.restore();
  }

  cx.save();
  traceShape(cx, look.shape, s);
  if (look.finish === "3d") {
    const grad = cx.createRadialGradient(
      s * 0.36,
      s * 0.24,
      s * 0.04,
      mid,
      mid * 1.05,
      s * 0.56,
    );
    const isObsidian = look.color.toLowerCase() === "#1b1c22" || look.color.toLowerCase() === "#141418";
    grad.addColorStop(0, isObsidian ? "#3B3E47" : shiftHex(look.color, 44));
    grad.addColorStop(0.58, look.color);
    grad.addColorStop(1, shiftHex(look.color, -36));
    cx.fillStyle = grad;
    cx.fill();

    // Soft architectural rim & ambient occlusion
    cx.strokeStyle = isDarkHex(look.color) ? "rgba(255,255,255,0.18)" : "rgba(0,0,0,0.09)";
    cx.lineWidth = Math.max(0.8, s * 0.022);
    cx.stroke();

    cx.save();
    cx.clip();
    const spec = cx.createLinearGradient(0, s * 0.06, 0, s * 0.44);
    spec.addColorStop(0, isDarkHex(look.color) ? "rgba(255,255,255,0.18)" : "rgba(255,255,255,0.42)");
    spec.addColorStop(1, "rgba(255,255,255,0)");
    cx.fillStyle = spec;
    cx.beginPath();
    cx.ellipse(mid, s * 0.2, s * 0.32, s * 0.14, 0, 0, Math.PI * 2);
    cx.fill();
    cx.restore();
  } else {
    cx.fillStyle = look.color;
    cx.fill();
  }
  cx.restore();

  if (look.shape === "visor" || look.shape === "cube") {
    cx.save();
    const vy = look.shape === "visor" ? s * 0.3 : s * 0.28;
    const vh = look.shape === "visor" ? s * 0.38 : s * 0.42;
    const vx = s * 0.16;
    const vw = s * 0.68;
    roundedRectPath(cx, vx, vy, vw, vh, vh * 0.42);
    const vgrad = cx.createLinearGradient(vx, vy, vx, vy + vh);
    vgrad.addColorStop(0, "#0A0B0E");
    vgrad.addColorStop(1, "#181A22");
    cx.fillStyle = vgrad;
    cx.fill();
    cx.strokeStyle = "rgba(255,255,255,0.14)";
    cx.lineWidth = Math.max(0.75, s * 0.02);
    cx.stroke();

    // Subtle smoked-glass overhead softbox reflection
    cx.save();
    cx.clip();
    const vspec = cx.createLinearGradient(vx, vy, vx, vy + vh * 0.45);
    vspec.addColorStop(0, "rgba(255,255,255,0.16)");
    vspec.addColorStop(1, "rgba(255,255,255,0)");
    cx.fillStyle = vspec;
    cx.fillRect(vx, vy, vw, vh * 0.45);
    cx.restore();
    cx.restore();
  }

  if (look.shape === "core") {
    cx.save();
    cx.strokeStyle = "rgba(255,255,255,0.34)";
    cx.lineWidth = Math.max(1.2, s * 0.036);
    cx.beginPath();
    cx.ellipse(mid, mid + s * 0.05, s * 0.45, s * 0.12, -0.24, 0.12, Math.PI - 0.12);
    cx.stroke();
    cx.restore();
  }
}

type CanvasNumberOrNum = number | AnimatedNode;

function drawEyes(
  cx: CanvasRenderingContext2D,
  look: BotLook,
  s: number,
  mood: BotMood,
  blinkY: CanvasNumberOrNum,
  glanceX: CanvasNumberOrNum,
  speakPulse: CanvasNumberOrNum,
) {
  const mid = s / 2;
  const faceY =
    look.shape === "neko"
      ? s * 0.56
      : look.shape === "halo"
        ? s * 0.57
        : s * 0.5;
  const eyeGap = s * 0.155;
  const eyeOnDark =
    look.shape === "visor" || look.shape === "cube" || isDarkHex(look.color);

  const eyeFill =
    mood === "error"
      ? "#FB7185"
      : look.shape === "visor" || look.shape === "cube"
        ? mood === "thinking"
          ? "#7DD3FC"
          : mood === "speaking"
            ? "#6EE7B7"
            : "#FAF8F2"
        : eyeOnDark
          ? "#FAF8F2"
          : "#16171C";

  cx.save();
  cx.translate(glanceX, 0);

  // Subtle Grok-bot cheek blush on light matte faces
  if (!eyeOnDark && mood !== "error") {
    cx.save();
    cx.fillStyle = "rgba(224, 118, 102, 0.18)";
    for (const dx of [-eyeGap * 1.38, eyeGap * 1.38]) {
      cx.beginPath();
      cx.ellipse(mid + dx, faceY + s * 0.115, s * 0.068, s * 0.036, 0, 0, Math.PI * 2);
      cx.fill();
    }
    cx.restore();
  }

  cx.fillStyle = eyeFill;
  cx.strokeStyle = eyeFill;
  cx.lineCap = "round";

  if (mood === "error") {
    const r = s * 0.058;
    cx.lineWidth = Math.max(1.5, s * 0.052);
    for (const dx of [-eyeGap, eyeGap]) {
      const ex = mid + dx;
      cx.beginPath();
      cx.moveTo(ex - r, faceY - r);
      cx.lineTo(ex + r, faceY + r);
      cx.moveTo(ex + r, faceY - r);
      cx.lineTo(ex - r, faceY + r);
      cx.stroke();
    }
    cx.restore();
    return;
  }

  if (mood === "happy" || look.eyes === "smile") {
    const r = s * 0.072;
    cx.lineWidth = Math.max(1.6, s * 0.058);
    for (const dx of [-eyeGap, eyeGap]) {
      cx.beginPath();
      cx.arc(mid + dx, faceY + r * 0.35, r, Math.PI * 1.15, Math.PI * 1.85);
      cx.stroke();
    }
    cx.restore();
    return;
  }

  if (mood === "thinking") {
    const rw = s * 0.072;
    const rh = s * 0.038;
    for (const dx of [-eyeGap, eyeGap]) {
      roundedRectPath(cx, mid + dx - rw, faceY - rh - s * 0.015, rw * 2, rh * 2, rh);
      cx.fill();
    }
    cx.restore();
    return;
  }

  cx.save();
  cx.translate(mid, faceY);
  cx.scale(1, blinkY);
  cx.translate(-mid, -faceY);

  switch (look.eyes as BotEyeStyle) {
    case "orbit": {
      const rL = s * 0.082;
      const rR = s * 0.06;
      cx.beginPath();
      cx.arc(mid - eyeGap * 0.92, faceY - s * 0.015, rL, 0, Math.PI * 2);
      cx.fill();
      cx.beginPath();
      cx.arc(mid + eyeGap * 0.96, faceY + s * 0.02, rR, 0, Math.PI * 2);
      cx.fill();
      break;
    }
    case "cyber": {
      const ew = s * 0.082;
      const eh = mood === "speaking" ? s * 0.095 : s * 0.088;
      for (const dx of [-eyeGap, eyeGap]) {
        roundedRectPath(cx, mid + dx - ew * 0.62, faceY - eh, ew * 1.24, eh * 2, ew * 0.62);
        cx.fill();
      }
      break;
    }
    case "spark": {
      const r = s * 0.082;
      for (const dx of [-eyeGap, eyeGap]) {
        const ex = mid + dx;
        cx.beginPath();
        cx.moveTo(ex, faceY - r);
        cx.quadraticCurveTo(ex, faceY, ex + r, faceY);
        cx.quadraticCurveTo(ex, faceY, ex, faceY + r);
        cx.quadraticCurveTo(ex, faceY, ex - r, faceY);
        cx.quadraticCurveTo(ex, faceY, ex, faceY - r);
        cx.closePath();
        cx.fill();
      }
      break;
    }
    case "classic":
    default: {
      // Signature Grok-Bot solid vertical capsule eyes
      const pw = s * 0.052;
      const ph = s * 0.098;
      for (const dx of [-eyeGap, eyeGap]) {
        roundedRectPath(cx, mid + dx - pw, faceY - ph, pw * 2, ph * 2, pw);
        cx.fill();
      }
      break;
    }
  }
  cx.restore();

  if (mood === "speaking") {
    cx.save();
    cx.globalAlpha = 0.88;
    const my = faceY + s * 0.145;
    const mw = s * 0.095;
    cx.translate(mid, my);
    cx.scale(1, speakPulse);
    cx.translate(-mid, -my);
    roundedRectPath(cx, mid - mw, my - s * 0.022, mw * 2, s * 0.044, s * 0.022);
    cx.fill();
    cx.restore();
  }

  cx.restore();
}

// Only a newly active avatar animates its outline, once. A rotating gradient
// repainted the whole Canvas on every display tick, even on very long waits.
function StatusRing(props: { speaking: () => boolean; size: number; radius: number; animate: boolean }) {
  const motion = motionInWindow();
  const active = () => props.animate && motion.active();
  return (
    <View
      class="absolute inset-0"
      style={{
        borderRadius: props.radius,
        borderCurve: "continuous",
        borderWidth: Math.max(1, props.size * 0.045),
        borderColor: props.speaking() ? "rgba(16,185,129,0.72)" : "rgba(56,189,248,0.72)",
        transitionProperty: "colors",
        transitionDuration: active() ? 180 : 0,
        animationName: active() ? "pulse" : "none",
        animationDuration: 480,
        animationIterationCount: 1,
      }}
    />
  );
}

// Explicit appearance previews alone need native animation values.
export function BotAvatar(props: BotAvatarProps) {
  const size = () => props.size ?? 34;
  const mood = computed<BotMood>(() => readVal(props.mood, "idle"));
  const color = computed(() => readVal(props.color, "#1B1C22") ?? "#1B1C22");
  const glyph = computed(() => readVal(props.glyph, "") ?? "");
  const seedHint = computed(() => readVal(props.seedHint, "") ?? "");
  const statusDot = computed(() => readVal(props.statusDot, "none"));
  const look = computed(() => resolveBotLook(glyph(), color(), seedHint()));
  const portrait = computed(() => (look().presetId ? STUDIO_PORTRAITS[look().presetId!] : undefined));

  function previewMotion() {
    const motion = motionInWindow();
    const bobY = createAnimatedValue(0);
    const breatheScale = createAnimatedValue(1);
    const blinkY = createAnimatedValue(1);
    const glanceX = createAnimatedValue(0);
    const speakPulse = createAnimatedValue(1);

    effect(() => {
      const m = mood();
      const isPortrait = Boolean(portrait());
      if (!motion.active()) {
        bobY.set(0);
        breatheScale.set(1);
        blinkY.set(1);
        glanceX.set(0);
        speakPulse.set(1);
        return;
      }

      const s = size();
      const phase = stablePhaseOffset(`${seedHint()}|${glyph()}|${color()}`);
      const staggerMs = (phase % 7) * 260;

      // 1. Subtle silky float / breathing
      const bobAmp =
        m === "speaking"
          ? Math.max(1.1, s * 0.032)
          : m === "happy"
            ? Math.max(1.2, s * 0.036)
            : isPortrait
              ? Math.max(0.4, s * 0.014)
              : Math.max(0.55, s * 0.02);
      const bobDur = m === "speaking" ? 360 : m === "happy" ? 420 : m === "thinking" ? 850 : 1850;
      const bobAnim = Animated.loop(
        Animated.sequence([
          Animated.timing(bobY, { toValue: -bobAmp, duration: bobDur, easing: "easeInOut" }),
          Animated.timing(bobY, { toValue: 0, duration: bobDur, easing: "easeInOut" }),
        ]),
        { iterations: m === "idle" ? 1 : 2 },
      );
      void bobAnim.start();

      // 2. Subtle scale pulse when speaking/happy on studio portraits
      let scaleAnim: ReturnType<typeof Animated.loop> | null = null;
      if (isPortrait && (m === "speaking" || m === "happy")) {
        scaleAnim = Animated.loop(
          Animated.sequence([
            Animated.timing(breatheScale, { toValue: 1.035, duration: 360, easing: "easeInOut" }),
            Animated.timing(breatheScale, { toValue: 1, duration: 360, easing: "easeInOut" }),
          ]),
          { iterations: 2 },
        );
        void scaleAnim.start();
      } else {
        breatheScale.set(1);
      }

      // 3. Natural asymmetric double-blink (procedural mode)
      let blinkAnim: ReturnType<typeof Animated.loop> | null = null;
      if (!isPortrait && (m === "idle" || m === "speaking")) {
        const waitMs = 2600 + staggerMs;
        blinkAnim = Animated.loop(
          Animated.sequence([
            Animated.delay(waitMs),
            Animated.timing(blinkY, { toValue: 0.12, duration: 75, easing: "easeIn" }),
            Animated.timing(blinkY, { toValue: 1, duration: 95, easing: "easeOut" }),
            Animated.delay(140),
            Animated.timing(blinkY, { toValue: 0.15, duration: 65, easing: "easeIn" }),
            Animated.timing(blinkY, { toValue: 1, duration: 95, easing: "easeOut" }),
          ]),
          { iterations: 1 },
        );
        void blinkAnim.start();
      } else {
        blinkY.set(1);
      }

      // 4. Curious glance / thinking scan (procedural mode)
      let glanceAnim: ReturnType<typeof Animated.loop> | null = null;
      const gx = Math.max(0.9, s * 0.048);
      if (!isPortrait && m === "thinking") {
        glanceAnim = Animated.loop(
          Animated.sequence([
            Animated.timing(glanceX, { toValue: gx, duration: 680, easing: "easeInOut" }),
            Animated.delay(240),
            Animated.timing(glanceX, { toValue: -gx, duration: 680, easing: "easeInOut" }),
            Animated.timing(glanceX, { toValue: 0, duration: 340, easing: "easeInOut" }),
          ]),
          { iterations: 1 },
        );
        void glanceAnim.start();
      } else if (!isPortrait && m === "idle") {
        glanceAnim = Animated.loop(
          Animated.sequence([
            Animated.delay(3400 + staggerMs),
            Animated.timing(glanceX, { toValue: gx * 0.7, duration: 300, easing: "easeOut" }),
            Animated.delay(950),
            Animated.timing(glanceX, { toValue: 0, duration: 280, easing: "easeInOut" }),
            Animated.delay(2800),
            Animated.timing(glanceX, { toValue: -gx * 0.65, duration: 300, easing: "easeOut" }),
            Animated.delay(800),
            Animated.timing(glanceX, { toValue: 0, duration: 280, easing: "easeInOut" }),
          ]),
          { iterations: 1 },
        );
        void glanceAnim.start();
      } else {
        glanceX.set(0);
      }

      // 5. Speaking pulse
      let speakAnim: ReturnType<typeof Animated.loop> | null = null;
      if (m === "speaking" && !isPortrait) {
        speakAnim = Animated.loop(
          Animated.sequence([
            Animated.timing(speakPulse, { toValue: 1.5, duration: 200, easing: "easeInOut" }),
            Animated.timing(speakPulse, { toValue: 1, duration: 200, easing: "easeInOut" }),
          ]),
          { iterations: 3 },
        );
        void speakAnim.start();
      } else {
        speakPulse.set(1);
      }

      return () => {
        bobAnim.stop();
        scaleAnim?.stop();
        blinkAnim?.stop();
        glanceAnim?.stop();
        speakAnim?.stop();
      };
    });
    return { bobY, breatheScale, blinkY, glanceX, speakPulse };
  }
  const preview = props.animate ? previewMotion() : undefined;

  const dotColor = () => {
    switch (statusDot()) {
      case "online":
        return "bg-emerald-500";
      case "busy":
        return "bg-sky-500";
      case "error":
        return "bg-rose-500";
      default:
        return "";
    }
  };

  const radius = () => Math.max(6, Math.round(size() * 0.28));

  return (
    <View style={{ width: size(), height: size() }} class="relative shrink-0">
      {portrait() ? (
        <View
          style={{
            width: size(),
            height: size(),
            borderRadius: radius(),
            borderCurve: "continuous",
            overflow: "hidden",
            transform: preview ? [{ translateY: preview.bobY }, { scale: preview.breatheScale }] : undefined,
            boxShadow:
              mood() === "error"
                ? "0 0 0 1.5px rgba(244,63,94,0.75), 0 2px 6px rgba(0,0,0,0.16)"
                : "0 0 0 0.5px rgba(0,0,0,0.14), 0 1px 3px rgba(0,0,0,0.10), inset 0 0 0 0.5px rgba(255,255,255,0.18)",
          }}
        >
          <Image
            src={portrait()}
            style={{ width: size(), height: size() }}
            class="object-cover"
          />
          {mood() === "thinking" || mood() === "speaking" ? (
            <StatusRing speaking={() => mood() === "speaking"} size={size()} radius={radius()}
              animate={props.animate !== false} />
          ) : null}
        </View>
      ) : (
        <Canvas
          style={{ width: size(), height: size() }}
          draw={(cx, dim) => {
            const s = Math.min(dim.width, dim.height);
            if (s <= 0) return;
            const l = look();
            const m = mood();
            const mid = s / 2;

            if (m === "thinking" || m === "speaking") {
              const ringR = s * 0.475;
              const ringW = Math.max(1.4, s * 0.044);

              cx.save();
              cx.strokeStyle =
                m === "speaking" ? "rgba(16,185,129,0.18)" : "rgba(17,17,20,0.10)";
              cx.lineWidth = ringW;
              cx.beginPath();
              cx.arc(mid, mid, ringR, 0, Math.PI * 2);
              cx.stroke();

              cx.strokeStyle = m === "speaking" ? "rgba(16,185,129,0.85)" : "rgba(56,189,248,0.85)";
              cx.lineCap = "round";
              cx.beginPath();
              cx.arc(mid, mid, ringR, -Math.PI * 0.7, Math.PI * 0.5);
              cx.stroke();
              cx.restore();
            }

            cx.save();
            cx.translate(0, preview?.bobY ?? 0);
            drawBody(cx, l, s, m);
            drawEyes(cx, l, s, m, preview?.blinkY ?? 1, preview?.glanceX ?? 0, preview?.speakPulse ?? 1);
            cx.restore();
          }}
        />
      )}
      {statusDot() !== "none" ? (
        <View
          class={`absolute -right-0.5 -bottom-0.5 w-2.5 h-2.5 rounded-full border-2 border-background ${dotColor()}`}
        />
      ) : null}
    </View>
  );
}
