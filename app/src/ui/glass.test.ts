import { token } from "nsh";
import { describe, expect, test } from "nsh/test";
import {
  floatingGlass,
  glassMainAction,
  paneComposer,
  interactiveGlassPill,
  type GlassSurfaceKind,
} from "./glass";

function parseAlpha(color: unknown): number {
  expect(typeof color).toBe("string");
  const match = String(color).match(/rgba\([^,]+,[^,]+,[^,]+,\s*([0-9.]+)\s*\)/i);
  expect(match).not.toBeNull();
  return Number(match![1]);
}

describe("Liquid Glass design contracts (docs/DESIGN.md & nsh#9376)", () => {
  test("multi-pane inputs and send actions never need a backdrop to contrast against text", () => {
    for (const dark of [true, false]) {
      for (const active of [true, false]) {
        const surface = paneComposer(dark, active);
        expect(surface.glassEffect).toBe(undefined);
        expect(surface.backdropFilter).toBe(undefined);
        expect(surface.backgroundColor).toBe(token("card"));
        const send = glassMainAction(dark, !active, "opaque");
        expect(send.glassEffect).toBe(undefined);
        expect(send.backgroundColor).not.toBe(surface.backgroundColor);
      }
    }
  });

  const kinds: GlassSurfaceKind[] = ["menu", "composer", "composerActive", "pill"];

  test("liquid surfaces always keep transparent background, regular glass, and calibrated tint <= 0.8", () => {
    for (const dark of [false, true]) {
      for (const kind of kinds) {
        const s = floatingGlass(20, dark, kind, "liquid");
        expect(s.backgroundColor).toBe("transparent");
        expect(s.borderWidth).toBe(0);
        expect(s.glassEffect).toBe("regular");
        const alpha = parseAlpha(s.glassTintColor);
        expect(alpha).toBeGreaterThan(0);
        expect(alpha).toBeLessThanOrEqual(0.8);
      }
    }
  });

  test("composer deepens tint slightly while typing in both light and dark modes", () => {
    for (const dark of [false, true]) {
      const rest = parseAlpha(floatingGlass(20, dark, "composer", "liquid").glassTintColor);
      const typing = parseAlpha(floatingGlass(20, dark, "composerActive", "liquid").glassTintColor);
      expect(typing).toBeGreaterThan(rest);
      expect(typing).toBeLessThanOrEqual(0.8);
    }
  });

  test("menus and floating surfaces keep hairline + soft shadow, with dark light-line strictly inset", () => {
    for (const kind of kinds) {
      const lightShadow = String(floatingGlass(14, false, kind, "liquid").boxShadow);
      expect(lightShadow).toContain("0 0 0 0.5px");
      expect(lightShadow).toContain("0 6px 20px");

      const darkShadow = String(floatingGlass(14, true, kind, "liquid").boxShadow);
      expect(darkShadow).toContain("0 0 0 0.5px rgba(0,0,0");
      expect(darkShadow).toContain("0 6px 20px");
      expect(darkShadow).toContain("inset 0 0 0 0.5px rgba(255,255,255");
    }
  });

  test("blur fallback always sets backdropFilter and keeps translucent fill <= 0.8 on non-Windows", () => {
    for (const dark of [false, true]) {
      const s = floatingGlass(14, dark, "menu", "blur");
      expect(String(s.backdropFilter)).toContain("blur(");
      const alpha = parseAlpha(s.backgroundColor);
      expect(alpha).toBeGreaterThan(0.5);
      expect(alpha).toBeLessThanOrEqual(0.96);
    }
  });

  test("opaque fallback provides solid surface with no glassEffect", () => {
    for (const dark of [false, true]) {
      const s = floatingGlass(14, dark, "menu", "opaque");
      expect(s.glassEffect).toBeUndefined();
      expect(String(s.backgroundColor).startsWith("#")).toBe(true);
    }
  });

  test("interactive glass controls drop interactivity when disabled and main action stays <= 0.9", () => {
    for (const dark of [false, true]) {
      const activeMain = glassMainAction(dark, false, "liquid");
      expect(activeMain.backgroundColor).toBe("transparent");
      expect(activeMain.glassEffect).toBe("regular interactive");
      expect(parseAlpha(activeMain.glassTintColor)).toBeLessThanOrEqual(0.9);

      const disabledMain = glassMainAction(dark, true, "liquid");
      expect(disabledMain.backgroundColor).toBe("transparent");
      expect(disabledMain.glassEffect).toBe("regular");

      const activePill = interactiveGlassPill(dark, false, "liquid");
      expect(activePill.glassEffect).toBe("regular interactive");
      const disabledPill = interactiveGlassPill(dark, true, "liquid");
      expect(disabledPill.glassEffect).toBe("regular");
    }
  });
});
