import { expect, open, test } from "nsh/test";

for (const profile of ["dev", "work"]) {
  const entry = profile === "dev" ? "./Dev.tsx" : "./App.tsx";
  const port = profile === "dev" ? "4790" : "4789";

  test("Profile isolation · " + profile + " guards requests including the live stream", async () => {
    const app = await open(entry, {
      width: 1180, height: 780,
      network: {
        "GET */api/health": { body: { ok: true, profile } },
        "GET */api/config": { body: { config: {} } },
        "GET */api/agents": { body: { agents: [] } },
        "GET */api/catalog": { body: { items: [] } },
        "GET */api/events*": {
          body: 'data: {"type":"snapshot","rooms":[],"messages":[]}\n\n',
          headers: { "content-type": "text/event-stream" }, open: true,
        },
      },
    });
    await app.waitUntil(() => app.requests().some(r => r.url.includes("/api/events")));
    await app.waitFor("开始你的第一个会话");
    expect(app.texts().includes("DEV")).toBe(profile === "dev");
    for (const req of app.requests()) {
      expect(req.url.includes(":" + port + "/api/")).toBe(true);
      const header = Object.entries(req.headers).find(([key]) => key.toLowerCase() === "x-tomo-profile");
      expect(header?.[1]).toBe(profile);
    }
  });

  test("Profile isolation · " + profile + " rejects a service from the other environment", async () => {
    const app = await open(entry, {
      network: {
        "GET */api/health": { body: { ok: true, profile: profile === "dev" ? "work" : "dev" } },
      },
    });
    await app.waitUntil(() => app.requests().length > 0);
    await app.wait(150);
    expect(app.requests().every(r => r.url.endsWith(":" + port + "/api/health"))).toBe(true);
  });
}

test("Profile startup keeps the roster usable while model discovery is slow", async () => {
  const app = await open("./Dev.tsx", {
    network: {
      "GET */api/health": { body: { ok: true, profile: "dev" } },
      "GET */api/config": { body: { config: {} } },
      "GET */api/agents": { body: { agents: [{ id: "roster", name: "测试", engine: "demo" }] }, delay: 300 },
      "GET */api/catalog": { body: { items: [] }, delay: 5000 },
      "GET */api/events*": {
        body: 'data: {"type":"snapshot","rooms":[],"messages":[]}\n\n',
        headers: { "content-type": "text/event-stream" }, open: true,
      },
    },
  });
  await app.waitUntil(() => app.requests().some(r => r.url.endsWith("/api/agents")));
  expect(app.shows("开始你的第一个会话")).toBe(false);
  await app.waitFor("首页输入框", { timeout: 2500 });
  expect(app.shows("开始你的第一个会话")).toBe(false);
});
