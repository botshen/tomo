import { Path2D, type CanvasNumber, type CanvasPaint, type CanvasRenderingContext2D } from "nsh";
import type { BotLook, BotMood } from "../botAppearance";
import type { BotPose } from "./botMotion";

// The stage is 100 × 100, including room for the extremities to move.
// Separate joints let the eyes lead a turn and the fins, ears and ring trail it.
type Context = CanvasRenderingContext2D;
type Paint = CanvasPaint;
function gain(value: CanvasNumber, factor: number): CanvasNumber {
  return typeof value === "number" ? value * factor : value.mul(factor);
}

function mix(base: string, tint: string, amount: number) {
  const a = parseInt(base.slice(1), 16);
  const b = parseInt(tint.slice(1), 16);
  const ch = (n: number) => Math.round(((a >> n) & 255) * (1 - amount) + ((b >> n) & 255) * amount);
  return "#" + ((ch(16) << 16) | (ch(8) << 8) | ch(0)).toString(16).padStart(6, "0");
}

function dark(hex: string) {
  const rgb = parseInt(hex.slice(1), 16);
  return .30 * (rgb >> 16) + .59 * ((rgb >> 8) & 255) + .11 * (rgb & 255) < 122;
}

const paths = new Map<string, Path2D>();
function outline(d: string) {
  let p = paths.get(d);
  if (!p) paths.set(d, p = new Path2D(d));
  return p;
}

function paint(c: Context, d: string, fill: Paint, edge?: Paint, weight = .9) {
  const p = outline(d);
  c.fillStyle = fill;
  c.fill(p);
  if (edge) {
    c.strokeStyle = edge;
    c.lineWidth = weight;
    c.stroke(p);
  }
}

function oval(c: Context, x: number, y: number, rx: number, ry: number, fill: Paint, angle = 0) {
  c.beginPath();
  c.ellipse(x, y, rx, ry, angle, 0, 2 * Math.PI);
  c.fillStyle = fill;
  c.fill();
}

function linear(c: Context, x: number, y: number, dx: number, dy: number, ...stops: string[]) {
  const g = c.createLinearGradient(x, y, x + dx, y + dy);
  stops.forEach((color, i) => g.addColorStop(i / (stops.length - 1), color));
  return g;
}

function light(c: Context, x: number, y: number, radius: number, ...stops: string[]) {
  const g = c.createRadialGradient(x, y, 0, x, y, radius);
  stops.forEach((color, i) => g.addColorStop(i / (stops.length - 1), color));
  return g;
}

function joint(c: Context, x: number, y: number, angle: CanvasNumber) {
  c.save();
  c.translate(x, y);
  c.rotate(angle);
  c.translate(-x, -y);
}

function surface(c: Context, look: BotLook, night: boolean, size: number) {
  const base = look.color;
  const flat = look.finish === "2d";
  const pale = mix(base, "#FFFFFF", .65);
  const bright = mix(base, "#FFFFFF", .29);
  // Keep gold and coral warm in the shade. A single black ramp turns
  // these into brown, and makes a very pale custom body look metallic.
  const warm = parseInt(base.slice(1, 3), 16) > parseInt(base.slice(5, 7), 16);
  const shade = warm ? "#BB233A" : dark(base) ? "#080630" : "#163678";
  const shadow = mix(base, shade, .43);
  const deep = mix(base, "#09082A", .75);
  const rim = night ? "rgba(220,238,255,.50)" : "rgba(20,28,69,.16)";
  const body = (d: string, x: number, y: number, r: number) => {
    if (flat) return paint(c, d, base, rim);
    const g = c.createRadialGradient(x, y, 0, 50, y + r * .13, r * .79);
    g.addColorStop(0, dark(base) ? bright : pale);
    g.addColorStop(.34, mix(base, "#FFFFFF", dark(base) ? .06 : .2));
    g.addColorStop(.67, base);
    g.addColorStop(.90, shadow);
    g.addColorStop(1, mix(shadow, "#ECF6FF", .32));
    paint(c, d, g, rim, size < 28 ? 1.6 : .85);
    if (size >= 28) {
      const bounce = c.createLinearGradient(50, y - 7, 46, y + r * .87);
      bounce.addColorStop(0, "#FFFFFF3D");
      bounce.addColorStop(.23, "#FFFFFF00");
      bounce.addColorStop(.70, "#FFFFFF00");
      bounce.addColorStop(1, warm ? "#FFE59B65" : "#88F6FF66");
      paint(c, d, bounce);
    }
  };
  const bevel = (d: string, fill: Paint) => {
    if (!flat && size >= 28) paint(c, d, fill);
  };
  const fold = (x: number, y: number, dx: number, dy: number) =>
    flat ? shadow : linear(c, x, y, dx, dy, deep, shadow, base, bright);
  const pearl = (y: number) =>
    flat ? pale : linear(c, 38, y, 6, 32, "#FFFFFF", mix(pale, "#FFFFFF", .6), pale, bright);
  return { base, bright, pale, shadow, deep, rim, flat, body, bevel, fold, pearl };
}

