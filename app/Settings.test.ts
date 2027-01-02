import { expect, open, test } from "nsh/test";
import { FALLBACK_CATALOG } from "./src/api";

const provider = {
  id: "source_a", name: "Orbit", base_url: "https://orbit.example/v1",
  api_key: "saved-fixture", models: ["small", "large"],
};
const bot = {
  id: "a", name: "Nova", engine: "openai", model: "small", endpoint_id: provider.id,
  avatar_color: "#7988AA", avatar_glyph: "v2:studio:indigo-prism",
};
const room = {
  id: "chat", title: "项目评审", kind: "direct", status: "idle", members: [{...bot, alias: bot.name}],
  updated_at: "2026-12-31T12:00:00Z",
};

async function client({ separateLocale = false, refreshDelay = 0, manualClock = false } = {}) {
  const app = await open("./Dev.tsx", {
    width: 1180, height: 780, platform: "macos",
    clock: manualClock ? { time: Date.parse(room.updated_at) } : undefined,
    network: {
      "GET */api/danger-mode": { body: { enabled: true } },
      "PATCH */api/danger-mode": req => ({ body: JSON.parse(req.body!) }),
      "GET */api/health": { body: { ok: true, profile: "dev" } },
      "GET */api/config": { body: { config: {locale: "zh", openai_endpoints: [provider]}, clis: [], locale_update: separateLocale } },
      "PUT */api/config/locale": {body: {locale: "en"}, delay: 900},
      "PUT */api/config": request => {
        const config = JSON.parse(request.body!);
        const items = config.openai_endpoints.map((ep: typeof provider) => ({
          ...FALLBACK_CATALOG[0], id: ep.id, endpoint_id: ep.id, engine: "openai",
          engine_label: ep.name, model: ep.models[0],
        }));
        return { body: { config, items: [...FALLBACK_CATALOG, ...items] } };
      },
      "GET */api/agents": { body: { agents: [bot] } },
      "PATCH */api/agents/a": req => ({ body: { agent: { ...bot, ...JSON.parse(req.body!) } } }),
      "GET */api/catalog": { body: { items: FALLBACK_CATALOG } },
      "GET */api/clis": { body: { clis: [{label: "Codex CLI", binary: "codex", available: true}] } },
      "POST */api/catalog/refresh": { body: { items: FALLBACK_CATALOG }, delay: refreshDelay },
      "POST */api/providers/probe": {body: {models: ["new", "new", "small"]}, delay: 120},
      "GET */api/terminals*": { body: {terminals: []} },
      "GET */api/events*": {
        body: "data: " + JSON.stringify({ type: "snapshot", room_id: room.id, rooms: [room], messages: [] }) + "\n\n",
        headers: { "content-type": "text/event-stream" }, open: true,
      },
    },
  });
  await app.waitFor("发消息给 项目评审…");
  return app;
}

test("settings center opens above the composer, limits shortcuts and keeps the draft", async () => {
  const app = await client();
  const field = "发消息给 项目评审…";
  await app.type(field, "先保留这段话");
  await app.keyboard.press("mod+,");
  await app.waitFor("id:global-settings");
  expect(app.layout("id:global-settings")!.width).toBeGreaterThan(800);
  await app.keyboard.press("mod+shift+h");
  await app.press("深色");
  expect(app.storage()["dev.tomo.appearance"]).toBe("dark");
  expect(app.storage()["tomo.appearance"]).toBe(undefined);
  await app.press("本机运行时");
  await app.press("刷新");
  await app.waitFor("Codex CLI");
  await app.keyboard.press("escape");
  await app.waitFor("id:global-settings", {state: "gone"});
  expect(app.value(field)).toBe("先保留这段话");
  expect(app.requests().some(r => r.method === "PUT")).toBe(false);
});

test("settings center keeps edits across tabs and resizing and asks before discarding", async () => {
  const app = await client();
  await app.press("全局设置");
  await app.press("智能体");
  await app.press("编辑智能体 · Nova");
  const agent = "label:名称";
  await app.clear(agent);
  await app.type(agent, "北辰");
  await app.press("模型服务");
  await app.press("添加模型来源");
  const name = "例如 DeepSeek 或 OpenRouter";
  await app.type(name, "新来源");
  await app.setViewport(410, 590);
  expect(app.layout("id:global-settings")!.width).toBeLessThan(410);
  await app.press("智能体");
  expect(app.value(agent)).toBe("北辰");
  expect(app.layout("id:save-profile")!.y).toBeLessThan(570);
  await app.press("模型服务");
  expect(app.value(name)).toBe("新来源");
  await app.press("关闭设置");
  expect(app.dialogs().at(-1)?.title).toBe("放弃未保存的更改？");
  expect(app.value(name)).toBe("新来源");
  app.onDialog(() => "放弃更改");
  await app.press("关闭设置");
  await app.waitFor("id:global-settings", {state: "gone"});
  expect(app.requests().some(r => r.method === "PUT")).toBe(false);
}, 15000);

