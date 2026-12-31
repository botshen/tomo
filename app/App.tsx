import { computed, effect, Image, mount, Scroll, signal, Text, View } from "nsh";
import type { InputRef, ScrollEvent, ViewRef } from "nsh";
import { Input, TextView } from "nsh/base";
import tomoIcon from "./assets/icon.png";
import {
  createAgent,
  createRoom,
  deleteAgent,
  FALLBACK_CATALOG,
  fetchAgents,
  fetchCatalog,
  fetchConfig,
  fetchHealth,
  fetchMessages,
  fetchRooms,
  inviteMembers,
  refreshCatalog,
  saveConfig,
  sendMessage,
  spawnSubthread,
  updateAgent,
  updateMember,
} from "./src/api";
import {
  canSendInState,
  createInitialChatState,
  isPhaseBusy,
  resolveTurnRecipients,
  transitionChatState,
} from "./src/chatFsm";
import type { ChatEvent, ChatRoomState } from "./src/chatFsm";
import { AgentFormDialog } from "./src/components/AgentFormDialog";
import { Avatar } from "./src/components/Avatar";
import { Drawer } from "./src/components/Drawer";
import { MemberModal } from "./src/components/MemberModal";
import { PickerDialog } from "./src/components/PickerDialog";
import { SettingsDialog } from "./src/components/SettingsDialog";
import { locale, tr } from "./src/i18n";
import type {
  AgentProfile,
  CatalogItem,
  CLIStatus,
  LocalConfig,
  Member,
  MemberPatch,
  Message,
  Room,
} from "./src/types";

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
    parts.push(
      m.completion_tokens >= 1000
        ? `${(m.completion_tokens / 1000).toFixed(1)}k tokens`
        : `${m.completion_tokens} tokens`,
    );
  }
  return parts.join(" · ");
}

function statusDotClass(status?: string): string {
  switch (status) {
    case "working":
      return "bg-primary";
    case "done":
      return "bg-emerald-500";
    case "error":
      return "bg-destructive";
    default:
      return "bg-muted-foreground/45";
  }
}

function statusLabel(status?: string): string {
  switch (status) {
    case "working":
      return tr().statusWorking;
    case "done":
      return tr().statusDone;
    case "error":
      return tr().statusError;
    default:
      return tr().statusIdle;
  }
}

