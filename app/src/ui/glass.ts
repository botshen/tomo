import { colorScheme, platform, type ViewStyle } from "nsh";

/** What the host system draws behind a floating surface: Liquid Glass, backdrop blur, or solid fill. */
export type Material = "liquid" | "blur" | "opaque";

export type GlassSurfaceKind = "menu" | "composer" | "composerActive" | "pill";

const version = Number.parseInt(platform.version, 10);
const isApple = platform.os === "macos" || platform.os === "ios";

export const currentMaterial: Material =
  isApple && version >= 26
    ? "liquid"
    : platform.os === "android"
      ? version >= 33
        ? "liquid"
        : version >= 31
          ? "blur"
          : "opaque"
      : platform.os === "linux"
        ? "opaque"
        : "blur";

// Windows popups cannot reliably blur what is behind them: stay nearly opaque.
const blurFillAlpha = platform.os === "windows" ? 0.96 : 0.78;

export function isDarkAppearance(): boolean {
  return colorScheme() === "dark";
}

function surfaceShadow(dark: boolean): string {
  // In dark mode the light hairline MUST be an `inset`, otherwise Liquid Glass refracts it into bright smears.
  return dark
    ? "0 0 0 0.5px rgba(0,0,0,0.48), 0 6px 20px rgba(0,0,0,0.42), inset 0 0 0 0.5px rgba(255,255,255,0.14)"
    : "0 0 0 0.5px rgba(0,0,0,0.16), 0 6px 20px rgba(0,0,0,0.10)";
}

function tintFor(kind: GlassSurfaceKind, dark: boolean): string {
  switch (kind) {
    case "composer":
      return dark ? "rgba(14, 18, 24, 0.58)" : "rgba(255, 255, 255, 0.32)";
    case "composerActive":
      return dark ? "rgba(14, 18, 24, 0.64)" : "rgba(255, 255, 255, 0.50)";
    case "pill":
      return dark ? "rgba(255, 255, 255, 0.08)" : "rgba(255, 255, 255, 0.56)";
    case "menu":
    default:
      return dark ? "rgba(14, 18, 24, 0.42)" : "rgba(255, 255, 255, 0.34)";
  }
}

/**
 * Calibrated floating surface style following docs/DESIGN.md & longbridge/nsh#9376.
 * `on` is parameterized so headless unit tests can assert all three materials deterministically.
 */
export function floatingGlass(
  radius: number,
  dark: boolean,
  kind: GlassSurfaceKind = "menu",
  on: Material = currentMaterial,
): ViewStyle {
  const shape: ViewStyle = {
    borderRadius: radius,
    borderCurve: radius >= 999 ? "circular" : "continuous",
    borderWidth: 0,
    boxShadow: surfaceShadow(dark),
  };

  switch (on) {
    case "liquid":
      return {
        ...shape,
        backgroundColor: "transparent",
        glassEffect: "regular",
        glassTintColor: tintFor(kind, dark),
      };
    case "blur":
      return {
        ...shape,
        backgroundColor: dark
          ? `rgba(19, 19, 24, ${blurFillAlpha})`
          : `rgba(255, 255, 255, ${blurFillAlpha})`,
        backdropFilter: "blur(24px) saturate(1.6)",
      };
    case "opaque":
      return {
        ...shape,
        backgroundColor: dark ? "#131318" : "#ffffff",
      };
  }
}

/**
 * Interactive floating secondary capsule (e.g., Back to bottom pill).
 * Interactive glass lives directly on the pressable view; disabled falls back to plain "regular".
 */
export function interactiveGlassPill(
  dark: boolean,
  disabled = false,
  on: Material = currentMaterial,
): ViewStyle {
  const base = floatingGlass(9999, dark, "pill", on);
  if (on !== "liquid") return base;
  return {
    ...base,
    glassEffect: disabled ? "regular" : "regular interactive",
  };
}

/**
 * Single main round action on a glass surface (composer Send button).
 * Pure black in light / pure white in dark at 0.88 tint; disabled drops interactivity.
 */
export function glassMainAction(
  dark: boolean,
  disabled = false,
  on: Material = currentMaterial,
): ViewStyle {
  const shape: ViewStyle = {
    borderRadius: 9999,
    borderCurve: "circular",
    borderWidth: 0,
  };
  if (disabled) {
    if (on === "liquid") {
      return {
        ...shape,
        backgroundColor: "transparent",
        glassEffect: "regular",
        glassTintColor: dark ? "rgba(255, 255, 255, 0.10)" : "rgba(17, 17, 20, 0.08)",
      };
    }
    return {
      ...shape,
      backgroundColor: dark ? "#1F1F27" : "#EBEBF0",
    };
  }

  const rgb = dark ? "255, 255, 255" : "0, 0, 0";
  if (on !== "liquid") {
    return {
      ...shape,
      backgroundColor: dark ? "#F5F5F7" : "#111114",
    };
  }
  return {
    ...shape,
    backgroundColor: "transparent",
    glassEffect: "regular interactive",
    glassTintColor: `rgba(${rgb}, 0.88)`,
  };
}

// A board may show four independently resized composers. Sampling the
// glass behind each of them is expensive and can leave the old appearance
// behind after a live resize. A solid surface also keeps typed text legible.
export function paneComposer(dark: boolean, active: boolean): ViewStyle {
  const border = dark
    ? (active ? "rgba(255,255,255,0.27)" : "rgba(255,255,255,0.13)")
    : (active ? "rgba(0,0,0,0.24)" : "rgba(0,0,0,0.14)");
  return {
    ...continuousSurface(21),
    backgroundColor: dark ? "#262522" : "#FFFFFF",
    boxShadow: `0 0 0 0.5px ${border}, 0 2px 10px rgba(0,0,0,${dark ? 0.25 : 0.08})`,
  };
}

export function continuousSurface(radius: number): ViewStyle {
  return {
    borderRadius: radius,
    borderCurve: "continuous",
  };
}
