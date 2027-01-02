import type { AnimatedNode, CanvasNumber } from "nsh";
import type { BotMood } from "../botAppearance";

// One native clock per moving portrait. Each channel has its own timing;
// the last key doubles as the static / reduced-motion pose for that state.
type Joint = "gaze" | "pitch" | "roll" | "lift" | "blink" | "voice" | "flutter";
export type BotPose = Record<Joint, CanvasNumber>;
type Track = [number, number][];
type Clip = { duration: number } & Partial<Record<Joint, Track>>;

export const clips: Record<BotMood, Clip> = {
  idle: {
    duration: 1530,
    gaze: [[0, 0], [240, 3.5], [760, 3.5], [1090, 0]],
    roll: [[0, 0], [380, .07], [1050, 0]],
    lift: [[0, 0], [490, -3], [1350, 0]],
    blink: [[0, 1], [490, 1], [570, .12], [680, 1]],
    flutter: [[0, 0], [320, 1], [630, -.5], [960, .42], [1530, 0]],
  },
  thinking: {
    duration: 2040,
    gaze: [[0, 0], [260, -4], [850, -4], [1060, 4], [1700, 4], [2040, 2]],
    pitch: [[0, 0], [340, -4], [940, -3], [1200, -4], [2040, -2]],
    roll: [[0, 0], [530, -.11], [900, -.11], [1520, .14], [2040, .07]],
    lift: [[0, 0], [780, -2.8], [1970, 0]],
    blink: [[0, 1], [855, 1], [940, .18], [1040, 1]],
    flutter: [[0, 0], [580, -.6], [1410, .68], [1960, 0]],
  },
  working: {
    duration: 1260,
    gaze: [[0, 0], [210, -4], [500, 4], [640, -4], [970, 4], [1220, 0]],
    pitch: [[0, 0], [240, 2.5], [540, 1], [760, 3], [1260, 1]],
    lift: [[0, 0], [200, 2], [410, -.5], [650, 2], [860, -.5], [1050, 2], [1260, 0]],
    flutter: [[0, 0], [260, .7], [420, -.65], [760, .7], [920, -.65], [1260, 0]],
  },
  speaking: {
    duration: 1540,
    voice: [[0, .4], [130, 1.1], [265, .42], [405, .86], [510, .27], [620, 1.3], [810, .28],
      [890, .76], [1030, .26], [1200, 1.3], [1360, .48], [1540, .8]],
    roll: [[0, 0], [380, .06], [1090, -.07], [1540, 0]],
    lift: [[0, 0], [350, -3], [620, .8], [1020, -2], [1540, 0]],
    blink: [[0, 1], [630, 1], [710, .16], [830, 1]],
    flutter: [[0, 0], [160, .65], [450, -.4], [860, .68], [1190, -.3], [1540, 0]],
  },
  waiting: {
    duration: 1360,
    pitch: [[0, 0], [200, -2], [550, 0]],
    lift: [[0, 0], [130, 2], [360, -4], [630, .7], [800, -1], [1060, 0]],
    roll: [[0, 0], [450, .06], [1050, -.11]],
    blink: [[0, 1], [100, .14], [240, 1], [850, 1], [920, .15], [1040, 1]],
    flutter: [[0, 0], [245, -.7], [460, 1], [760, -.4], [1360, 0]],
  },
  happy: {
    duration: 1090,
    lift: [[0, 0], [140, 2.8], [350, -4.5], [560, 1.6], [775, -2], [1090, 0]],
    roll: [[0, 0], [180, -.1], [430, .12], [720, -.07], [1090, 0]],
    flutter: [[0, 0], [205, -.7], [410, 1], [605, -.45], [820, .7], [1090, 0]],
  },
  error: {
    duration: 960,
    gaze: [[0, 0], [145, -3], [310, 3], [455, -2], [630, 2], [880, 0]],
    roll: [[0, 0], [180, -.1], [350, .11], [505, -.08], [670, .07], [960, -.06]],
    lift: [[0, 0], [320, -1], [720, 2]],
    flutter: [[0, 0], [350, -.48], [870, .35]],
  },
};

export function botPose(mood: BotMood, time?: AnimatedNode): BotPose {
  const clip = clips[mood];
  function joint(name: Joint, fallback = 0) {
    const keys = clip[name];
    if (!keys) return fallback;
    if (!time) return keys[keys.length - 1][1];
    return time.interpolate({
      inputRange: keys.map(k => k[0]),
      outputRange: keys.map(k => k[1]),
      easing: "easeInOut",
    });
  }
  return {
    gaze: joint("gaze"), pitch: joint("pitch"), roll: joint("roll"), lift: joint("lift"),
    blink: joint("blink", 1), voice: joint("voice", 1), flutter: joint("flutter"),
  };
}
