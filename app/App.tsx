import { computed, effect, Image, mount, Scroll, signal, Text, View } from "nsh";
import { Input, TextView } from "nsh/base";
import tomoIcon from "./assets/icon.png";
import {
  createRoom,
  FALLBACK_CATALOG,
  fallbackStarterRoom,
  fetchCatalog,
  fetchConfig,
  fetchHealth,
  fetchMessages,
  fetchRooms,
  inviteMembers,
  saveConfig,
  sendMessage,
  updateMember,
} from "./src/api";
import { Avatar } from "./src/components/Avatar";
import { Drawer } from "./src/components/Drawer";
import { PickerDialog } from "./src/components/PickerDialog";
import { SettingsDialog } from "./src/components/SettingsDialog";
import { locale, tr } from "./src/i18n";
import type { CatalogItem, CLIStatus, LocalConfig, Message, Room } from "./src/types";

function formatMeta(m: Message): string {
  const parts: string[] = [];
  if (m.engine) parts.push(m.engine);
  if (m.model) parts.push(m.model);
  if (m.elapsed_ms && m.elapsed_ms > 0) {
    parts.push(`${(m.elapsed_ms / 1000).toFixed(1)}s`);
  }
  if (m.tps && m.tps > 0) {
    parts.push(m.tps >= 100 ? `${Math.round(m.tps)} tok/s` : `${m.tps.toFixed(1)} tok/s`);
  }
  if (m.completion_tokens && m.completion_tokens > 0) {
    parts.push(`${m.completion_tokens} tok`);
  }
  return parts.join(" · ");
}