export function App() {
  // Zero built-in agents & zero built-in rooms by design!
  const connected = signal(false);
  const catalog = signal<CatalogItem[]>(FALLBACK_CATALOG);
  const clis = signal<CLIStatus[]>([]);
  const localConfig = signal<LocalConfig>({ locale: "zh", openai_endpoints: [] });
  const agents = signal<AgentProfile[]>([]);
  const rooms = signal<Room[]>([]);
  const activeView = signal<"chat" | "agents">("chat");
  const activeRoomId = signal<string>("");
  const roomStates = signal<Record<string, ChatRoomState>>({});

  const draft = signal("");
  const target = signal(""); // "" = Steward, "all" = broadcast, or member_id
  const agentSearch = signal("");
  const drawerOpen = signal(false);
  const pickerOpen = signal(false);
  const pickerMode = signal<"create" | "invite">("create");
  const settingsOpen = signal(false);
  const agentFormOpen = signal(false);
  const editingAgent = signal<AgentProfile | null>(null);
  const editingMember = signal<Member | null>(null);
  const expandedThinking = signal<Record<string, boolean>>({});
  const pinnedToBottom = signal(true);
  const pulseTick = signal(0);
  const nowTick = signal(Date.now());

  let bottomAnchorRef: ViewRef | null = null;
  let composerInputRef: InputRef | null = null;
  let lastRoomsFp = "";

  const getRoomState = (roomId: string): ChatRoomState =>
    roomStates()[roomId] ?? createInitialChatState();

  const dispatchRoom = (roomId: string, event: ChatEvent) => {
    const cur = getRoomState(roomId);
    const res = transitionChatState(cur, event);
    if (!res.changed) return res;
    roomStates.update((prev) => ({ ...prev, [roomId]: res.state }));
    return res;
  };

  const roomsFingerprint = (list: Room[]) =>
    list
      .map((r) => `${r.id}:${r.status}:${r.title}:${r.members.length}:${r.last_preview ?? ""}:${r.updated_at}`)
      .join("|");

  const scrollToBottom = (animated: boolean) => {
    setTimeout(() => {
      bottomAnchorRef?.reveal({ vertical: "end", animated });
    }, 16);
  };

  const handleChatScroll = (e: ScrollEvent) => {
    const dist = e.contentSize.height - (e.offset.y + e.size.height);
    const nearBottom = dist <= 80 || e.contentSize.height <= e.size.height + 24;
    if (pinnedToBottom() !== nearBottom) {
      pinnedToBottom.set(nearBottom);
    }
  };

  const topRooms = computed(() => rooms().filter((r) => !r.parent_id));
  const activeRoom = computed(() => rooms().find((r) => r.id === activeRoomId()));
  const activeRoomState = computed(() => {
    const rm = activeRoom();
    return rm ? getRoomState(rm.id) : createInitialChatState();
  });
  const activePhase = computed(() => activeRoomState().phase);
  const roomBusy = computed(() => isPhaseBusy(activePhase()));
  const canSendNow = computed(() => canSendInState(activeRoomState(), draft()));
  const primaryMember = computed(() => {
    const rm = activeRoom();
    if (!rm || rm.members.length === 0) return undefined;
    return rm.members.find((m) => m.is_steward) ?? rm.members[0];
  });
  const parentRoom = computed(() => {
    const pid = activeRoom()?.parent_id;
    return pid ? rooms().find((r) => r.id === pid) : undefined;
  });
  const activeSubthreads = computed(() => {
    const rm = activeRoom();
    if (!rm) return [];
    return rooms().filter((r) => r.parent_id === rm.id);
  });
  const activeMessages = computed(() => activeRoomState().messages);
  const existingAgentIds = computed(() => {
    const rm = activeRoom();
    return rm ? rm.members.map((m) => m.agent_id || m.id) : [];
  });
  const filteredRoster = computed(() => {
    const q = agentSearch().trim().toLowerCase();
    return agents().filter((a) => {
      if (!q) return true;
      return `${a.name} ${a.engine} ${a.model} ${a.soul ?? ""}`.toLowerCase().includes(q);
    });
  });

  const refreshActiveMessages = async (roomId: string) => {
    if (!connected() || !roomId) return;
    try {
      const list = await fetchMessages(roomId);
      dispatchRoom(roomId, { type: "SERVER_SYNC", messages: list });
    } catch {
      // Keep local view intact if daemon restarts
    }
  };

  const refreshRoomsAndActive = async () => {
    if (!connected()) return;
    try {
      const rm = activeRoom();
      const [rms, msgs] = await Promise.all([
        fetchRooms(),
        rm ? fetchMessages(rm.id) : Promise.resolve(null),
      ]);
      const nextFp = roomsFingerprint(rms);
      if (nextFp !== lastRoomsFp) {
        lastRoomsFp = nextFp;
        rooms.set(rms);
      }
      if (msgs && rm) {
        // FSM rejects SERVER_SYNC while submitting & skips no-op polls (zero scroll bounce!)
        dispatchRoom(rm.id, { type: "SERVER_SYNC", messages: msgs });
      }
    } catch {
      // Ignore transient poll error
    }
  };

  // Initial sync with tomod (never injects ghost rooms!)
  effect(() => {
    let alive = true;
    (async () => {
      const ok = await fetchHealth();
      if (!alive || !ok) return;
      connected.set(true);
      try {
        const [cat, ags, rms, cfgRes] = await Promise.all([
          fetchCatalog(),
          fetchAgents(),
          fetchRooms(),
          fetchConfig(),
        ]);
        if (!alive) return;
        catalog.set(cat);
        agents.set(ags);
        rooms.set(rms);
        if (cfgRes.clis) clis.set(cfgRes.clis);
        if (cfgRes.config) {
          localConfig.set(cfgRes.config);
          if (cfgRes.config.locale === "en" || cfgRes.config.locale === "zh") {
            locale.set(cfgRes.config.locale);
          }
        }
        if (rms.length > 0) {
          const firstTop = rms.find((r) => !r.parent_id) ?? rms[0];
          lastRoomsFp = roomsFingerprint(rms);
          activeRoomId.set(firstTop.id);
          const msgs = await fetchMessages(firstTop.id);
          if (alive) {
            dispatchRoom(firstTop.id, { type: "SERVER_SYNC", messages: msgs });
            scrollToBottom(false);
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

  // Live poll driven directly by FSM state (110ms when busy, 2400ms when idle)
  effect(() => {
    if (!connected()) return;
    const anyWorking =
      roomBusy() ||
      rooms().some((r) => r.status === "working") ||
      activeMessages().some((m) => m.subthread_status === "working");
    const interval = anyWorking ? 110 : 2400;
    const timer = setInterval(() => {
      void refreshRoomsAndActive();
    }, interval);
    return () => clearInterval(timer);
  });

  // Animated 3-dot pulse + live elapsed timer ONLY while FSM is busy
  effect(() => {
    if (!roomBusy()) return;
    nowTick.set(Date.now());
    const timer = setInterval(() => {
      pulseTick.update((n) => (n + 1) % 3);
      nowTick.set(Date.now());
    }, 320);
    return () => clearInterval(timer);
  });

  // Auto-follow bottom ONLY when message fingerprint actually changes and user is pinned to bottom
  effect(() => {
    const rmId = activeRoomId();
    const fp = activeRoomState().fingerprint;
    if (activeView() !== "chat" || !rmId || fp === "0") return;
    if (!pinnedToBottom()) return;
    scrollToBottom(false);
  });

  const selectRoom = (roomId: string) => {
    activeView.set("chat");
    activeRoomId.set(roomId);
    target.set("");
    pinnedToBottom.set(true);
    void refreshActiveMessages(roomId).then(() => scrollToBottom(false));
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
        // ignore
      }
    }
  };

  const handleSaveConfig = async (next: LocalConfig) => {
    localConfig.set(next);
    if (connected()) {
      const res = await saveConfig(next);
      localConfig.set(res.config);
      catalog.set(res.items);
    }
  };

  const handleRefreshCatalog = async () => {
    if (!connected()) return;
    try {
      const items = await refreshCatalog();
      catalog.set(items);
    } catch {
      // ignore
    }
  };

  const handleSaveAgent = async (
    data: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
    editId?: string,
  ) => {
    if (editId) {
      if (connected()) {
        try {
          const updated = await updateAgent(editId, data);
          agents.update((prev) => prev.map((a) => (a.id === updated.id ? updated : a)));
          return;
        } catch {
          // fall through
        }
      }
      agents.update((prev) => prev.map((a) => (a.id === editId ? { ...a, ...data } : a)));
    } else {
      if (connected()) {
        try {
          const created = await createAgent(data);
          agents.update((prev) => [created, ...prev]);
          return;
        } catch {
          // fall through
        }
      }
      const localAg: AgentProfile = { ...data, id: `agt_${Date.now()}_${Math.random()}` };
      agents.update((prev) => [localAg, ...prev]);
    }
  };

  const handleDeleteAgent = async (id: string) => {
    if (connected()) {
      try {
        await deleteAgent(id);
      } catch {
        // ignore
      }
    }
    agents.update((prev) => prev.filter((a) => a.id !== id));
  };

  const handleConfirmPicker = async (title: string, picked: AgentProfile[]) => {
    const agentIds = picked.map((a) => a.id);
    const membersPayload = picked.map((a, idx) => ({
      agent_id: a.id,
      alias: a.name,
      engine: a.engine,
      endpoint_id: a.endpoint_id,
      model: a.model,
      effort: a.effort ?? "",
      soul: a.soul ?? "",
      avatar_color: a.avatar_color,
      avatar_glyph: a.avatar_glyph,
      is_steward: idx === 0 && pickerMode() === "create",
    }));

    if (pickerMode() === "create") {
      if (connected()) {
        try {
          const rm = await createRoom(title, agentIds);
          rooms.update((prev) => [rm, ...prev]);
          dispatchRoom(rm.id, { type: "SERVER_SYNC", messages: [] });
          selectRoom(rm.id);
          return;
        } catch {
          // fall through to offline test mode
        }
      }
      const localId = `room_${Date.now()}`;
      const localMembers = membersPayload.map((m, i) => ({ ...m, id: `mem_${Date.now()}_${i}` }));
      const localRoom: Room = {
        id: localId,
        kind: localMembers.length > 1 ? "group" : "direct",
        title: title || picked.map((p) => p.name).slice(0, 3).join("、"),
        members: localMembers,
        steward_id: localMembers[0]?.id,
        handoff_budget: 0,
        status: "idle",
        updated_at: new Date().toISOString(),
      };
      rooms.update((prev) => [localRoom, ...prev]);
      dispatchRoom(localId, { type: "SERVER_SYNC", messages: [] });
      selectRoom(localId);
    } else {
      const rm = activeRoom();
      if (!rm) return;
      if (connected()) {
        try {
          const updated = await inviteMembers(rm.id, agentIds);
          rooms.update((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
          return;
        } catch {
          // fall through
        }
      }
      const added = membersPayload.map((m, i) => ({
        ...m,
        id: `mem_${Date.now()}_${i}`,
        is_steward: false,
      }));
      rooms.update((prev) =>
        prev.map((r) => (r.id === rm.id ? { ...r, members: [...r.members, ...added] } : r)),
      );
    }
  };

  const handleSaveMemberPatch = async (memberId: string, patch: MemberPatch) => {
    const rm = activeRoom();
    if (!rm) return;
    if (connected()) {
      try {
        const updated = await updateMember(rm.id, memberId, patch);
        rooms.update((prev) => prev.map((r) => (r.id === updated.id ? updated : r)));
        return;
      } catch {
        // fall through
      }
    }
    rooms.update((prev) =>
      prev.map((r) => {
        if (r.id !== rm.id) return r;
        const nextSteward = patch.is_steward ? memberId : r.steward_id;
        return {
          ...r,
          steward_id: nextSteward,
          members: r.members.map((m) =>
            m.id === memberId
              ? {
                  ...m,
                  alias: patch.alias ?? m.alias,
                  soul: patch.soul ?? m.soul,
                  effort: patch.effort ?? m.effort,
                  avatar_color: patch.avatar_color ?? m.avatar_color,
                  avatar_glyph: patch.avatar_glyph ?? m.avatar_glyph,
                  engine: patch.engine ?? m.engine,
                  endpoint_id: patch.endpoint_id ?? m.endpoint_id,
                  model: patch.model ?? m.model,
                  is_steward: m.id === nextSteward,
                }
              : { ...m, is_steward: m.id === nextSteward },
          ),
        };
      }),
    );
  };

  const handleSpawnSubthread = async (member?: Member) => {
    const rm = activeRoom();
    if (!rm) return;
    const chosen =
      member ??
      rm.members.find((m) => m.id === target()) ??
      rm.members.find((m) => !m.is_steward) ??
      rm.members[0];
    if (!chosen) return;

    const initialPrompt = draft().trim();
    if (initialPrompt) draft.set("");

    if (connected()) {
      try {
        const res = await spawnSubthread(rm.id, {
          member_id: chosen.id,
          alias: chosen.alias,
          prompt: initialPrompt,
        });
        rooms.update((prev) => [res.subthread, ...prev]);
        dispatchRoom(rm.id, {
          type: "SERVER_SYNC",
          messages: [...getRoomState(rm.id).messages, res.card],
        });
        if (!initialPrompt) {
          selectRoom(res.subthread.id);
        }
        return;
      } catch {
        // fall through
      }
    }

    const now = new Date().toISOString();
    const subId = `sub_${Date.now()}`;
    const childMember: Member = { ...chosen, id: `mem_sub_${Date.now()}`, is_steward: true };
    const subRoom: Room = {
      id: subId,
      kind: "subthread",
      parent_id: rm.id,
      owner_member_id: childMember.id,
      title: `${chosen.alias} ${tr().subthreadBadge}`,
      members: [childMember],
      steward_id: childMember.id,
      handoff_budget: 0,
      status: "idle",
      last_preview: initialPrompt || tr().openSubthread,
      updated_at: now,
    };
    const card: Message = {
      id: `msg_sub_${Date.now()}`,
      room_id: rm.id,
      author_kind: "subthread",
      member_id: childMember.id,
      author_name: chosen.alias,
      avatar_color: chosen.avatar_color,
      avatar_glyph: chosen.avatar_glyph,
      engine: chosen.engine,
      model: chosen.model,
      content: initialPrompt || `${chosen.alias} ${tr().subthreadBadge}`,
      status: "done",
      subthread_id: subId,
      subthread_title: subRoom.title,
      subthread_status: "idle",
      created_at: now,
    };
    rooms.update((prev) => [subRoom, ...prev]);
    dispatchRoom(rm.id, {
      type: "SERVER_SYNC",
      messages: [...getRoomState(rm.id).messages, card],
    });
    dispatchRoom(subId, {
      type: "SERVER_SYNC",
      messages: [
        {
          id: `msg_sys_${Date.now()}`,
          room_id: subId,
          author_kind: "system",
          author_name: "Tomo",
          content: `${rm.title} · ${chosen.alias}`,
          status: "done",
          created_at: now,
        },
      ],
    });
  };

  const handleSend = async () => {
    const rm = activeRoom();
    composerInputRef?.commitComposition();
    const content = draft().trim();
    if (!rm) return;

    // Strict FSM guard: blocks duplicate sends while submitting / waiting / streaming!
    if (!canSendInState(getRoomState(rm.id), content)) return;

    const chosenTarget = target();
    const now = new Date().toISOString();
    const optUserMsg: Message = {
      id: `opt_u_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      room_id: rm.id,
      author_kind: "user",
      author_name: "You",
      content,
      status: "done",
      created_at: now,
    };

    if (!connected()) {
      draft.set("");
      pinnedToBottom.set(true);
      dispatchRoom(rm.id, {
        type: "SERVER_SYNC",
        messages: [...getRoomState(rm.id).messages, optUserMsg],
      });
      scrollToBottom(true);
      return;
    }

    const recipients = resolveTurnRecipients(rm.members, chosenTarget);
    const botPlaceholders: Message[] = recipients.map((m, idx) => ({
      id: `opt_b_${Date.now()}_${idx}`,
      room_id: rm.id,
      author_kind: "bot",
      member_id: m.id,
      author_name: m.alias,
      avatar_color: m.avatar_color,
      avatar_glyph: m.avatar_glyph,
      is_steward: m.is_steward,
      engine: m.engine,
      model: m.model,
      content: "",
      stage: tr().waitingDefault,
      status: "waiting",
      created_at: now,
    }));

    // FSM transition: idle | error -> submitting (0ms optimistic user + loading bubble)
    const reqRes = dispatchRoom(rm.id, {
      type: "SEND_REQUEST",
      userMsg: optUserMsg,
      botPlaceholders,
    });
    if (reqRes.rejected) return;

    draft.set("");
    pinnedToBottom.set(true);
    scrollToBottom(true);

    try {
      const res = await sendMessage(rm.id, content, chosenTarget);
      // FSM transition: submitting -> waiting | streaming | idle
      dispatchRoom(rm.id, {
        type: "SEND_ACCEPTED",
        userMsg: res.user_message,
        botMsgs: res.bot_messages,
      });
      setTimeout(() => void refreshRoomsAndActive(), 90);
    } catch (err) {
      // FSM transition: submitting -> error
      dispatchRoom(rm.id, {
        type: "SEND_FAILED",
        error: String(err),
        errorMsg: {
          id: `msg_err_${Date.now()}`,
          room_id: rm.id,
          author_kind: "system",
          author_name: "Tomo",
          content: `发送失败：${String(err)}`,
          status: "error",
          created_at: new Date().toISOString(),
        },
      });
      scrollToBottom(true);
    }
  };

  return (
    <View class="flex-1 flex-row bg-background">
      {/* Left Sidebar: Agents + Providers + Unified Room/Sub-thread Tree */}
      <View class="w-[264px] h-full border-r border-border/80 bg-muted/35 flex-col pt-11">
        <View class="shrink-0 px-4 pb-3 flex-row items-center justify-between">
          <View class="flex-row items-center gap-2">
            <Image src={tomoIcon} class="w-7 h-7 rounded-lg" />
            <Text class="text-base font-bold text-foreground">Tomo</Text>
            <View
              class={`w-2 h-2 rounded-full ${connected() ? "bg-emerald-500" : "bg-amber-400"}`}
            />
          </View>
        </View>

        {/* Primary Nav: Agents & Providers */}
        <View class="shrink-0 px-2.5 pb-3 gap-1">
          <View
            role="button"
            accessibilityLabel={tr().agentsNav}
            onPress={() => activeView.set("agents")}
            class={`flex-row items-center justify-between px-3 h-9 rounded-xl border ${
              activeView() === "agents"
                ? "bg-[#E9EEF6] border-border/80"
                : "border-transparent active:bg-muted/80"
            }`}
          >
            <View class="flex-row items-center gap-2">
              <Text class="text-sm text-primary">◈</Text>
              <Text class="text-sm font-medium text-foreground">{tr().agentsNav}</Text>
            </View>
            <View class="px-1.5 py-0.5 rounded bg-background/85 border border-border/60">
              <Text class="text-xs text-muted-foreground">{agents().length}</Text>
            </View>
          </View>

          <View
            role="button"
            accessibilityLabel={tr().providersNav}
            onPress={() => settingsOpen.set(true)}
            class="flex-row items-center justify-between px-3 h-9 rounded-xl border border-transparent active:bg-muted/80"
          >
            <View class="flex-row items-center gap-2">
              <Text class="text-sm text-muted-foreground">⚙</Text>
              <Text class="text-sm font-medium text-foreground">{tr().providersNav}</Text>
            </View>
            <View class="px-1.5 py-0.5 rounded bg-background/85 border border-border/60">
              <Text class="text-xs text-muted-foreground">{catalog().length}</Text>
            </View>
          </View>
        </View>

        {/* Chats & Groups Section Header */}
        <View class="shrink-0 px-4 pt-1 pb-2 flex-row items-center justify-between">
          <Text class="text-xs font-semibold text-muted-foreground">{tr().roomsSection}</Text>
          <View
            role="button"
            accessibilityLabel={tr().newGroupTitle}
            onPress={() => {
              pickerMode.set("create");
              pickerOpen.set(true);
            }}
            class="px-2 h-6 rounded-md bg-background border border-border/80 items-center justify-center active:bg-muted"
          >
            <Text class="text-xs font-medium text-foreground">{tr().newGroup}</Text>
          </View>
        </View>

        {/* Rooms + Indented Sub-threads */}
        <Scroll class="flex-1 overflow-hidden px-2.5" contentClass="gap-1 pb-4">
          {topRooms().map((rm) => {
            const selected = activeView() === "chat" && rm.id === activeRoom()?.id;
            const first = rm.members[0];
            const children = rooms().filter((c) => c.parent_id === rm.id);
            return (
              <View class="gap-0.5">
                <View
                  role="button"
                  onPress={() => selectRoom(rm.id)}
                  class={`flex-row items-center gap-2.5 px-2.5 py-2.5 rounded-xl border ${
                    selected
                      ? "bg-[#E9EEF6] border-border/80"
                      : "border-transparent active:bg-muted/80"
                  }`}
                >
                  <Avatar
                    color={first?.avatar_color ?? "#2563EB"}
                    glyph={first?.avatar_glyph ?? "◉"}
                    size={34}
                  />
                  <View class="flex-1 min-w-0 gap-0.5">
                    <View class="flex-row items-center justify-between gap-1">
                      <Text class="text-sm font-medium text-foreground line-clamp-1">
                        {rm.title}
                      </Text>
                      <View class="flex-row items-center gap-1">
                        {rm.status === "working" ? (
                          <View class="w-2 h-2 rounded-full bg-primary" />
                        ) : null}
                        <View class="px-1.5 py-0.5 rounded bg-background/85 border border-border/60">
                          <Text class="text-xs text-muted-foreground">
                            {rm.members.length > 1 ? `群·${rm.members.length}` : "AI"}
                          </Text>
                        </View>
                      </View>
                    </View>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {rm.last_preview || rm.members.map((m) => m.alias).join("、")}
                    </Text>
                  </View>
                </View>

                {children.length > 0 ? (
                  <View class="pl-4 ml-3.5 border-l border-border/80 gap-0.5 py-0.5">
                    {children.map((sub) => {
                      const subSel = activeView() === "chat" && sub.id === activeRoom()?.id;
                      const owner = sub.members[0];
                      return (
                        <View
                          role="button"
                          accessibilityLabel={sub.title}
                          onPress={() => selectRoom(sub.id)}
                          class={`flex-row items-center gap-2 px-2 py-1.5 rounded-lg border ${
                            subSel
                              ? "bg-accent border-primary/30"
                              : "border-transparent active:bg-muted/70"
                          }`}
                        >
                          <Avatar
                            color={owner?.avatar_color ?? "#6366F1"}
                            glyph={owner?.avatar_glyph ?? "◈"}
                            size={20}
                          />
                          <Text class="flex-1 text-xs font-medium text-foreground line-clamp-1">
                            {sub.title}
                          </Text>
                          <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(sub.status)}`} />
                        </View>
                      );
                    })}
                  </View>
                ) : null}
              </View>
            );
          })}
        </Scroll>

        {/* Sidebar Footer */}
        <View class="shrink-0 px-3 py-2.5 border-t border-border/70 flex-row items-center justify-between gap-2">
          <Text class="text-xs text-muted-foreground">v0.4 · NSH + Go</Text>
          <View
            role="button"
            accessibilityLabel="Switch Language"
            onPress={() => void toggleLocale()}
            class="px-2.5 h-7 rounded-lg bg-background border border-border/80 items-center justify-center active:bg-muted"
          >
            <Text class="text-xs font-semibold text-primary">
              {locale() === "zh" ? "EN" : "中文"}
            </Text>
          </View>
        </View>
      </View>

      {/* Main Content Area: Agents Roster Page OR Active Chat OR Clean Empty Onboarding */}
      {activeView() === "agents" ? (
        <View class="flex-1 h-full flex-col bg-background">
          <View class="shrink-0 px-8 pt-10 pb-5 border-b border-border/60 flex-row items-center justify-between gap-4">
            <View class="flex-1 gap-1">
              <Text class="text-xl font-bold text-foreground">{tr().agentsPageTitle}</Text>
              <Text class="text-xs text-muted-foreground">{tr().agentsPageDesc}</Text>
            </View>
            <View
              role="button"
              accessibilityLabel={tr().createAgentBtn}
              onPress={() => {
                editingAgent.set(null);
                agentFormOpen.set(true);
              }}
              class="px-4 h-9 rounded-xl bg-primary items-center justify-center active:bg-primary/90"
            >
              <Text class="text-sm font-medium text-primary-foreground">{tr().createAgentBtn}</Text>
            </View>
          </View>

          <Scroll class="flex-1 overflow-hidden px-8" contentClass="gap-4 py-6 max-w-[760px]">
            <View class="flex-row items-center justify-between">
              <Text class="text-xs font-semibold text-muted-foreground">
                {tr().agentsRosterHeader(agents().length)}
              </Text>
              <Text class="text-xs text-muted-foreground">
                {tr().detectedModelsHint(catalog().length)}
              </Text>
            </View>

            <View class="bg-muted/60 rounded-xl px-3.5 h-9 justify-center border border-border/75">
              <Input
                value={agentSearch()}
                placeholder={tr().searchAgentsPlaceholder}
                onChange={({ value }) => agentSearch.set(value)}
                class="text-sm text-foreground"
              />
            </View>

            {agents().length === 0 ? (
              <View class="p-8 rounded-2xl bg-muted/40 border border-dashed border-border items-center gap-3">
                <Image src={tomoIcon} class="w-12 h-12 rounded-2xl" />
                <Text class="text-base font-semibold text-foreground">{tr().noAgentsTitle}</Text>
                <Text class="text-xs text-muted-foreground text-center">{tr().noAgentsDesc}</Text>
                <View
                  role="button"
                  onPress={() => {
                    editingAgent.set(null);
                    agentFormOpen.set(true);
                  }}
                  class="mt-1 px-4 h-9 rounded-xl bg-primary items-center justify-center"
                >
                  <Text class="text-sm font-medium text-primary-foreground">
                    {tr().createAgentBtn}
                  </Text>
                </View>
              </View>
            ) : (
              <View class="rounded-2xl bg-muted/35 border border-border/75 overflow-hidden">
                {filteredRoster().map((ag) => (
                  <View class="px-4 py-3 flex-row items-center gap-3 border-b border-border/50">
                    <Avatar color={ag.avatar_color} glyph={ag.avatar_glyph} size={36} />
                    <View class="flex-1 min-w-0 gap-0.5">
                      <Text class="text-sm font-semibold text-foreground line-clamp-1">
                        {ag.name}
                      </Text>
                      <Text class="text-xs text-muted-foreground line-clamp-1">
                        {ag.engine} · {ag.model || "default"}
                        {ag.effort ? ` · ${tr().thinkingShort(ag.effort)}` : ""}
                      </Text>
                    </View>
                    <View class="flex-row items-center gap-2">
                      <View
                        role="button"
                        onPress={() => {
                          pickerMode.set("create");
                          void handleConfirmPicker(ag.name, [ag]);
                        }}
                        class="px-2.5 h-7 rounded-lg bg-accent border border-primary/25 items-center justify-center"
                      >
                        <Text class="text-xs font-medium text-primary">{tr().startDirectChat}</Text>
                      </View>
                      <View
                        role="button"
                        onPress={() => {
                          editingAgent.set(ag);
                          agentFormOpen.set(true);
                        }}
                        class="px-2.5 h-7 rounded-lg bg-background border border-border items-center justify-center"
                      >
                        <Text class="text-xs text-foreground">{tr().editBtn}</Text>
                      </View>
                      <View
                        role="button"
                        onPress={() => void handleDeleteAgent(ag.id)}
                        class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
                      >
                        <Text class="text-xs text-muted-foreground">✕</Text>
                      </View>
                    </View>
                  </View>
                ))}
              </View>
            )}
          </Scroll>
        </View>
      ) : !activeRoom() ? (
        /* Clean Zero-Builtin Onboarding Canvas */
        <View class="flex-1 h-full items-center justify-center p-8 bg-background">
          <View class="w-[460px] max-w-full p-7 rounded-3xl bg-muted/35 border border-border/80 items-center gap-4">
            <Image src={tomoIcon} class="w-16 h-16 rounded-2xl" />
            <Text class="text-xl font-bold text-foreground">{tr().noRoomsTitle}</Text>
            <Text class="text-xs text-muted-foreground text-center">{tr().noRoomsDesc}</Text>
            <View class="px-3 py-1 rounded-full bg-accent border border-primary/25">
              <Text class="text-xs font-medium text-primary">
                {tr().detectedModelsHint(catalog().length)}
              </Text>
            </View>
            <View class="flex-row items-center gap-3 pt-2">
              <View
                role="button"
                accessibilityLabel={tr().step1CreateAgent}
                onPress={() => {
                  editingAgent.set(null);
                  agentFormOpen.set(true);
                }}
                class="px-4 h-9 rounded-xl bg-primary items-center justify-center active:bg-primary/90"
              >
                <Text class="text-sm font-medium text-primary-foreground">
                  {tr().step1CreateAgent}
                </Text>
              </View>
              <View
                role="button"
                accessibilityLabel={tr().step2CreateRoom}
                onPress={() => {
                  pickerMode.set("create");
                  pickerOpen.set(true);
                }}
                class="px-4 h-9 rounded-xl bg-background border border-border items-center justify-center active:bg-muted"
              >
                <Text class="text-sm font-medium text-foreground">{tr().step2CreateRoom}</Text>
              </View>
            </View>
          </View>
        </View>
      ) : (
        /* Active Chat Stage */
        <View class="flex-1 h-full flex-col bg-background">
          {/* Clean centered floating pill header */}
          <View class="shrink-0 h-14 px-5 pt-2 flex-row items-center justify-between">
            <View class="min-w-[100px] flex-row items-center">
              {parentRoom() ? (
                <View
                  role="button"
                  accessibilityLabel={tr().backToParent}
                  onPress={() => selectRoom(parentRoom()!.id)}
                  class="px-2.5 h-7 rounded-full bg-accent border border-primary/30 items-center justify-center active:bg-primary/15"
                >
                  <Text class="text-xs font-medium text-primary">{tr().backToParent}</Text>
                </View>
              ) : null}
            </View>

            <View class="flex-row items-center gap-2.5 px-3.5 py-1.5 rounded-full bg-muted/65 border border-border/65">
              <View class="flex-row items-center gap-1">
                {(activeRoom()?.members ?? []).slice(0, 3).map((m) => (
                  <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={22} />
                ))}
              </View>
              <View>
                <View class="flex-row items-center gap-1.5">
                  {activeRoom()?.parent_id ? (
                    <View class="px-1.5 py-0.5 rounded bg-accent">
                      <Text class="text-xs font-medium text-primary">{tr().subthreadBadge}</Text>
                    </View>
                  ) : null}
                  <Text class="text-sm font-semibold text-foreground line-clamp-1">
                    {activeRoom()?.title ?? "Tomo"}
                  </Text>
                </View>
                <Text class="text-xs text-muted-foreground line-clamp-1">
                  {parentRoom()
                    ? `${parentRoom()!.title} · ${(activeRoom()?.members ?? []).map((m) => m.alias).join("、")}`
                    : activeRoom()?.members.length === 1
                      ? activeRoom()!.members[0].model || activeRoom()!.members[0].alias
                      : (activeRoom()?.members ?? []).map((m) => m.alias).join("、")}
                </Text>
              </View>
            </View>

            <View class="min-w-[100px] flex-row justify-end">
              <View
                role="button"
                accessibilityLabel={tr().roomInfo}
                onPress={() => drawerOpen.update((v) => !v)}
                class="w-8 h-8 rounded-lg items-center justify-center active:bg-muted"
              >
                <Text class="text-sm text-muted-foreground">◫</Text>
              </View>
            </View>
          </View>

          {/* Message timeline */}
          <Scroll
            onScroll={handleChatScroll}
            scrollEventThrottle={60}
            class="flex-1 overflow-hidden px-6"
            contentClass="gap-4 py-4"
          >
            {activeMessages().map((msg) => {
              if (msg.author_kind === "system") {
                return (
                  <View class="items-center py-1">
                    <View class="px-3.5 py-1.5 rounded-full bg-muted/70 border border-border/55">
                      <Text class="text-xs text-muted-foreground">{msg.content}</Text>
                    </View>
                  </View>
                );
              }

              if (msg.author_kind === "subthread" && msg.subthread_id) {
                const targetSubId = msg.subthread_id;
                return (
                  <View class="flex-row items-start gap-2.5">
                    <View class="pt-1">
                      <Avatar color={msg.avatar_color} glyph={msg.avatar_glyph} size={30} />
                    </View>
                    <View
                      role="button"
                      accessibilityLabel={msg.subthread_title || msg.author_name}
                      onPress={() => selectRoom(targetSubId)}
                      class="w-[460px] max-w-[78%] p-3.5 rounded-2xl bg-accent/55 border border-primary/30 gap-2 active:bg-accent"
                    >
                      <View class="flex-row items-center justify-between gap-2">
                        <View class="flex-row items-center gap-1.5 flex-1">
                          <View class="px-1.5 py-0.5 rounded bg-primary/15">
                            <Text class="text-xs font-semibold text-primary">
                              {tr().subthreadBadge}
                            </Text>
                          </View>
                          <Text class="text-sm font-semibold text-foreground line-clamp-1">
                            {msg.subthread_title || msg.author_name}
                          </Text>
                        </View>
                        <View class="flex-row items-center gap-1.5">
                          <View
                            class={`w-2 h-2 rounded-full ${statusDotClass(msg.subthread_status)}`}
                          />
                          <Text class="text-xs text-muted-foreground">
                            {statusLabel(msg.subthread_status)}
                          </Text>
                        </View>
                      </View>

                      <Text class="text-xs text-muted-foreground line-clamp-2">{msg.content}</Text>

                      <View class="flex-row items-center justify-between pt-0.5">
                        <Text class="text-xs text-muted-foreground">
                          {msg.author_name} · {msg.engine}
                        </Text>
                        <Text class="text-xs font-medium text-primary">{tr().openSubthread}</Text>
                      </View>
                    </View>
                  </View>
                );
              }

              if (msg.author_kind === "user") {
                return (
                  <View class="flex-row justify-end">
                    <View class="max-w-[72%] px-3.5 py-2.5 rounded-2xl bg-[#E8F0FE] border border-[#D4E3FC]">
                      <Text class="text-sm text-foreground">{msg.content}</Text>
                    </View>
                  </View>
                );
              }

              const isPendingReply =
                (msg.status === "waiting" || msg.status === "streaming") && !msg.content;
              const isStreamingText = msg.status === "streaming" && Boolean(msg.content);
              const showThinking = Boolean(expandedThinking()[msg.id]);
              const meta = formatMeta(msg);
              const tick = pulseTick();
              const startedAt = Date.parse(msg.created_at);
              const liveSec =
                isPendingReply && Number.isFinite(startedAt)
                  ? Math.max(0.1, (nowTick() - startedAt) / 1000).toFixed(1)
                  : "";

              return (
                <View class="flex-row items-start gap-2.5">
                  <View class="pt-5">
                    <Avatar color={msg.avatar_color} glyph={msg.avatar_glyph} size={30} />
                  </View>
                  <View class="max-w-[76%] gap-1">
                    <View class="flex-row items-center gap-1.5">
                      <Text class="text-xs font-medium text-muted-foreground">
                        {msg.author_name}
                      </Text>
                      {msg.is_steward && (activeRoom()?.members.length ?? 0) > 1 ? (
                        <View class="px-1.5 py-0.5 rounded bg-emerald-500/15">
                          <Text class="text-xs font-medium text-emerald-600">{tr().steward}</Text>
                        </View>
                      ) : (
                        <View class="px-1.5 py-0.5 rounded bg-accent">
                          <Text class="text-xs font-medium text-primary">{tr().botBadge}</Text>
                        </View>
                      )}
                    </View>

                    <View class="px-3.5 py-2.5 rounded-2xl bg-[#F4F5F7] border border-[#E7E9EE] gap-1.5">
                      {isPendingReply ? (
                        <View class="flex-row items-center gap-2 py-0.5">
                          <View class="flex-row items-center gap-1">
                            <View
                              class={`w-1.5 h-1.5 rounded-full ${
                                tick === 0 ? "bg-primary" : "bg-primary/30"
                              }`}
                            />
                            <View
                              class={`w-1.5 h-1.5 rounded-full ${
                                tick === 1 ? "bg-primary" : "bg-primary/30"
                              }`}
                            />
                            <View
                              class={`w-1.5 h-1.5 rounded-full ${
                                tick === 2 ? "bg-primary" : "bg-primary/30"
                              }`}
                            />
                          </View>
                          <Text class="text-xs text-muted-foreground">
                            {msg.stage || tr().waitingDefault}
                            {liveSec ? ` · ${liveSec}s` : ""}
                          </Text>
                        </View>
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
                            class="self-start px-2 py-0.5 rounded-md bg-background/85 border border-border/50"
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

                    {isStreamingText ? (
                      <View class="flex-row items-center gap-1.5 pl-1">
                        <View class="w-1.5 h-1.5 rounded-full bg-primary" />
                        <Text class="text-xs text-muted-foreground">{tr().streamingHint}</Text>
                      </View>
                    ) : null}

                    {msg.status === "done" && meta ? (
                      <Text class="text-xs text-muted-foreground pl-1">{meta}</Text>
                    ) : null}
                  </View>
                </View>
              );
            })}
            <View
              ref={(el) => {
                bottomAnchorRef = el;
              }}
              class="h-2"
            />
          </Scroll>

          {/* Bottom recipient bar + pill composer + micro-toolbar */}
          <View class="shrink-0 px-6 pb-3.5 pt-1 gap-2">
            {!pinnedToBottom() && activeMessages().length > 0 ? (
              <View class="items-center">
                <View
                  role="button"
                  accessibilityLabel={tr().backToBottom}
                  onPress={() => {
                    pinnedToBottom.set(true);
                    scrollToBottom(true);
                  }}
                  class="px-3 h-7 rounded-full bg-background border border-border shadow-sm items-center justify-center active:bg-muted"
                >
                  <Text class="text-xs font-medium text-primary">{tr().backToBottom}</Text>
                </View>
              </View>
            ) : null}
            {(activeRoom()?.members.length ?? 0) > 1 ? (
              <View class="flex-row flex-wrap items-center justify-between gap-2">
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

                <View
                  role="button"
                  accessibilityLabel={tr().spawnSubthread}
                  onPress={() => void handleSpawnSubthread()}
                  class="px-2.5 h-6 rounded-full bg-accent border border-primary/30 items-center justify-center active:bg-primary/15"
                >
                  <Text class="text-xs font-medium text-primary">{tr().spawnSubthread}</Text>
                </View>
              </View>
            ) : null}

            <View
              class={`flex-row items-center gap-2 pl-4 pr-2 py-2 rounded-full border shadow-sm ${
                roomBusy()
                  ? "bg-muted/50 border-border/70"
                  : "bg-background border-border"
              }`}
            >
              <View class="flex-1">
                <Input
                  ref={(el) => {
                    composerInputRef = el;
                  }}
                  value={draft()}
                  placeholder={
                    roomBusy()
                      ? tr().composerBusy
                      : tr().composerPlaceholder(activeRoom()?.title ?? "Tomo")
                  }
                  submitBehavior="submit"
                  onChange={({ value }) => draft.set(value)}
                  onSubmit={() => void handleSend()}
                  class="text-sm text-foreground"
                />
              </View>
              <View
                role="button"
                accessibilityLabel="Send"
                accessibilityState={{ disabled: !canSendNow() }}
                onPress={() => void handleSend()}
                class={`w-8 h-8 rounded-full items-center justify-center ${
                  canSendNow() ? "bg-primary active:bg-primary/90" : "bg-muted"
                }`}
              >
                <Text
                  class={`text-sm font-bold ${
                    canSendNow() ? "text-primary-foreground" : "text-muted-foreground"
                  }`}
                >
                  {roomBusy() ? "…" : "↑"}
                </Text>
              </View>
            </View>

            <View class="flex-row items-center justify-between px-1">
              <Text class="text-xs text-muted-foreground">
                📂 {activeRoom()?.work_dir || tr().blankWorkspace}
              </Text>
              {primaryMember() ? (
                <View
                  role="button"
                  accessibilityLabel={tr().engineModelLabel}
                  onPress={() => editingMember.set(primaryMember()!)}
                  class="flex-row items-center gap-1.5 px-2 h-6 rounded-md active:bg-muted"
                >
                  <Avatar
                    color={primaryMember()!.avatar_color}
                    glyph={primaryMember()!.avatar_glyph}
                    size={15}
                  />
                  <Text class="text-xs font-medium text-foreground">
                    {(activeRoom()?.members.length ?? 0) > 1
                      ? `${tr().steward} · ${primaryMember()!.alias}`
                      : primaryMember()!.alias}
                  </Text>
                  <Text class="text-xs font-medium text-primary">
                    {tr().thinkingShort(primaryMember()!.effort ?? "")}
                  </Text>
                </View>
              ) : null}
            </View>
          </View>
        </View>
      )}

      {/* Right Room Settings Drawer */}
      {activeView() === "chat" && drawerOpen() && activeRoom() ? (
        <Drawer
          room={activeRoom}
          subthreads={activeSubthreads}
          onClose={() => drawerOpen.set(false)}
          onInvite={() => {
            pickerMode.set("invite");
            pickerOpen.set(true);
          }}
          onEditMember={(m) => editingMember.set(m)}
          onOpenSubthread={(id) => selectRoom(id)}
          onSpawnSubthread={(m) => void handleSpawnSubthread(m)}
        />
      ) : null}

      {/* Create / Edit Reusable Agent Modal */}
      <AgentFormDialog
        open={agentFormOpen}
        editing={editingAgent}
        catalog={catalog}
        onClose={() => agentFormOpen.set(false)}
        onRefreshCatalog={() => void handleRefreshCatalog()}
        onSubmit={(data, id) => void handleSaveAgent(data, id)}
        onDelete={(id) => void handleDeleteAgent(id)}
      />

      {/* Centered 2-column Picker over USER-CREATED Agents */}
      <PickerDialog
        open={pickerOpen}
        mode={pickerMode}
        agents={agents}
        existingAgentIds={existingAgentIds}
        onClose={() => pickerOpen.set(false)}
        onCreateAgent={() => {
          editingAgent.set(null);
          agentFormOpen.set(true);
        }}
        onConfirm={(title, picked) => void handleConfirmPicker(title, picked)}
      />

      {/* Centered Member Profile Modal */}
      <MemberModal
        member={editingMember}
        canMakeSteward={() => (activeRoom()?.members.length ?? 0) > 1 && !activeRoom()?.parent_id}
        catalog={catalog}
        onClose={() => editingMember.set(null)}
        onSave={(mid, patch) => void handleSaveMemberPatch(mid, patch)}
      />

      {/* Centered Model Providers & Local CLI Settings Modal */}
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