type Surface = ReturnType<typeof surface>;

function bubble(c: Context, s: Surface, p: BotPose) {
  // The curled lock, tail and orange spark carry the mark into live replies.
  const body = "M19 35C7 31 15 14 34 10C23 17 27 26 38 23C73 13 94 37 94 59C94 87 62 100 32 92C26 90 8 100 13 93C19 85 18 83 15 80C1 67 4 50 19 35Z";
  const ink = s.flat ? s.base : linear(c, 34, 19, 25, 70, mix(s.bright, "#D6FFFF", .26), s.base, s.shadow);
  paint(c, body, ink, s.rim);
  s.bevel(body, light(c, 23, 19, 40, "#34CAFF64", "#9ED9FF27", "#B9DEFF00"));
  s.bevel("M19 35C7 31 15 14 34 10C23 17 27 26 38 23C28 26 24 30 19 35Z",
    linear(c, 17, 16, 13, 13, s.pale, s.base, s.shadow + "00"));
  joint(c, 80, 17, gain(p.flutter, .37));
  c.translate(0, gain(p.flutter, -1.5));
  paint(c, "M80 7C82 7 80 13 89 16C92 17 92 18 89 19C81 21 82 28 80 28C78 28 79 21 71 19C68 18 68 17 71 16C79 13 78 7 80 7Z",
    s.flat ? "#FF8016" : linear(c, 77, 8, 6, 16, "#FFBE23", "#FF7D00", "#FF5A0B"));
  c.restore();
}

function seed(c: Context, s: Surface, p: BotPose) {
  joint(c, 50, 34, gain(p.flutter, .29));
  paint(c, "M51 35C29 35 20 23 21 12C41 8 52 16 51 35Z", s.fold(48, 34, -18, -27), s.rim);
  s.bevel("M21 12C35 13 45 22 51 35C47 18 39 8 21 12Z", s.pale);
  c.restore();
  joint(c, 49, 34, gain(p.flutter, -.16));
  paint(c, "M48 35C45 19 58 7 78 7C78 22 70 38 48 35Z",
    s.flat ? s.base : linear(c, 55, 35, 12, -30, s.shadow, s.base, mix(s.bright, "#D7FF90", .42)), s.rim);
  paint(c, "M48 35C46 15 62 6 78 7C66 12 55 21 48 35Z", s.flat ? s.bright : linear(c, 46, 25, 28, -20, s.bright, "#F7FFF5"));
  c.restore();
  s.body("M49 27C70 24 89 45 89 64C89 85 70 93 50 93C25 93 11 83 11 65C11 46 29 29 49 27Z", 34, 36, 67);
  s.bevel("M16 56C22 39 43 27 61 32C46 32 29 41 16 56Z", "#FFFFFF8C");
  paint(c, "M13 68C20 86 60 94 85 76C72 98 16 102 13 68Z", s.flat ? s.shadow : linear(c, 56, 74, -4, 18, "#FFFFFF00", "#FFFFFF15", "#FFFFFF66"));
}

