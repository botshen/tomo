import { Canvas, colorScheme, token, type CanvasRenderingContext2D } from "nsh";

type Context = CanvasRenderingContext2D;

// The small observatory and the swifts keep their proportions on resize.
function observatory(c: Context, w: number, h: number, night: boolean) {
  if (w < 570) return;
  c.save();
  c.translate(w * 0.068, h * 146 / 340);
  const scale = Math.min(1.14, w / 890);
  c.scale(scale, scale);
  const ink = night ? "#242942" : "#667A9C";
  c.fillStyle = ink;
  c.fillRect(-10, -13, 20, 15);
  c.fillRect(-17, -6, 8, 8);
  c.beginPath();
  c.arc(0, -13, 10, Math.PI, Math.PI * 2);
  c.fill();
  c.save();
  c.translate(1, -15);
  c.rotate(-0.88);
  c.fillRect(3, -1.25, 10, 2.5);
  c.fillRect(13, -1.8, 1.5, 3.6);
  c.restore();
  c.fillStyle = night ? "#FFDC94" : "#FFF2D8";
  for (const x of [-6, -1, 4]) c.fillRect(x, -9, 2, 4.5);
  c.fillStyle = night ? "#71697D" : "#A5ABBD";
  c.fillRect(-11, -14, 22, 1.25);
  c.fillStyle = ink;
  for (const [x, y, h] of [[-27, -1, 16], [-22, 0, 11], [17, 1, 9]]) {
    c.beginPath();
    c.moveTo(x - 3.5, y);
    c.lineTo(x, y - h);
    c.lineTo(x + 3.5, y);
    c.fill();
  }
  c.restore();
}

// Draw just once per size and appearance. All paths use local coordinates.
// There is no full-window filter, frame callback or bitmap cache to update.
function scene(c: Context, w: number, h: number, night: boolean, paper = token("background").slice(0, 7)) {
  if (!w || !h) return;
  const x = w * 0.79, y = h * 0.28;
  const sky = c.createLinearGradient(0, 0, 0, h);
  sky.addColorStop(0, night ? "#141B36" : "#CCD9F0");
  sky.addColorStop(0.32, night ? "#404769" : "#FAEBDD");
  sky.addColorStop(0.55, night ? "#AB727C" : "#FFD8B5");
  sky.addColorStop(1, paper);
  c.fillStyle = sky;
  c.fillRect(0, 0, w, h);

  const radius = Math.min(23, w * 0.032);
  const glow = c.createRadialGradient(x, y, radius, x, y, Math.min(w * 0.31, 360));
  glow.addColorStop(0, night ? "rgba(212,224,255,.19)" : "rgba(255,218,158,.82)");
  glow.addColorStop(1, night ? "rgba(215,233,255,0)" : "rgba(255,199,152,0)");
  c.fillStyle = glow;
  c.fillRect(0, 0, w, h);
  c.beginPath();
  c.arc(x, y, radius, 0, Math.PI * 2);
  c.fillStyle = night ? "#FFF8E4" : "#FFFBED";
  c.fill();

  if (night) {
    c.fillStyle = "rgba(238,243,255,.62)";
    for (let i = 1; i < 54; i++) {
      const sx = ((i * 0.618) % 1) * w;
      if (Math.abs(sx - w / 2) < 118) continue;
      const r = i % 7 === 0 ? 1.6 : 1;
      c.fillRect(sx, ((i * i * 0.137) % 1) * y, r, r);
    }
  } else {
    // Thin streaks of sunlit clouds break up the sky at the edges.
    c.fillStyle = "rgba(255,252,244,0.38)";
    for (const [cx, cy, width] of [[0.02, 76, 0.13], [0.68, 107, 0.13], [0.84, 63, 0.1]]) {
      const a = w * cx, b = w * width;
      c.beginPath();
      c.moveTo(a, cy);
      c.quadraticCurveTo(a + b * 0.42, cy - 6, a + b, cy - 1);
      c.quadraticCurveTo(a + b * 0.6, cy + 1, a, cy);
      c.fill();
    }
  }

  c.save();
  c.scale(w / 1000, h / 340);
  function ridge(points: number[], top: string, base: string) {
    const fill = c.createLinearGradient(0, points[1] - 16, 0, 245);
    fill.addColorStop(0, top);
    fill.addColorStop(1, base);
    c.beginPath();
    c.moveTo(0, 340);
    for (let i = 0; i < points.length; i += 2) {
      const x = points[i], y = points[i + 1];
      if (i > 0) {
        const from = points[i - 2], level = points[i - 1];
        // A small deterministic change in angle keeps each range distinct.
        c.lineTo(from + (x - from) * 0.39, level + (y - level) * 0.4 + (i % 6) - 2);
        c.lineTo(from + (x - from) * 0.64, level + (y - level) * 0.7 - 1);
      }
      c.lineTo(x, y);
    }
    c.lineTo(1000, 340);
    c.closePath();
    c.fillStyle = fill;
    c.fill();
  }
  ridge([0, 114, 49, 121, 94, 98, 112, 104, 145, 91, 183, 115, 212, 123, 238, 141,
    297, 119, 354, 141, 385, 137, 465, 160, 540, 145, 578, 150, 645, 125, 686, 132,
    704, 126, 756, 139, 822, 113, 859, 117, 917, 77, 945, 90, 963, 82, 1000, 93],
    night ? "#535777" : "#C5C5DA", night ? "#A76F80" : "#FEE1CA");
  ridge([0, 107, 29, 116, 86, 146, 121, 131, 170, 147, 197, 137, 267, 169, 322, 154,
    409, 178, 557, 186, 622, 157, 698, 168, 768, 142, 835, 155, 911, 116, 944, 124, 1000, 97],
    night ? "#343B5A" : "#9BA4C1", night ? "#817188" : "#F4E3DB");
  ridge([0, 130, 43, 144, 60, 145, 85, 146, 109, 160, 147, 165, 189, 189, 247, 185,
    342, 214, 679, 210, 799, 189, 852, 169, 882, 171, 934, 148, 967, 153, 1000, 133],
    night ? "#242C49" : "#697EA5", night ? "#5A5371" : "#DFDFE8");
  ridge([0, 158, 39, 170, 65, 187, 113, 201, 251, 240, 555, 262, 832, 218, 909, 194,
    951, 189, 975, 174, 1000, 166],
    night ? "#141B31" : "#435980", night ? "#242D4A" : "#9BAFCE");
  c.restore();
  observatory(c, w, h, night);

  c.lineWidth = 1.35;
  c.strokeStyle = night ? "#E5E6FF" : "#455779";
  for (const [px, py, size] of [[0.19, 0.19, 9], [0.225, 0.158, 5], [0.247, 0.212, 6]]) {
    const a = w * px, b = h * py;
    c.beginPath();
    c.moveTo(a - size, b - 3);
    c.bezierCurveTo(a - size / 2, b - 3, a - 1, b - 1, a, b + 1);
    c.bezierCurveTo(a + 1, b - 1, a + size / 2, b - 4, a + size, b - 5);
    c.stroke();
  }
  const mist = c.createLinearGradient(0, h * 0.46, 0, h);
  mist.addColorStop(0, paper + "00");
  mist.addColorStop(0.72, paper + "ED");
  mist.addColorStop(1, paper);
  c.fillStyle = mist;
  c.fillRect(0, h * 0.46, w, h * 0.54);
}

