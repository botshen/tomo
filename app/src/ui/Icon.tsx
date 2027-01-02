import { Canvas, colorScheme, token } from "nsh";
import type { CanvasRenderingContext2D } from "nsh";

export type IconName =
  | "home"
  | "appearance"
  | "search"
  | "inbox"
  | "agents"
  | "settings"
  | "folder"
  | "chevron-down"
  | "chevron-right"
  | "chevron-left"
  | "arrow-up"
  | "arrow-down"
  | "more"
  | "plus"
  | "paperclip"
  | "lightbulb"
  | "close"
  | "check"
  | "terminal"
  | "columns"
  | "grid"
  | "history"
  | "quote"
  | "hash"
  | "branch"
  | "diff"
  | "at"
  | "globe"
  | "pin"
  | "layers"
  | "question"
  | "window"
  | "external"
  | "edit"
  | "trash"
  | "chat"
  | "play"
  | "chevron-up"
  | "refresh"
  | "copy";

export type IconTone =
  | "foreground"
  | "muted"
  | "primary-foreground"
  | "emerald"
  | "amber"
  | "destructive";

export interface IconProps {
  name: IconName | (() => IconName);
  size?: number;
  strokeWidth?: number;
  tone?: IconTone | (() => IconTone);
  color?: string | (() => string);
}

function resolveToneColor(tone: IconTone, dark: boolean): string {
  switch (tone) {
    case "foreground":
      return token("foreground");
    case "muted":
      return token("muted-foreground");
    case "primary-foreground":
      return token("primary-foreground");
    case "emerald":
      return dark ? "#34D399" : "#059669";
    case "amber":
      return dark ? "#FBBF24" : "#D97706";
    case "destructive":
      return token("destructive");
  }
}

