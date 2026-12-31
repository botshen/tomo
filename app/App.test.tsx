import { expect, open, test } from "nsh/test";

test("renders Chinese UI by default, switches to English, and creates an AI group", async () => {
  const app = await open("./App.tsx");
  expect(app.texts()).toContain("Tomo");
  expect(app.texts()).toContain("欢迎小队");

  // Open grouped picker (Chinese)
  await app.press("发起 AI 群聊");
  expect(app.texts()).toContain("发起 AI 群聊");
  expect(app.texts()).toContain("Codex CLI");

  await app.press("Codex (默认)");
  await app.press("Claude Sonnet");
  await app.press("创建群聊");

  expect(app.texts()).toContain("Codex (默认)、Claude Sonnet");

  // Toggle bilingual switch to English
  await app.press("Switch Language");
  expect(app.texts()).toContain("+ New Group");
});