export function App() {
  const starter = fallbackStarterRoom();
  const connected = signal(false);
  const catalog = signal<CatalogItem[]>(FALLBACK_CATALOG);
  const clis = signal<CLIStatus[]>([]);
  const localConfig = signal<LocalConfig>({ locale: "zh", openai_endpoints: [] });
  const rooms = signal<Room[]>([starter.room]);
  const activeRoomId = signal<string>(starter.room.id);
  const messagesByRoom = signal<Record<string, Message[]>>({
    [starter.room.id]: starter.messages,
  });
  const draft = signal("");
  const target = signal(""); // "" = Steward, "all" = broadcast, or member_id
  const drawerOpen = signal(false);
  const pickerOpen = signal(false);
  const pickerMode = signal<"create" | "invite">("create");
  const settingsOpen = signal(false);
  const expandedThinking = signal<Record<string, boolean>>({});

  const activeRoom = computed(() => rooms().find((r) => r.id === activeRoomId()) ?? rooms()[0]);
  const activeMessages = computed(() => {
    const rm = activeRoom();
    return rm ? (messagesByRoom()[rm.id] ?? []) : [];
  });
  const existingModels = computed(() => {
    const rm = activeRoom();
    return rm ? rm.members.map((m) => `${m.engine}:${m.model}`) : [];
  });

  const refreshActiveMessages = async (roomId: string) => {
    if (!connected()) return;
    try {
      const list = await fetchMessages(roomId);
      messagesByRoom.update((prev) => ({ ...prev, [roomId]: list }));
    } catch {
      // Keep local view intact if daemon restarts
    }
  };

  // Initial sync with tomod
  effect(() => {
    let alive = true;
    (async () => {
      const ok = await fetchHealth();
      if (!alive || !ok) return;
      connected.set(true);
      try {
        const [cat, rms, cfgRes] = await Promise.all([
          fetchCatalog(),
          fetchRooms(),
          fetchConfig(),
        ]);
        if (!alive) return;
        if (cat.length > 0) catalog.set(cat);
        if (cfgRes.clis) clis.set(cfgRes.clis);
        if (cfgRes.config) {
          localConfig.set(cfgRes.config);
          if (cfgRes.config.locale === "en" || cfgRes.config.locale === "zh") {
            locale.set(cfgRes.config.locale);
          }
        }
        if (rms.length > 0) {
          rooms.set(rms);
          activeRoomId.set(rms[0].id);
          const msgs = await fetchMessages(rms[0].id);
          if (alive) {
            messagesByRoom.set({ [rms[0].id]: msgs });
          }
        }
      } catch {
        // Ignore transient startup failure
      }
    })();
    return () => {
      alive = false;
    };
  });

  // Poll while any message is waiting/streaming
  effect(() => {
    const rm = activeRoom();
    const msgs = activeMessages();
    const busy = msgs.some((m) => m.status === "waiting" || m.status === "streaming");
    if (!connected() || !rm || !busy) return;
    const timer = setInterval(() => {
      void refreshActiveMessages(rm.id);
    }, 150);
    return () => clearInterval(timer);
  });

  const selectRoom = (roomId: string) => {
    activeRoomId.set(roomId);
    target.set("");
    void refreshActiveMessages(roomId);
  };

  const toggleLocale = async () => {
    const nextLocale = locale() === "zh" ? "en" : "zh";
    locale.set(nextLocale);
    const nextCfg: LocalConfig = { ...localConfig(), locale: nextLocale };
    localConfig.set(nextCfg);
    if (connected()) {
      try {
        await saveConfig(nextCfg);
      } catch {
        // keep UI preference locally
      }
    }
  };

  const handleSaveConfig = async (next: LocalConfig) => {
    localConfig.set(next);
    if (connected()) {
      const res = await saveConfig(next);
      localConfig.set(res.config);
      if (res.items.length > 0) catalog.set(res.items);
    }
  };

  const handleConfirmPicker = async (title: string, picked: CatalogItem[]) => {
    const payload = picked.map((c, idx) => ({
      alias: c.alias,
      engine: c.engine,
      endpoint_id: c.endpoint_id,
      model: c.model,
      avatar_color: c.avatar_color,
      avatar_glyph: c.avatar_glyph,
      is_steward: idx === 0 && pickerMode() === "create",
    }));

    if (pickerMode() === "create") {
      if (connected()) {
        try {
          const rm = await createRoom(title, payload);
          rooms.update((prev) => [rm, ...prev]);
          messagesByRoom.update((prev) => ({ ...prev, [rm.id]: [] }));
          selectRoom(rm.id);
          return;
        } catch {
          // fall through to local mode
        }
      }
      const localId = `room_${Date.now()}`;
      const localMembers = payload.map((m, i) => ({ ...m, id: `mem_${Date.now()}_${i}` }));
      const localRoom: Room = {
        id: localId,
        title: title || picked.map((p) => p.name).slice(0, 3).join("、"),
        members: localMembers,
        steward_id: localMembers[0]?.id,
        handoff_budget: 0,
        updated_at: new Date().toISOString(),
      };
      rooms.update((prev) => [localRoom, ...prev]);
      messagesByRoom.update((prev) => ({ ...prev, [localId]: [] }));
      selectRoom(localId);
    } else {
      const rm = activeRoom();
      if (!rm) return;
      if (connected()) {
        try {
          const updated = await inviteMembers(rm.id, payload);
          rooms.update((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
          return;
        } catch {
          // fall through
        }
      }
      const added = payload.map((m, i) => ({ ...m, id: `mem_${Date.now()}_${i}`, is_steward: false }));
      rooms.update((prev) =>
        prev.map((r) => (r.id === rm.id ? { ...r, members: [...r.members, ...added] } : r)),
      );
    }
  };

  const handleSetSteward = async (memberId: string) => {
    const rm = activeRoom();
    if (!rm) return;
    if (connected()) {
      try {
        const updated = await updateMember(rm.id, memberId, { is_steward: true });
        rooms.update((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
        return;
      } catch {
        // fall through
      }
    }
    rooms.update((prev) =>
      prev.map((r) =>
        r.id === rm.id
          ? {
              ...r,
              steward_id: memberId,
              members: r.members.map((m) => ({ ...m, is_steward: m.id === memberId })),
            }
          : r,
      ),
    );
  };

  const handleSaveSoul = async (memberId: string, soul: string) => {
    const rm = activeRoom();
    if (!rm) return;
    if (connected()) {
      try {
        const updated = await updateMember(rm.id, memberId, { soul });
        rooms.update((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
        return;
      } catch {
        // fall through
      }
    }
    rooms.update((prev) =>
      prev.map((r) =>
        r.id === rm.id
          ? { ...r, members: r.members.map((m) => (m.id === memberId ? { ...m, soul } : m)) }
          : r,
      ),
    );
  };

  const handleSend = async () => {
    const rm = activeRoom();
    const content = draft().trim();
    if (!rm || !content) return;
    draft.set("");

    if (connected()) {
      try {
        const res = await sendMessage(rm.id, content, target());
        messagesByRoom.update((prev) => ({
          ...prev,
          [rm.id]: [...(prev[rm.id] ?? []), res.user_message, ...res.bot_messages],
        }));
        setTimeout(() => void refreshActiveMessages(rm.id), 120);
        return;
      } catch {
        // fall through to offline echo
      }
    }

    const now = new Date().toISOString();
    const userMsg: Message = {
      id: `msg_u_${Date.now()}`,
      room_id: rm.id,
      author_kind: "user",
      author_name: "You",
      content,
      status: "done",
      created_at: now,
    };
    const lead = rm.members.find((m) => m.is_steward) ?? rm.members[0];
    const botMsg: Message = {
      id: `msg_b_${Date.now()}`,
      room_id: rm.id,
      author_kind: "bot",
      member_id: lead?.id,
      author_name: lead?.alias ?? "tomo",
      avatar_color: lead?.avatar_color ?? "#22C55E",
      avatar_glyph: lead?.avatar_glyph ?? "◉",
      is_steward: lead?.is_steward,
      engine: lead?.engine ?? "demo",
      model: lead?.model ?? "offline-demo",
      content: `收到「${content}」。启动 \`./scripts/dev.sh\` 即可连接本机真实 CLI 与 OpenAI 接口实时流式对话。`,
      status: "done",
      elapsed_ms: 420,
      completion_tokens: 24,
      tps: 57.1,
      created_at: now,
    };
    messagesByRoom.update((prev) => ({
      ...prev,
      [rm.id]: [...(prev[rm.id] ?? []), userMsg, botMsg],
    }));
  };

  return (
    <View class="flex-1 flex-row bg-background">
      {/* Left Sidebar */}
      <View class="w-[268px] h-full border-r border-border bg-muted/40 flex-col pt-11">
        <View class="px-4 pb-3 flex-row items-center justify-between">
          <View class="flex-row items-center gap-2">
            <Image
              src={tomoIcon}
              class="w-7 h-7 rounded-lg"
            />
            <Text class="text-base font-bold text-foreground">Tomo</Text>
            <View
              class={`w-2 h-2 rounded-full ${connected() ? "bg-emerald-500" : "bg-amber-400"}`}
            />
          </View>
          <View
            role="button"
            accessibilityLabel={tr().newGroupTitle}
            onPress={() => {
              pickerMode.set("create");
              pickerOpen.set(true);
            }}
            class="px-2.5 h-7 rounded-lg bg-accent border border-primary/25 items-center justify-center active:bg-primary/15"
          >
            <Text class="text-xs font-semibold text-primary">{tr().newGroup}</Text>
          </View>
        </View>

        <Scroll class="flex-1 px-2.5" contentClass="gap-1 pb-4">
          {rooms().map((rm) => {
            const selected = rm.id === activeRoom()?.id;
            const first = rm.members[0];
            return (
              <View
                role="button"
                onPress={() => selectRoom(rm.id)}
                class={`flex-row items-center gap-2.5 px-2.5 py-2.5 rounded-xl border ${
                  selected
                    ? "bg-accent border-primary/25"
                    : "border-transparent active:bg-muted/80"
                }`}
              >
                <Avatar
                  color={first?.avatar_color ?? "#2563EB"}
                  glyph={first?.avatar_glyph ?? "◉"}
                  size={34}
                />
                <View class="flex-1 gap-0.5">
                  <View class="flex-row items-center justify-between gap-1">
                    <Text class="text-sm font-medium text-foreground line-clamp-1">
                      {rm.title}
                    </Text>
                    <View class="px-1.5 py-0.5 rounded bg-background/80 border border-border/60">
                      <Text class="text-xs text-muted-foreground">
                        {rm.members.length > 1 ? `${rm.members.length}` : "AI"}
                      </Text>
                    </View>
                  </View>
                  <Text class="text-xs text-muted-foreground line-clamp-1">
                    {rm.last_preview || rm.members.map((m) => m.alias).join("、")}
                  </Text>
                </View>
              </View>
            );
          })}
        </Scroll>

        {/* Sidebar Footer: Engine/API Settings + Language Toggle */}
        <View class="px-3 py-2.5 border-t border-border/70 flex-row items-center justify-between gap-2">
          <View
            role="button"
            accessibilityLabel={tr().settingsBtn}
            onPress={() => settingsOpen.set(true)}
            class="flex-1 flex-row items-center gap-1.5 px-2.5 h-8 rounded-lg bg-background border border-border/80 active:bg-muted"
          >
            <Text class="text-xs text-muted-foreground">⚙</Text>
            <Text class="text-xs font-medium text-foreground line-clamp-1">
              {tr().settingsBtn}
            </Text>
          </View>
          <View
            role="button"
            accessibilityLabel="Switch Language"
            onPress={() => void toggleLocale()}
            class="px-2.5 h-8 rounded-lg bg-background border border-border/80 items-center justify-center active:bg-muted"
          >
            <Text class="text-xs font-semibold text-primary">
              {locale() === "zh" ? "EN" : "中文"}
            </Text>
          </View>
        </View>
      </View>

      {/* Center Chat Stage */}
      <View class="flex-1 h-full flex-col bg-background">
        {/* Clean centered floating pill header */}
        <View class="h-14 px-5 pt-2 flex-row items-center justify-between">
          <View class="w-8" />
          <View class="flex-row items-center gap-2.5 px-3.5 py-1.5 rounded-full bg-muted/70 border border-border/70">
            <View class="flex-row items-center gap-1">
              {(activeRoom()?.members ?? []).slice(0, 3).map((m) => (
                <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={22} />
              ))}
            </View>
            <View>
              <Text class="text-sm font-semibold text-foreground line-clamp-1">
                {activeRoom()?.title ?? "Tomo"}
              </Text>
              <Text class="text-xs text-muted-foreground line-clamp-1">
                {(activeRoom()?.members ?? []).map((m) => m.alias).join("、")}
              </Text>
            </View>
          </View>
          <View
            role="button"
            accessibilityLabel={tr().roomInfo}
            onPress={() => drawerOpen.update((v) => !v)}
            class="w-8 h-8 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">◫</Text>
          </View>
        </View>

        {/* Message timeline */}
        <Scroll class="flex-1 px-6" contentClass="gap-4 py-4">
          {activeMessages().map((msg) => {
            if (msg.author_kind === "system") {
              return (
                <View class="items-center py-1">
                  <View class="px-3.5 py-1.5 rounded-full bg-muted/75 border border-border/60">
                    <Text class="text-xs text-muted-foreground">{msg.content}</Text>
                  </View>
                </View>
              );
            }

            if (msg.author_kind === "user") {
              return (
                <View class="flex-row justify-end">
                  <View class="max-w-[72%] px-3.5 py-2.5 rounded-2xl bg-primary">
                    <Text class="text-sm text-primary-foreground">{msg.content}</Text>
                  </View>
                </View>
              );
            }

            const isWaiting = msg.status === "waiting" && !msg.content && !msg.thinking;
            const showThinking = Boolean(expandedThinking()[msg.id]);
            const meta = formatMeta(msg);

            return (
              <View class="flex-row items-start gap-2.5">
                <View class="pt-5">
                  <Avatar color={msg.avatar_color} glyph={msg.avatar_glyph} size={30} />
                </View>
                <View class="max-w-[76%] gap-1">
                  <View class="flex-row items-center gap-1.5">
                    <Text class="text-xs font-medium text-muted-foreground">{msg.author_name}</Text>
                    {msg.is_steward ? (
                      <View class="px-1.5 py-0.5 rounded bg-emerald-500/15">
                        <Text class="text-xs font-medium text-emerald-600">{tr().steward}</Text>
                      </View>
                    ) : (
                      <View class="px-1.5 py-0.5 rounded bg-accent">
                        <Text class="text-xs font-medium text-primary">{tr().botBadge}</Text>
                      </View>
                    )}
                  </View>

                  <View class="px-3.5 py-2.5 rounded-2xl bg-muted/65 border border-border/70 gap-1.5">
                    {isWaiting ? (
                      <Text class="text-sm text-muted-foreground">
                        ◌ {msg.stage || tr().waitingDefault}
                      </Text>
                    ) : null}

                    {msg.thinking ? (
                      <View class="gap-1">
                        <View
                          role="button"
                          onPress={() =>
                            expandedThinking.update((prev) => ({
                              ...prev,
                              [msg.id]: !prev[msg.id],
                            }))
                          }
                          class="self-start px-2 py-0.5 rounded-md bg-background/80 border border-border/50"
                        >
                          <Text class="text-xs text-muted-foreground">
                            {tr().thinking} {showThinking ? "▾" : "▸"}
                          </Text>
                        </View>
                        {showThinking ? (
                          <Text class="text-xs text-muted-foreground">{msg.thinking}</Text>
                        ) : null}
                      </View>
                    ) : null}

                    {msg.content ? (
                      <TextView
                        markdown={msg.content}
                        options={{ streaming: msg.status !== "done" }}
                        selectable
                      />
                    ) : null}

                    {msg.error ? (
                      <Text class="text-xs text-destructive">{msg.error}</Text>
                    ) : null}
                  </View>

                  {msg.status === "done" && meta ? (
                    <Text class="text-xs text-muted-foreground pl-1">{meta}</Text>
                  ) : null}
                </View>
              </View>
            );
          })}
        </Scroll>

        {/* Bottom recipient chips + flat pill composer */}
        <View class="px-6 pb-4 pt-1 gap-2">
          {(activeRoom()?.members.length ?? 0) > 1 ? (
            <View class="flex-row flex-wrap items-center gap-1.5">
              <Text class="text-xs text-muted-foreground">{tr().sendTo}</Text>
              <View
                role="button"
                onPress={() => target.set(target() === "all" ? "" : "all")}
                class={`px-2.5 h-6 rounded-full border items-center justify-center ${
                  target() === "all"
                    ? "bg-accent border-primary/45"
                    : "bg-background border-border"
                }`}
              >
                <Text
                  class={`text-xs font-medium ${
                    target() === "all" ? "text-primary" : "text-foreground"
                  }`}
                >
                  {tr().everyone}
                </Text>
              </View>
              {(activeRoom()?.members ?? []).map((m) => {
                const on = target() === m.id || (target() === "" && m.is_steward);
                return (
                  <View
                    role="button"
                    onPress={() => target.set(target() === m.id ? "" : m.id)}
                    class={`flex-row items-center gap-1.5 pl-1 pr-2.5 h-6 rounded-full border ${
                      on ? "bg-accent border-primary/45" : "bg-background border-border"
                    }`}
                  >
                    <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={16} />
                    <Text class="text-xs text-foreground">{m.alias}</Text>
                    {m.is_steward ? (
                      <Text class="text-xs font-medium text-emerald-600">{tr().steward}</Text>
                    ) : null}
                  </View>
                );
              })}
            </View>
          ) : null}

          <View class="flex-row items-center gap-2 pl-4 pr-2 py-2 rounded-full bg-background border border-border">
            <View class="flex-1">
              <Input
                value={draft()}
                placeholder={tr().composerPlaceholder(activeRoom()?.title ?? "Tomo")}
                submitBehavior="submit"
                onChange={({ value }) => draft.set(value)}
                onSubmit={() => void handleSend()}
                class="text-sm text-foreground"
              />
            </View>
            <View
              role="button"
              accessibilityLabel="Send"
              onPress={() => void handleSend()}
              class={`w-8 h-8 rounded-full items-center justify-center ${
                draft().trim() ? "bg-primary active:bg-primary/90" : "bg-muted"
              }`}
            >
              <Text
                class={`text-sm font-bold ${
                  draft().trim() ? "text-primary-foreground" : "text-muted-foreground"
                }`}
              >
                ↑
              </Text>
            </View>
          </View>
        </View>
      </View>

      {/* Right Room Info Drawer */}
      {drawerOpen() ? (
        <Drawer
          room={activeRoom}
          onClose={() => drawerOpen.set(false)}
          onInvite={() => {
            pickerMode.set("invite");
            pickerOpen.set(true);
          }}
          onSetSteward={(mid) => void handleSetSteward(mid)}
          onSaveSoul={(mid, soul) => void handleSaveSoul(mid, soul)}
        />
      ) : null}

      {/* Centered Grouped 2-column Bot Picker Dialog */}
      <PickerDialog
        open={pickerOpen}
        mode={pickerMode}
        catalog={catalog}
        existingModels={existingModels}
        onClose={() => pickerOpen.set(false)}
        onConfirm={(title, picked) => void handleConfirmPicker(title, picked)}
      />

      {/* Centered Local CLI & OpenAI-Compatible Settings Dialog */}
      <SettingsDialog
        open={settingsOpen}
        clis={clis}
        config={localConfig}
        onClose={() => settingsOpen.set(false)}
        onSaveConfig={handleSaveConfig}
      />
    </View>
  );
}

mount(App);