function planet(c: Context, s: Surface, p: BotPose) {
  const orbit = s.flat ? s.bright : linear(c, 7, 62, 83, -22, s.shadow, "#FFFFFF", s.pale, s.base, "#FFFFFF");
  joint(c, 50, 50, gain(p.flutter, .18));
  paint(c, "M4 73C-5 55 81 9 95 27L96 34C88 24 9 62 7 75Z", s.fold(58, 45, 6, -28), s.rim);
  oval(c, 24, 16, 6, 6, s.flat ? s.base : light(c, 22, 13, 10, "#FFFFFF", s.bright, s.shadow));
  c.restore();
  s.body("M86 50A36 36 0 1 1 14 50A36 36 0 1 1 86 50Z", 33, 26, 68);
  s.bevel("M18 42C20 21 49 6 70 23C51 17 31 25 18 42Z",
    linear(c, 31, 16, 0, 19, "#FFFFFFC9", "#FFFFFF00"));
  joint(c, 50, 50, gain(p.flutter, .18));
  paint(c, "M17 65C-6 93 99 43 89 30L94 26C102 34 94 46 84 54C62 71 10 95 4 76C2 71 8 63 15 57Z",
    orbit, s.rim);
  s.bevel("M13 76C48 75 97 38 94 31C101 43 32 87 13 76Z", "#FFFFFFAE");
  c.restore();
}

function cat(c: Context, s: Surface, p: BotPose) {
  for (const dir of [-1, 1]) {
    c.save();
    if (dir < 0) { c.translate(100, 0); c.scale(-1, 1); }
    joint(c, 70, 39, gain(p.flutter, dir === 1 ? .23 : .1));
    paint(c, "M56 28C65 19 81 3 87 9C93 16 90 45 84 57Z", s.fold(60, 33, 26, -22), s.rim);
    paint(c, "M66 32C71 27 79 17 82 17C85 18 85 33 82 42Z",
      s.flat ? s.shadow : linear(c, 76, 19, 1, 18, s.deep, s.base));
    c.restore();
    c.restore();
  }
  s.body("M50 22C73 22 85 36 93 56C101 78 73 88 50 90C28 89 2 78 7 57C12 35 29 22 50 22Z", 35, 30, 66);
  paint(c, "M7 60C12 67 27 66 36 71C46 76 46 78 50 78C54 78 58 73 67 70C76 66 87 66 94 60C95 77 76 88 50 90C27 89 4 78 7 60Z", s.pearl(65));
  s.bevel("M23 36C30 25 52 19 67 29C54 27 37 29 23 36Z", "#FFFFFF65");

}

function whale(c: Context, s: Surface, p: BotPose) {
  joint(c, 24, 56, gain(p.flutter, .3));
  paint(c, "M24 63C10 58 5 46 4 40C9 37 17 39 20 43C18 35 21 29 25 25C32 29 35 39 28 48Q24 52 32 58Z",
    s.fold(29, 63, -10, -38), s.rim);
  c.restore();
  s.body("M4 55C15 60 24 57 29 42C36 21 47 14 65 15C85 16 98 32 97 53C95 76 80 85 55 85C31 85 12 73 4 55Z", 49, 24, 71);
  paint(c, "M6 59C26 78 80 74 96 55C94 75 77 85 55 85C33 85 13 74 6 59Z", s.pearl(60));
  s.bevel("M38 34C43 22 59 12 77 22C60 19 47 25 38 34Z", "#FFFFFF91");
  joint(c, 43, 63, gain(p.flutter, -.26));
  paint(c, "M49 55C41 57 27 64 25 77C26 84 43 82 51 66Q54 60 49 55Z",
    s.flat ? s.shadow : linear(c, 40, 57, 5, 21, s.bright, s.base, s.shadow));
  c.restore();
}

function rover(c: Context, s: Surface, p: BotPose) {
  joint(c, 48, 30, gain(p.flutter, .34));
  paint(c, "M43 30L38 13L43 12L51 29Z", s.shadow);
  oval(c, 40, 13, 8.6, 8.6, s.flat ? s.base : light(c, 37, 9, 14, "#FFFBE3", s.base, s.shadow));
  c.restore();
  for (const x of [10, 90]) {
    joint(c, x, 56, gain(p.flutter, x === 10 ? .38 : -.38));
    c.beginPath();
    c.roundRect(x - 7, 45, 14, 27, 7);
    c.fillStyle = s.fold(x - 3, 74, 3, -32);
    c.fill();
    c.restore();
  }
  s.body("M12 51C12 29 21 23 44 22L64 22C82 22 88 32 88 50L88 66C88 85 78 91 57 91L40 91C18 91 12 82 12 65Z", 32, 29, 70);
  s.bevel("M20 41Q20 30 33 28L67 27C72 27 78 30 79 33C54 29 30 32 20 41Z", "#FFFFFF84");
  c.save();
  c.translate(gain(p.gaze, .42), gain(p.pitch, .5));
  paint(c, "M21 53Q21 38 39 37L67 37Q82 37 82 53L82 60Q82 75 65 75L38 75Q21 75 21 60Z",
    s.flat ? "#14152C" : linear(c, 51, 37, 1, 39, "#090823", "#25213A", "#0B0C1B"), s.pale, 1.3);
  s.bevel("M25 56Q23 40 39 40L70 40Q78 41 79 49C64 41 43 43 25 56Z", linear(c, 43, 39, 1, 14, "#B8D4FF63", "#FFFFFF00"));
  c.restore();
  for (const x of [44, 51, 58]) oval(c, x, 82, 1.6, 1.6, s.shadow);
}

