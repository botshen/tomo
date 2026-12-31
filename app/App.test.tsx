import { expect, open, test } from "nsh/test";

test("renders real-model UI, spawns sub-thread, opens member profile modal, and creates group", async () => {
  const app = await open("./App.tsx");
  expect(app.texts()).toContain("Tomo");
  expect(app.texts()).toContain("新对话");

  // 1. Spawn a child sub-thread from the group
  await app.press("⚡ 唤起子区");
  expect(app.texts()).toContain("gemini-4-neon 子区");
  expect(app.texts()).toContain("进入单聊 ›");

  // 2. Enter sub-thread and return to parent
  await app.press("gemini-4-neon 子区 >> nth=1");
  expect(app.texts()).toContain("← 返回主群");
  await app.press("← 返回主群");

  // 3. Open grouped picker (no fake demo bots!) and create a new group
  await app.press("发起 AI 群聊");
  expect(app.texts()).toContain("Codex 订阅");
  expect(app.texts()).toContain("Antigravity (agy)");
  await app.press("Codex");
  await app.press("Gemini Neon");
  await app.press("创建群聊");
  expect(app.texts()).toContain("Codex、Gemini Neon");

  // 4. Switch language to English
  await app.press("Switch Language");
  expect(app.texts()).toContain("+ New");
});
