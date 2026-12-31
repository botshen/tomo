import { expect, open, test } from "nsh/test";

test("renders Chinese UI, spawns a child sub-thread card, navigates in & back, and creates a group", async () => {
  const app = await open("./App.tsx");
  expect(app.texts()).toContain("Tomo");
  expect(app.texts()).toContain("欢迎小队");

  // 1. Spawn a child sub-thread for tomo-spark directly from the main group
  await app.press("⚡ 唤起子区");
  expect(app.texts()).toContain("tomo-spark 子区");
  expect(app.texts()).toContain("进入单聊 ›");

  // 2. Click the sub-thread card in the main chat to enter tomo-spark's independent direct chat
  await app.press("tomo-spark 子区 >> nth=1");
  expect(app.texts()).toContain("← 返回主群");

  // 3. Navigate back to parent group
  await app.press("← 返回主群");
  expect(app.texts()).toContain("欢迎小队");

  // 4. Open grouped picker and create a new group
  await app.press("发起 AI 群聊");
  await app.press("Codex (默认)");
  await app.press("Claude Sonnet");
  await app.press("创建群聊");
  expect(app.texts()).toContain("Codex (默认)、Claude Sonnet");

  // 5. Switch to English
  await app.press("Switch Language");
  expect(app.texts()).toContain("+ New Group");
});