export function Horizon(props: { height: () => number }) {
  return (
    <Canvas style={{ width: "100%", height: props.height(), position: "absolute", top: 0, left: 0, pointerEvents: "none" }}
      draw={(c, size) => scene(c, size.width, size.height, colorScheme() === "dark")} />
  );
}

// Use the actual home artwork at a fixed scale so both appearances can be
// compared without changing the live window or mounting extra copies of Home.
export function AppearancePreview(props: { scheme: "system" | "light" | "dark" }) {
  return <Canvas class="flex-1 w-full" style={{ pointerEvents: "none" }} draw={(c, {width, height}) => {
    if (!width || !height) return;
    const preview = (dark: boolean) => {
      const surface = dark ? "#191B21" : "#FAFAFC";
      c.save();
      c.scale(width / 640, height / 350);
      c.fillStyle = surface;
      c.fillRect(0, 0, 640, 350);
      scene(c, 640, 312, dark, surface);
      c.fillStyle = dark ? "#343743" : "#FFFFFF";
      c.strokeStyle = dark ? "#535766" : "#DADCE3";
      c.lineWidth = 3;
      c.beginPath();
      c.roundRect(74, 231, 492, 80, 21);
      c.fill();
      c.stroke();
      c.fillStyle = dark ? "#969BAE" : "#B6BAC8";
      c.beginPath();
      c.roundRect(98, 254, 158, 8, 4);
      c.fill();
      c.fillStyle = dark ? "#E4E5EE" : "#333642";
      c.beginPath();
      c.arc(533, 280, 16, 0, Math.PI * 2);
      c.fill();
      c.restore();
    };
    preview(props.scheme === "dark");
    if (props.scheme === "system") {
      c.save();
      c.beginPath();
      c.rect(width / 2, 0, width / 2, height);
      c.clip();
      preview(true);
      c.restore();
    }
  }} />;
}
