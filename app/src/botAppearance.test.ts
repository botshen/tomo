import { expect, test } from "nsh/test";
import {
  BOT_COLORS, BOT_EYES, BOT_PRESETS, BOT_SHAPES, encodeBotGlyph, randomBotLook, resolveBotLook,
  type BotMood,
} from "./botAppearance";
import { memberMood, messageMood } from "./botMood";
import { botPose, clips } from "./ui/botMotion";
import type { Message, Room, RunSummary } from "./types";

test("saved Studio IDs, the old palettes and unversioned glyphs retain their identities", () => {
  const legacy = ["#1B1C22", "#10B981", "#9A8DC2", "#F43F5E", "#5C9BB0", "#F59E0B", "#3B4774", "#52525B"];
  for (const [index, p] of BOT_PRESETS.entries()) {
    const glyph = encodeBotGlyph(p.look);
    expect(glyph).toBe("v2:studio:" + p.id);
    expect(resolveBotLook(glyph, legacy[index], "renamed")).toEqual(p.look);
    const old = encodeBotGlyph({ ...p.look, presetId: undefined });
    expect(resolveBotLook(old, legacy[index])).toEqual(p.look);
  }
  const look = resolveBotLook("◉", "#10B981", "Tomo");
  expect(resolveBotLook("◉", "#10B981", "Tomo")).toEqual(look);
  expect(resolveBotLook("v2:studio:unknown").presetId).toBeTruthy();
  expect(resolveBotLook("v1:unknown:unknown:bad", "#oops")).toMatchObject({
    color: "#1B1C22", shape: "visor", eyes: "classic", finish: "3d",
  });
});

test("every selectable custom combination round-trips without reverting to a preset", () => {
  for (const shape of BOT_SHAPES) for (const eyes of BOT_EYES) for (const color of BOT_COLORS) {
    for (const finish of ["2d", "3d"] as const) {
      const look = { shape: shape.id, eyes: eyes.id, color: color.hex, finish };
      expect(resolveBotLook(encodeBotGlyph(look), color.hex)).toEqual(look);
    }
  }
  for (const { look } of BOT_PRESETS) {
    const roll = randomBotLook(look);
    expect(roll.shape).not.toBe(look.shape);
    expect(roll.color).not.toBe(look.color);
    expect(resolveBotLook(encodeBotGlyph(roll), roll.color)).toEqual(roll);
  }
});

test("avatar expressions follow the active turn and never borrow another run's status", () => {
  const m: Message = { id: "a", author_kind: "bot", author_name: "Tide", member_id: "m",
    room_id: "r", run_id: "now", status: "streaming", content: "", created_at: "" };
  const run: RunSummary = { id: "now", room_id: "r", root_id: "now", alias: "Tide", member_id: "m",
    title: "", status: "waiting_input", step: 1, auto_resume: false };
  const room: Room = { id: "r", title: "", members: [], status: "working", kind: "direct",
    active_runs: [run], handoff_budget: 0, team_mode: "invited", updated_at: "" };
  expect(messageMood(m)).toBe("thinking");
  expect(messageMood({ ...m, content: "hello" })).toBe("speaking");
  expect(messageMood({ ...m, content: "hello", stage: "正在执行 ls" })).toBe("working");
  expect(messageMood(m, room)).toBe("waiting");
  expect(messageMood({ ...m, run_id: "other" }, room)).toBe("thinking");
  expect(messageMood({ ...m, status: "done" }, room)).toBe("idle");
  expect(messageMood({ ...m, status: "error" }, room)).toBe("error");
  expect(memberMood("m", [], room)).toBe("waiting");
  expect(memberMood("other", [], room)).toBe("idle");
  run.status = "waiting_children";
  expect(memberMood("m", [m], room)).toBe("working");
  run.status = "running";
  expect(memberMood("m", [{ ...m, status: "error", run_id: "old" }], room)).toBe("thinking");
});

test("every motion track ends at its static pose within a finite clip", () => {
  for (const mood of Object.keys(clips) as BotMood[]) {
    const clip = clips[mood];
    const pose = botPose(mood);
    for (const joint of Object.keys(pose) as (keyof typeof pose)[]) {
      const keys = clip[joint];
      if (!keys) continue;
      let last = -1;
      for (const [time] of keys) {
        expect(time).toBeGreaterThan(last);
        expect(time).toBeLessThanOrEqual(clip.duration);
        last = time;
      }
      expect(pose[joint]).toBe(keys.at(-1)![1]);
    }
    expect(pose.blink).toBe(1);
  }
});