function prism(c: Context, s: Surface, p: BotPose) {
  s.body("M41 13C45 3 53 3 57 13L66 32Q68 36 74 38L89 44C99 48 98 56 88 60L73 66Q68 68 65 74L57 89C53 97 45 96 41 88L34 74Q31 68 25 66L10 59C2 55 1 48 10 44L26 37Q32 35 34 29Z", 30, 29, 72);
  s.bevel("M7 48C16 41 31 49 42 31Q48 21 48 7C41 9 38 31 28 36L10 44Q8 45 7 48Z",
    linear(c, 18, 47, 30, -39, "#94EFFF", s.bright, "#FFFFFF"));
  paint(c, "M7 57C18 62 32 58 43 70C48 76 48 85 51 94C42 95 36 75 30 69C24 64 13 63 7 57Z",
    s.flat ? s.shadow : linear(c, 25, 58, 15, 33, s.shadow, s.base, "#71D6FF"));
  s.bevel("M52 94C57 80 63 68 74 64L91 58Q97 54 94 48C83 63 61 44 52 94Z",
    linear(c, 65, 48, 10, 33, "#FFFFFF20", "#DCF8FFAD", s.shadow));
  joint(c, 63, 37, gain(p.flutter, .22));
  paint(c, "M82 6Q84 6 85 13Q86 18 93 20Q99 22 93 24Q86 25 84 32Q82 38 80 31Q79 25 72 24Q66 22 72 20Q79 18 80 11Z",
    s.flat ? s.bright : linear(c, 75, 11, 11, 20, s.pale, s.base, s.bright), s.rim);
  c.restore();
}

function cloud(c: Context, s: Surface, p: BotPose) {
  joint(c, 54, 59, gain(p.flutter, .17));
  oval(c, 77, 84, 7.5, 7.5, s.flat ? s.base : light(c, 74, 80, 13, "#FFFFFF", s.base, s.shadow));
  oval(c, 91, 76, 3.6, 3.6, s.base);
  c.restore();
  s.body("M8 53C8 40 17 31 29 31C41 5 76 8 81 34C101 39 101 68 82 74C78 76 73 77 66 76C52 89 34 84 28 79C13 81 1 66 8 53Z", 39, 21, 68);
  s.bevel("M9 60C5 47 14 31 30 31C31 29 33 26 35 24C31 37 36 41 38 44C23 36 12 46 9 60Z",
    linear(c, 17, 33, 7, 16, "#FFFFFFE0", "#FFFFFF55", "#FFFFFF00"));
  s.bevel("M31 35C34 14 68 5 78 34C68 18 43 17 31 35Z",
    linear(c, 32, 16, 24, 18, "#FFFFFFCC", "#FFFFFF00"));
  s.bevel("M78 34C90 34 99 45 95 58C92 44 80 42 73 45Z",
    linear(c, 80, 34, 3, 13, "#FFFFFFBF", "#FFFFFF00"));
  s.bevel("M28 79C36 79 40 76 44 73C54 79 69 75 73 68C69 82 45 89 28 79Z",
    linear(c, 55, 71, 0, 13, "#FFFFFF00", "#FFFFFF55", s.base));
}

const bodies = { visor: bubble, pod: seed, halo: planet, neko: cat, core: whale, cube: rover, prism, nimbus: cloud };

