import { expect, open, test } from "nsh/test";

test("starts with zero built-in agents/rooms, lets user create agents, then create group and spawn sub-thread", async () => {
  const app = await open("./App.tsx", { width: 1200, height: 800 });
  expect(app.texts()).toContain("Tomo");
  expect(app.texts()).toContain("开始你的第一个 AI 群聊");

  // 1. Create first agent (Codex)
  await app.press("① 创建智能体");
  expect(app.texts()).toContain("新建智能体");
  await app.press("创建");

  // 2. Open Agents roster and create second agent (Gemini Neon)
  await app.press("智能体");
  expect(app.texts()).toContain("团队成员 · 1");
  await app.press("+ 新建智能体");
  await app.press("Antigravity (agy)");
  await app.press("创建");
  expect(app.texts()).toContain("团队成员 · 2");

  // 3. Create group from the two user-created agents
  await app.press("发起群聊 / 单聊");
  await app.press("codex");
  await app.press("gemini-4-neon");
  await app.press("发起会话");
  expect(app.texts()).toContain("codex、gemini-4-neon");

  // 4. Spawn sub-thread card and navigate in & back
  await app.press("⚡ 唤起子区");
  expect(app.texts()).toContain("gemini-4-neon 子区");
  await app.press("gemini-4-neon 子区 >> nth=1");
  expect(app.texts()).toContain("← 返回主群");
  await app.press("← 返回主群");

  // 5. Toggle language to English
  await app.press("Switch Language");
  expect(app.texts()).toContain("Agents");
});
