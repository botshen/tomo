import { expect, open, test } from "nsh/test";

test("starts with zero built-in agents/rooms, lets user create agents, then address any group member", async () => {
  const app = await open("./App.tsx", { width: 1200, height: 800 });
  expect(app.texts()).toContain("Tomo");
  expect(app.texts()).toContain("开始你的第一个会话");

  // 1. Create first agent (Codex)
  await app.press("创建智能体");
  expect(app.texts()).toContain("新建智能体");
  await app.press("创建");

  expect(app.shows("选择成员")).toBe(true);
  expect(app.shows("创建智能体")).toBe(false);
  // 2. Open Agents roster and create second agent (Gemini Neon)
  expect(app.shows("智能体")).toBe(false);
  expect(app.shows("模型服务")).toBe(false);
  await app.press("全局设置");
  await app.press("智能体");
  expect(app.texts()).toContain("团队成员 · 1");
  await app.press("+ 新建智能体");
  await app.press("Antigravity (agy)");
  await app.press("创建");
  expect(app.texts()).toContain("团队成员 · 2");

  await app.press("关闭设置");

  // 3. Create group from the two user-created agents
  await app.press("新建会话");
  await app.press("codex");
  await app.press("gemini-4-neon");
  await app.press("发起会话");
  expect(app.texts()).toContain("codex、gemini-4-neon");

  await app.press("会话设置");
  expect(app.texts()).toContain("工作目录");
  expect(app.texts()).toContain("选择…");
  await app.press("取消");

  // 4. Conversation members can be addressed directly without an extra chat.
  expect(app.texts().includes("⚡ 唤起子区")).toBe(false);
  await app.press("选择收件人");
  await app.press("发送到 gemini-4-neon");
  expect(app.texts()).toContain("gemini-4-neon");

  // 5. Clicking dimmed backdrop dismisses open modals
  await app.press("全局设置");
  await app.press("模型服务");
  expect(app.shows("添加模型来源")).toBe(true);
  // Click outside the modal and below the native window controls.
  await app.press("id:dialog-backdrop", { position: { x: 26, y: 125 } });
  await app.waitUntil(() => !app.shows("id:global-settings"));
  expect(app.shows("模型服务")).toBe(false);

  // 6. Toggle language to English
  await app.press("全局设置");
  await app.press("English");
  expect(app.texts()).toContain("Agents");
});

test("creating a missing agent from a group keeps the title and previous selection", async () => {
  const app = await open("./App.tsx", { width: 1024, height: 740 });
  await app.press("创建智能体");
  await app.press("创建");
  await app.press("选择成员");
  await app.type("会话名称（可选，留空自动命名）", "双人讨论");
  await app.press("codex");
  await app.press("+ 新建智能体");
  await app.press("取消");
  await app.waitFor("已选 1 位");
  await app.press("+ 新建智能体");
  await app.press("Antigravity (agy)");
  await app.press("创建");
  await app.waitFor("已选 2 位");
  await app.press("发起会话");
  expect(app.shows("双人讨论")).toBe(true);
  await app.press("选择收件人");
  expect(app.shows("发送到 gemini-4-neon")).toBe(true);
  expect(app.shows("发送到 codex")).toBe(true);
});