function roundedBox(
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

function drawGlyph(cx: CanvasRenderingContext2D, name: IconName) {
  // Normalized 24x24 studio icon coordinate space (1.65 stroke -> ~1.5px visual weight at 16px)
  switch (name) {
    case "home":
      cx.beginPath();
      cx.moveTo(3.5, 10);
      cx.lineTo(12, 3);
      cx.lineTo(20.5, 10);
      cx.lineTo(20.5, 20);
      cx.lineTo(14.8, 20);
      cx.lineTo(14.8, 13);
      cx.lineTo(9.2, 13);
      cx.lineTo(9.2, 20);
      cx.lineTo(3.5, 20);
      cx.closePath();
      cx.stroke();
      break;
    case "appearance":
      cx.beginPath();
      cx.arc(12, 12, 8.5, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.arc(12, 12, 6, -Math.PI / 2, Math.PI / 2);
      cx.fill();
      break;
    case "lightbulb":
      cx.beginPath();
      cx.moveTo(9, 16);
      cx.bezierCurveTo(9, 13, 5.5, 12.5, 5.5, 8.5);
      cx.arc(12, 8.5, 6.5, Math.PI, Math.PI * 2);
      cx.bezierCurveTo(18.5, 12.5, 15, 13, 15, 16);
      cx.lineTo(9, 16);
      cx.moveTo(9.5, 19);
      cx.lineTo(14.5, 19);
      cx.moveTo(11, 21.5);
      cx.lineTo(13, 21.5);
      cx.stroke();
      break;
    case "search":
      cx.beginPath();
      cx.arc(10.5, 10.5, 6.5, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(15.4, 15.4);
      cx.lineTo(20, 20);
      cx.stroke();
      break;

    case "inbox":
      roundedBox(cx, 3.5, 4.5, 17, 15, 3);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(3.5, 13);
      cx.lineTo(8.5, 13);
      cx.lineTo(10, 15.5);
      cx.lineTo(14, 15.5);
      cx.lineTo(15.5, 13);
      cx.lineTo(20.5, 13);
      cx.stroke();
      break;

    case "agents":
      // Minimal geometric companion mark: squircle + two vertical pill eyes
      roundedBox(cx, 3.5, 4.5, 17, 15, 5);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(9.5, 10.2);
      cx.lineTo(9.5, 13.8);
      cx.moveTo(14.5, 10.2);
      cx.lineTo(14.5, 13.8);
      cx.stroke();
      break;

    case "settings":
      // Refined 2-track sliders (cleaner at 16px than a toothed gear)
      cx.beginPath();
      cx.moveTo(4, 8);
      cx.lineTo(10, 8);
      cx.moveTo(15, 8);
      cx.lineTo(20, 8);
      cx.moveTo(4, 16);
      cx.lineTo(9, 16);
      cx.moveTo(14, 16);
      cx.lineTo(20, 16);
      cx.stroke();
      cx.beginPath();
      cx.arc(12.5, 8, 2.3, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.arc(11.5, 16, 2.3, 0, Math.PI * 2);
      cx.stroke();
      break;

    case "folder":
      cx.beginPath();
      cx.moveTo(3.5, 7);
      cx.quadraticCurveTo(3.5, 5, 5.5, 5);
      cx.lineTo(9.2, 5);
      cx.lineTo(11.2, 7.5);
      cx.lineTo(18.5, 7.5);
      cx.quadraticCurveTo(20.5, 7.5, 20.5, 9.5);
      cx.lineTo(20.5, 17);
      cx.quadraticCurveTo(20.5, 19, 18.5, 19);
      cx.lineTo(5.5, 19);
      cx.quadraticCurveTo(3.5, 19, 3.5, 17);
      cx.closePath();
      cx.stroke();
      break;

    case "chevron-down":
      cx.beginPath();
      cx.moveTo(6.5, 9.5);
      cx.lineTo(12, 15);
      cx.lineTo(17.5, 9.5);
      cx.stroke();
      break;

    case "chevron-right":
      cx.beginPath();
      cx.moveTo(9.5, 6.5);
      cx.lineTo(15, 12);
      cx.lineTo(9.5, 17.5);
      cx.stroke();
      break;

    case "chevron-left":
      cx.beginPath();
      cx.moveTo(14.5, 6.5);
      cx.lineTo(9, 12);
      cx.lineTo(14.5, 17.5);
      cx.stroke();
      break;

    case "arrow-up":
      cx.beginPath();
      cx.moveTo(12, 18.5);
      cx.lineTo(12, 6);
      cx.moveTo(7, 10.8);
      cx.lineTo(12, 5.8);
      cx.lineTo(17, 10.8);
      cx.stroke();
      break;

    case "arrow-down":
      cx.beginPath();
      cx.moveTo(12, 5.5);
      cx.lineTo(12, 18);
      cx.moveTo(7, 13.2);
      cx.lineTo(12, 18.2);
      cx.lineTo(17, 13.2);
      cx.stroke();
      break;

    case "more":
      for (const x of [6, 12, 18]) {
        cx.beginPath();
        cx.arc(x, 12, 1.35, 0, Math.PI * 2);
        cx.fill();
      }
      break;

    case "paperclip":
      cx.beginPath();
      cx.moveTo(20.8, 10.8);
      cx.lineTo(12, 19.6);
      cx.bezierCurveTo(6.6, 25, -1.2, 17.2, 4.2, 11.8);
      cx.lineTo(13.4, 2.6);
      cx.bezierCurveTo(17, -1, 22.6, 4.6, 19, 8.2);
      cx.lineTo(10.1, 17.1);
      cx.bezierCurveTo(8.2, 19, 5.4, 16.2, 7.3, 14.3);
      cx.lineTo(15.2, 6.4);
      cx.stroke();
      break;

    case "plus":
      cx.beginPath();
      cx.moveTo(12, 5.5);
      cx.lineTo(12, 18.5);
      cx.moveTo(5.5, 12);
      cx.lineTo(18.5, 12);
      cx.stroke();
      break;

    case "close":
      cx.beginPath();
      cx.moveTo(6.5, 6.5);
      cx.lineTo(17.5, 17.5);
      cx.moveTo(17.5, 6.5);
      cx.lineTo(6.5, 17.5);
      cx.stroke();
      break;

    case "check":
      cx.beginPath();
      cx.moveTo(5.5, 12.5);
      cx.lineTo(10, 17);
      cx.lineTo(18.8, 7.5);
      cx.stroke();
      break;

    case "terminal":
      cx.beginPath();
      cx.moveTo(5, 8);
      cx.lineTo(10, 12);
      cx.lineTo(5, 16);
      cx.moveTo(12, 16.5);
      cx.lineTo(19, 16.5);
      cx.stroke();
      break;

    case "columns":
      roundedBox(cx, 3.5, 4.5, 17, 15, 2.5);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(12, 4.5);
      cx.lineTo(12, 19.5);
      cx.stroke();
      break;

    case "grid":
      roundedBox(cx, 4, 4, 6.5, 6.5, 1.5);
      cx.stroke();
      roundedBox(cx, 13.5, 4, 6.5, 6.5, 1.5);
      cx.stroke();
      roundedBox(cx, 4, 13.5, 6.5, 6.5, 1.5);
      cx.stroke();
      roundedBox(cx, 13.5, 13.5, 6.5, 6.5, 1.5);
      cx.stroke();
      break;

    case "history":
      cx.beginPath();
      cx.arc(12, 12, 7.5, -Math.PI * 0.72, Math.PI * 1.12);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(4.5, 6);
      cx.lineTo(4.8, 10);
      cx.lineTo(8.8, 9.6);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(12, 8.2);
      cx.lineTo(12, 12.2);
      cx.lineTo(14.8, 14);
      cx.stroke();
      break;

    case "quote":
      for (const x of [3.5, 13.5]) {
        roundedBox(cx, x, 6, 6.2, 6.6, 1.4);
        cx.fill();
        cx.beginPath();
        cx.moveTo(x + 5.3, 11);
        cx.quadraticCurveTo(x + 5.3, 16, x + 1.5, 18);
        cx.stroke();
      }
      break;

    case "hash":
      cx.beginPath();
      cx.moveTo(9.5, 4.5);
      cx.lineTo(7.5, 19.5);
      cx.moveTo(16.5, 4.5);
      cx.lineTo(14.5, 19.5);
      cx.moveTo(4.5, 9.5);
      cx.lineTo(19.5, 9.5);
      cx.moveTo(4, 14.8);
      cx.lineTo(19, 14.8);
      cx.stroke();
      break;

    case "branch":
      cx.beginPath();
      cx.moveTo(7, 5);
      cx.lineTo(7, 13.5);
      cx.quadraticCurveTo(7, 16, 9.5, 16);
      cx.lineTo(17.5, 16);
      cx.moveTo(14, 12.5);
      cx.lineTo(17.8, 16);
      cx.lineTo(14, 19.5);
      cx.stroke();
      break;

    case "diff":
      cx.beginPath();
      cx.moveTo(12, 5.5);
      cx.lineTo(12, 13);
      cx.moveTo(8.2, 9.2);
      cx.lineTo(15.8, 9.2);
      cx.moveTo(8.2, 17.5);
      cx.lineTo(15.8, 17.5);
      cx.stroke();
      break;

    case "at":
      cx.beginPath();
      cx.arc(12, 12, 3.4, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.arc(12, 12, 7.6, Math.PI * 0.25, Math.PI * 1.98);
      cx.lineTo(19.6, 13.5);
      cx.quadraticCurveTo(19.6, 16, 17.3, 16);
      cx.quadraticCurveTo(15.4, 16, 15.4, 13.8);
      cx.lineTo(15.4, 8.8);
      cx.stroke();
      break;

    case "globe":
      cx.beginPath();
      cx.arc(12, 12, 8, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.ellipse(12, 12, 3.6, 8, 0, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(4.3, 12);
      cx.lineTo(19.7, 12);
      cx.stroke();
      break;

    case "pin":
      cx.beginPath();
      cx.moveTo(8.5, 5.5);
      cx.lineTo(15.5, 5.5);
      cx.moveTo(9.5, 5.5);
      cx.lineTo(9, 11.5);
      cx.lineTo(7, 13.5);
      cx.lineTo(17, 13.5);
      cx.lineTo(15, 11.5);
      cx.lineTo(14.5, 5.5);
      cx.moveTo(12, 13.5);
      cx.lineTo(12, 19.5);
      cx.stroke();
      break;

    case "layers":
      cx.beginPath();
      cx.moveTo(12, 4.5);
      cx.lineTo(20, 8.5);
      cx.lineTo(12, 12.5);
      cx.lineTo(4, 8.5);
      cx.closePath();
      cx.stroke();
      cx.beginPath();
      cx.moveTo(4, 12.5);
      cx.lineTo(12, 16.5);
      cx.lineTo(20, 12.5);
      cx.moveTo(4, 16.5);
      cx.lineTo(12, 20);
      cx.lineTo(20, 16.5);
      cx.stroke();
      break;

    case "question":
      cx.beginPath();
      cx.arc(12, 12, 8, 0, Math.PI * 2);
      cx.stroke();
      cx.beginPath();
      cx.arc(12, 9.5, 2.2, Math.PI, Math.PI * 2.25);
      cx.lineTo(12, 13.6);
      cx.stroke();
      cx.beginPath();
      cx.arc(12, 16.5, 0.9, 0, Math.PI * 2);
      cx.fill();
      break;

    case "window":
      roundedBox(cx, 4, 7.5, 11.5, 11.5, 2.2);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(9, 7.5);
      cx.lineTo(9, 6);
      cx.quadraticCurveTo(9, 4.5, 10.5, 4.5);
      cx.lineTo(18.5, 4.5);
      cx.quadraticCurveTo(20, 4.5, 20, 6);
      cx.lineTo(20, 14);
      cx.quadraticCurveTo(20, 15.5, 18.5, 15.5);
      cx.lineTo(15.5, 15.5);
      cx.stroke();
      break;

    case "external":
      cx.beginPath();
      cx.moveTo(7, 17);
      cx.lineTo(17, 7);
      cx.moveTo(9.5, 7);
      cx.lineTo(17, 7);
      cx.lineTo(17, 14.5);
      cx.stroke();
      break;

    case "chat":
      cx.beginPath();
      cx.moveTo(8, 18);
      cx.lineTo(4.5, 20.5);
      cx.lineTo(5.2, 16);
      cx.quadraticCurveTo(3, 14, 3, 11);
      cx.bezierCurveTo(3, 1.4, 21, 1.4, 21, 11);
      cx.quadraticCurveTo(21, 18.5, 12, 18.5);
      cx.quadraticCurveTo(10, 18.5, 8, 18);
      cx.closePath();
      cx.stroke();
      break;
    case "trash":
      cx.beginPath();
      cx.moveTo(3.5, 6.5);
      cx.lineTo(20.5, 6.5);
      cx.moveTo(9, 6);
      cx.lineTo(9, 3.5);
      cx.lineTo(15, 3.5);
      cx.lineTo(15, 6);
      cx.moveTo(5.5, 7);
      cx.lineTo(6.2, 18.5);
      cx.quadraticCurveTo(6.3, 20.5, 8.2, 20.5);
      cx.lineTo(15.8, 20.5);
      cx.quadraticCurveTo(17.7, 20.5, 17.8, 18.5);
      cx.lineTo(18.5, 7);
      cx.moveTo(10, 10.5);
      cx.lineTo(10, 16.5);
      cx.moveTo(14, 10.5);
      cx.lineTo(14, 16.5);
      cx.stroke();
      break;
    case "edit":
      cx.beginPath();
      cx.moveTo(5, 19);
      cx.lineTo(6.2, 14.5);
      cx.lineTo(15.8, 4.9);
      cx.quadraticCurveTo(17, 3.8, 18.2, 5);
      cx.lineTo(19, 5.8);
      cx.quadraticCurveTo(20.2, 7, 19.1, 8.2);
      cx.lineTo(9.5, 17.8);
      cx.closePath();
      cx.stroke();
      break;

    case "play":
      cx.beginPath();
      cx.moveTo(7.5, 5.8);
      cx.lineTo(18.2, 12);
      cx.lineTo(7.5, 18.2);
      cx.closePath();
      cx.stroke();
      break;

    case "chevron-up":
      cx.beginPath();
      cx.moveTo(6.5, 14.5);
      cx.lineTo(12, 9);
      cx.lineTo(17.5, 14.5);
      cx.stroke();
      break;

    case "refresh":
      cx.beginPath();
      cx.arc(12, 12, 7.2, -Math.PI * 0.25, Math.PI * 1.45);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(15.5, 5.2);
      cx.lineTo(18.5, 8.2);
      cx.lineTo(14.6, 9.2);
      cx.stroke();
      break;

    case "copy":
      roundedBox(cx, 9, 9, 11, 11, 2.2);
      cx.stroke();
      cx.beginPath();
      cx.moveTo(6.5, 15);
      cx.lineTo(5.8, 15);
      cx.quadraticCurveTo(4, 15, 4, 13.2);
      cx.lineTo(4, 5.8);
      cx.quadraticCurveTo(4, 4, 5.8, 4);
      cx.lineTo(13.2, 4);
      cx.quadraticCurveTo(15, 4, 15, 5.8);
      cx.lineTo(15, 6.5);
      cx.stroke();
      break;
  }
}

/**
 * Uniform 1.5px-weight studio vector line icon rendered via native Canvas.
 * Replaces inconsistent Unicode/Emoji UI characters across Tomo.
 */
export function Icon(props: IconProps) {
  const size = () => props.size ?? 16;
  const strokeWidth = () => props.strokeWidth ?? 1.75;
  const name = () => (typeof props.name === "function" ? props.name() : props.name);
  const tone = () => (typeof props.tone === "function" ? props.tone() : (props.tone ?? "muted"));
  const customColor = () => (typeof props.color === "function" ? props.color() : props.color);

  return (
    <Canvas
      style={{ width: size(), height: size(), flexShrink: 0 }}
      draw={(cx, dim) => {
        const s = Math.min(dim.width, dim.height);
        if (s <= 0) return;
        const dark = colorScheme() === "dark";
        const ink = customColor() ?? resolveToneColor(tone(), dark);
        cx.save();
        cx.scale(s / 24, s / 24);
        cx.strokeStyle = ink;
        cx.fillStyle = ink;
        cx.lineWidth = strokeWidth();
        cx.lineCap = "round";
        cx.lineJoin = "round";
        drawGlyph(cx, name());
        cx.restore();
      }}
    />
  );
}