// Centre, half eye separation, resting roll. Body silhouettes differ enough
// that applying one screen-space face box makes the small ones look off-axis.
const anchors: Record<BotLook["shape"], [number, number, number, number]> = {
  visor: [63, 47, 9.8, -.30],
  pod: [52, 60, 12, -.055],
  halo: [49, 44, 11, -.15],
  neko: [50, 53, 14, 0],
  core: [68, 45, 10, -.04],
  cube: [52, 56, 12, 0],
  prism: [49, 51, 11, 0],
  nimbus: [54, 53, 12, -.09],
};

function face(c: Context, look: BotLook, s: Surface, mood: BotMood, p: BotPose, size: number) {
  const [x, y, gap, angle] = anchors[look.shape];
  const lit = look.shape === "cube" || dark(s.base);
  const ink = lit ? "#F5FDFF" : mix(s.deep, "#090B22", .6);
  const color = mood === "error" ? (lit ? "#FF9AA3" : "#811635") : ink;
  const tiny = size < 28;
  c.save();
  c.translate(x, y);
  c.rotate(angle);
  c.translate(p.gaze, p.pitch);
  c.lineCap = "round";
  c.lineWidth = tiny ? 6.5 : 5.3;
  for (const side of [-1, 1]) {
    c.save();
    c.translate(gap * side, 0);
    if (lit && !tiny && !s.flat) {
      const glow = look.shape === "cube" ? "#FFC05855" : "#5FDFFF55";
      oval(c, 0, 0, 13, 14, light(c, 0, 0, 13, glow, "#FFFFFF00"));
    }
    c.scale(1, p.blink);
    c.fillStyle = c.strokeStyle = color;
    c.beginPath();
    if (mood === "happy" || (mood === "idle" && look.eyes === "smile")) {
      c.moveTo(-6, 2);
      c.bezierCurveTo(-4, -6.5, 4, -6.5, 6, 2);
      c.stroke();
    } else if (mood === "error") {
      c.moveTo(-4.6, -5);
      c.lineTo(4.6, 5);
      c.moveTo(4.6, -5);
      c.lineTo(-4.6, 5);
      c.stroke();
    } else if (mood === "working") {
      c.rotate(-side * .19);
      c.roundRect(-6, -3.8, 12, 8.1, [2, 2, 4, 4]);
      c.fill();
    } else if (mood === "waiting") {
      oval(c, 0, 0, 6.7, 9.8, ink);
      oval(c, -.9, -2.5, 3.1, 3.7, lit ? s.deep : "#FFFFFF");
    } else if (mood === "thinking") {
      const h = side === 1 ? 7.6 : 4.4;
      c.roundRect(-5.4, -h, 10.8, 2 * h, 5.4);
      c.fill();
    } else if (look.shape === "visor" && look.eyes === "cyber") {
      oval(c, 0, 0, 6.2, 11.8, color);
    } else if (mood === "idle" && look.eyes === "spark") {
      paint(c, "M0 -11C3 -11 1 -3 9 0C2 3 3 11 0 11C-3 11 -2 3 -9 0C-1 -3 -3 -11 0 -11Z", color);
    } else if (mood === "idle" && look.eyes === "orbit") {
      oval(c, 0, 0, 6.3, 7.8, color);
      if (!tiny) oval(c, -1.6, -2.4, 2.2, 2.4, lit ? s.deep : "#FFFFFF");
    } else {
      const h = look.eyes === "cyber" ? 9.8 : 9;
      const w = tiny ? 5.5 : look.eyes === "cyber" ? 4 : 4.9;
      c.roundRect(-w, -h, w * 2, h * 2, w);
      c.fill();
    }
    c.restore();
  }
  if (mood === "speaking") {
    c.translate(0, look.shape === "visor" ? 14 : 9);
    c.scale(1, p.voice);
    oval(c, 0, 0, 4.1, 4, color);
  } else if (look.shape === "neko") {
    paint(c, "M-4 13Q0 11 4 13Q0 20 -4 13Z", ink);
  }
  c.restore();
}

export function drawBot(c: Context, size: number, look: BotLook, mood: BotMood, pose: BotPose, night: boolean) {
  if (!(size > 0)) return;
  c.save();
  c.scale(size / 100, size / 100);
  c.lineJoin = "round";
  c.translate(0, pose.lift);
  joint(c, 50, 55, pose.roll);
  const finish = surface(c, look, night, size);
  bodies[look.shape](c, finish, pose);
  face(c, look, finish, mood, pose, size);
  c.restore();
  c.restore();
}