test("settings center edits providers in place and never sends a stored key to a new address", async () => {
  const app = await client();
  await app.press("全局设置");
  await app.press("模型服务");
  await app.press("编辑 Orbit");
  expect(app.value("API Key")).toBe("");
  await app.press("自动探测");
  await app.waitFor("找到 2 个模型");
  await app.press("保存来源");
  await app.waitFor("已保存并刷新模型列表");
  const bodies = (path: string) => app.requests()
    .filter(r => r.url.endsWith(path) && r.method !== "GET")
    .map(r => JSON.parse(r.body!));
  expect(bodies("/config")[0].openai_endpoints).toEqual([{...provider, models: ["new", "small"]}]);
  await app.press("编辑 Orbit");
  const url = "Base URL（如 https://api.deepseek.com/v1）";
  await app.clear(url);
  await app.type(url, "https://other.example/v1");
  expect(app.enabled("保存来源")).toBe(false);
  await app.press("自动探测");
  await app.waitFor("找到 2 个模型");
  const probes = bodies("/providers/probe");
  expect(probes[0].api_key).toBe(provider.api_key);
  expect(probes[1].api_key || "").toBe("");
  await app.type("API Key", "next-fixture");
  await app.press("保存来源");
  await app.waitFor("已保存并刷新模型列表");
  expect(bodies("/config")[1].openai_endpoints[0]).toMatchObject({
    id: provider.id, api_key: "next-fixture", base_url: "https://other.example/v1",
  });
  await app.press("通用");
  await app.press("English");
  await app.waitFor("Appearance");
  await app.waitUntil(() => bodies("/config").length === 3);
  expect(bodies("/config")[2]).toEqual({...bodies("/config")[1], locale: "en"});
}, 15000);

test("settings center changes language without re-sending keys or blocking category navigation", async () => {
  const app = await client({ separateLocale: true });
  await app.press("全局设置");
  await app.press("English");
  await app.press("Agents");
  await app.waitFor("Team Members · 1");
  const writes = app.requests().filter(request => request.method === "PUT");
  expect(writes.length).toBe(1);
  expect(writes[0].url.endsWith("/api/config/locale")).toBe(true);
  expect(JSON.parse(writes[0].body!)).toEqual({locale: "en"});
  await app.press("Providers");
  await app.waitFor("Orbit");
  expect(app.requests().some(request => request.url.endsWith("/catalog/refresh"))).toBe(false);
});

test("settings center keeps the saved provider when earlier runtime discovery finishes late", async () => {
  const app = await client({ refreshDelay: 1800 });
  await app.press("全局设置");
  await app.press("本机运行时");
  await app.press("刷新");
  await app.press("模型服务");
  await app.press("编辑 Orbit");
  await app.press("保存来源");
  await app.waitFor("已保存并刷新模型列表");
  await app.press("本机运行时");
  await app.waitFor("Codex CLI");
  await app.press("智能体");
  await app.press("+ 新建智能体");
  await app.press("label:Orbit");
  expect(app.enabled("id:save-profile")).toBe(true);
}, 15000);

test("danger mode can be toggled globally without a project", async () => {
  const app = await client();
  await app.press("全局设置");
  await app.waitFor("关闭危险模式");
  await app.press("关闭危险模式");
  await app.waitFor("开启危险模式");
  await app.press("开启危险模式");
  await app.waitFor("关闭危险模式");
  expect(app.requests().filter(r => r.method === "PATCH").map(r => JSON.parse(r.body!).enabled)).toEqual([false, true]);
});

test("bot appearance previews states locally and keeps a custom look after reopening", async () => {
  const app = await client({ manualClock: true });
  await app.press("全局设置");
  await app.press("智能体");
  await app.press("装扮 Nova");
  await app.waitFor("预设形象");
  for (const label of ["思考", "执行", "发言", "待答", "完成", "异常", "待机", "重播动作"]) {
    await app.press(label);
  }
  const updates = () => app.requests().filter(r => r.method === "PATCH" && r.url.endsWith("/agents/a"));
  expect(updates().length).toBe(0);
  await app.press("初芽");
  await app.press("自定义");
  await app.press("方舟");
  await app.press("弯月");
  await app.press("月白");
  await app.press("平面");
  await app.press("id:save-profile");
  await app.waitFor("装扮 Nova");
  expect(JSON.parse(updates()[0].body!)).toMatchObject({
    avatar_color: "#C6D5EB", avatar_glyph: "v1:cube:smile:2d", model: bot.model, name: bot.name,
  });
  await app.press("装扮 Nova");
  await app.waitFor("平面");
  await app.press("id:save-profile");
  await app.waitFor("装扮 Nova");
  expect(JSON.parse(updates()[1].body!)).toEqual(JSON.parse(updates()[0].body!));
}, 30000);

test("bot appearance stays usable in a narrow window and can switch back to a preset", async () => {
  const app = await client({ manualClock: true });
  await app.press("全局设置");
  await app.press("智能体");
  await app.press("装扮 Nova");
  await app.setViewport(410, 590);
  await app.press("随机生成");
  await app.waitFor("造型");
  await app.press("预设形象");
  await app.press("label:灵光");
  await app.press("id:save-profile");
  await app.waitFor("装扮 Nova");
  const update = app.requests().find(r => r.method === "PATCH" && r.url.endsWith("/agents/a"));
  expect(JSON.parse(update!.body!)).toMatchObject({ avatar_glyph: "v2:studio:obsidian-visor" });
}, 15000);
