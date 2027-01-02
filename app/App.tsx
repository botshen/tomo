import { formatMessageFooter, toolTrail } from "./src/ui/toolTrail";
import { ToolTrail } from "./src/components/ToolTrail";
import { ThinkingBlock } from "./src/components/ThinkingBlock";
import { usageDetails } from "./src/usage";
import { batch, computed, effect, Image, keymap, List, mount, Scroll, signal, Text, token, View, windowSize } from "nsh";
import tomoIcon from "./assets/icon.png";
import type { InputRef, ListRef, ScrollEvent } from "nsh";
import { Input, TextView, ResizablePanel, ResizablePanelGroup } from "nsh/base";
import { ChatReference, CopyButton, SourceButton, referenceTarget, type ChatActions } from "./src/components/ChatReference";
import { CollaborationCard, chatTimeline, messageShape } from "./src/components/CollaborationCard";
import { ConversationPicker } from "./src/components/ConversationPicker";
import { conversationFrames, createPanelLayout, handleClass, thumbClass, type WindowFrame } from "./src/panelLayout";
import { createTileBoard, initialPanes, taskPanes } from "./src/tileBoard";
import { Application, Window, isAvailable as desktopAvailable } from "nsh/desktop";
import {
  createAgent,
  development,
  createRoom,
  deleteAgent,
  replyQuestion,
  setTeamMode,
  FALLBACK_CATALOG,
  fetchAgents,
  fetchCatalog,
  fetchConfig,
  fetchRuntimes,
  fetchHealth,
  retrySave,
  subscribeRoom,
  inviteMembers,
  refreshCatalog,
  saveConfig,
  saveLocale,
  sendMessage,
  spawnSubthread,
  updateAgent,
  updateMember,
  updateWorkspace,
  patchRoom,
} from "./src/api";
import {
  canSendInState,
  createHistoryCache,
  createInitialChatState,
  isPhaseBusy,
  transitionChatState,
} from "./src/chatFsm";
import type { StorageIssue } from "./src/roomStream";
import type { ChatEvent, ChatRoomState } from "./src/chatFsm";
import type { BotMood } from "./src/botAppearance";
import { Icon } from "./src/ui/Icon";
import { windowMessages } from "./src/ui/motion";
import { focusMainWindow, openAuxiliary, type WindowOrigin } from "./src/ui/windowFocus";
import { transcriptFrames } from "./src/ui/transcriptFrames";
import { ActionMenu, ToolbarAction, hint } from "./src/ui/Actions";
import {
  continuousSurface,
  glassMainAction,
  interactiveGlassPill,
  isDarkAppearance,
  paneComposer,
} from "./src/ui/glass";
import { settingsShortcut } from "./src/components/GeneralSettings";
import { Avatar, ConversationAvatar } from "./src/components/Avatar";
import { ProjectScope, shortWorkDir } from "./src/components/ProjectScope";
import { Home } from "./src/components/Home";
import { HOME_DRAFT, homeDraft } from "./src/home";
import { restoreAppearance } from "./src/ui/Appearance";
import { Drawer } from "./src/components/Drawer";
import { MemberModal } from "./src/components/MemberModal";
import { DeliveryReceipt } from "./src/components/DeliveryReceipt";
import { LiveActivityBar, PendingPill } from "./src/components/PendingPill";
import { PickerDialog } from "./src/components/PickerDialog";
import { SettingsDialog } from "./src/components/SettingsDialog";
import { WorkspaceDialog } from "./src/components/WorkspaceDialog";
import {
  activity, attentionCount, needsAttention, addressedMembers, addressedRun,
  conversationTitle, conversationTurn, composerHeight, plainPreview, type FocusTarget,
  isBusy, mentionedMembers, relatedQuestion, taskHistoryId, selectedCard,
  roomLabels, runHistory, shortTitle,
} from "./src/collaboration";
import { countLabel, failureText, roomPreview, statusDotClass, statusLabel, word } from "./src/collabText";
import { ContextShelf, ProgressNote, RunNotice, RunStopButton } from "./src/components/RunControls";
import { Switcher } from "./src/components/Switcher";
import { terminalAPI, type LocalTerminal } from "./src/terminal";
import { initialConversation, sidebarSections, sidebarTree } from "./src/sidebar";
import { eventLabel } from "./src/activity";
import { createInbox, InboxDialog } from "./src/components/InboxDialog";
import { ChangesButton, ReviewDialog } from "./src/components/Changes";
import { createMentionMenu, Recipients, MentionSuggestions } from "./src/components/Recipients";
import { createDraftRouting } from "./src/draftRouting";
import { createObserver, noteCommand } from "./src/observer";
import { ObserverNote } from "./src/components/ObserverNote";
import { createAttachmentDrafts, maxFile } from "./src/attachments";
import { AttachButton, AttachmentViewer, createFileViewer, DraftAttachments, MessageAttachments } from "./src/components/Attachments";
import { ThreadPanel } from "./src/components/ThreadPanel";
import { createTerminalDeck, TerminalPanel } from "./src/components/TerminalPanel";
import { TaskPanel } from "./src/components/TaskPanel";
import { WorkflowPicker } from "./src/components/WorkflowPicker";
import { applyWorkflowPrompt, directApiWorkspaceWarning, engineShortBadge, isDirectApiEngine, runsInPi } from "./src/workflows";
import { createScrollAnchorState, evaluateChatScroll } from "./src/scrollGuard";
import { local, locale, tr } from "./src/i18n";
import { engineName, memberSubtitle } from "./src/components/AgentIdentity";
import type {
  AgentProfile,
  CatalogItem,
  CLIStatus,
  LocalConfig,
  RunRecord,
  Outcome,
  RunSummary,
  Member,
  MemberPatch,
  Message,
  Room,
} from "./src/types";

function formatMeta(m: Message, full = false): string {
  const parts: string[] = [];
  if (m.engine) parts.push(engineName(m.engine));
  if (full && m.model && m.model !== m.engine) parts.push(m.model);
  if (m.elapsed_ms && m.elapsed_ms > 0) {
    parts.push(`${(m.elapsed_ms / 1000).toFixed(1)}s`);
  }
  if (!full && parts.length) return parts.join(" · ");
  if (m.tps && m.tps > 0) {
    parts.push(m.tps >= 100 ? `${Math.round(m.tps)} tok/s` : `${m.tps.toFixed(1)} tok/s`);
  }
  if (full && m.usage) return [parts.join(" · "), usageDetails(m.usage)].filter(Boolean).join("\n");
  if (m.completion_tokens && m.completion_tokens > 0) {
    parts.push(
      m.completion_tokens >= 1000
        ? `${(m.completion_tokens / 1000).toFixed(1)}k tokens`
        : `${m.completion_tokens} tokens`,
    );
  }
  return parts.join(" · ");
}

function hasMarkdownSyntax(text: string): boolean {
  if (text.includes("\n")) return true;
  return /[*_`~#[\]|>]/.test(text);
}

function messageMood(msg: Message): BotMood {
  if (msg.error || msg.status === "error") return "error";
  if ((msg.status === "waiting" || msg.status === "streaming") && !msg.content) return "thinking";
  if (msg.status === "streaming" && Boolean(msg.content)) return "speaking";
  return "idle";
}

export function App() {
  restoreAppearance();
  if (development && desktopAvailable) {
    Application.setQuitMode("lastWindowClosed");
    effect(() => { Window.get("main")?.set({ title: "Tomo Dev" }); });
  }
  // Zero built-in agents & zero built-in rooms by design!
  // Once the daemon has responded, keep the real client active even while
  // reconnecting. Local previews must never accept changes in its place.
  const connected = signal(false);
  const reconnecting = signal(false);
  const storage = signal<StorageIssue>("");
  const saving = signal(false);
  const retryFailed = signal(false);
  const retryHistory = async () => {
    if (saving()) return;
    saving.set(true);
    retryFailed.set(false);
    try {
      await retrySave();
      storage.set("");
    } catch {
      retryFailed.set(true);
    } finally {
      saving.set(false);
    }
  };
  const catalog = signal<CatalogItem[]>(FALLBACK_CATALOG);
  const clis = signal<CLIStatus[]>([]);
  const piInstalled = computed(() => clis().some((c) => c.engine === "pi" && c.available));
  let loadedConfig = false;
  let separateLocale = false;
  let configRevision = 0;
  let catalogRequest = 0;
  let appliedCatalog = 0;
  // Discovery may finish seconds after a provider was saved. Only a newer
  // successful request may replace the catalog already shown to the user.
  const applyCatalog = (request: number, items: CatalogItem[]) => {
    if (request <= appliedCatalog) return;
    appliedCatalog = request;
    catalog.set(items);
  };
  const localConfig = signal<LocalConfig>({ locale: "zh", openai_endpoints: [] });
  const agents = signal<AgentProfile[]>([]);
  const rooms = signal<Room[]>([]);
  const project = signal<string | undefined>(undefined);
  const names = computed(() => roomLabels(rooms()));
  const labelFor = (room?: Room) => names()(room);
  const windowWidth = () => windowSize().width;
  const narrowWindow = computed(() => windowWidth() < 660);
  const browse = signal(false);
  const navOnly = computed(() => narrowWindow() && browse());
  effect(() => { if (!narrowWindow()) browse.set(false); });
  const activeView = signal<"chat" | "home">("chat");
  const home = homeDraft(agents);
  const activeRoomId = signal<string>("");
  const roomStates = signal<Record<string, ChatRoomState>>({});
  const retainHistories = createHistoryCache();
  // Keep the displayed chat intact until the new subscription has its
  // first snapshot. A second click replaces the pending destination.
  const pendingRoom = signal("");
  const subscribedRoom = computed(() => pendingRoom() || activeRoomId());
  const readingAt = new Map<string, string>();

  const drafts = signal<Record<string, string>>({});
  const attachments = createAttachmentDrafts();
  const fileViewer = createFileViewer();
  const composerInset = signal(124);
  const writeDraft = (id: string, text: string) => drafts.update((prev) => ({ ...prev, [id]: text }));
  const draft = computed(() => drafts()[activeRoomId()] ?? "");
  const routing = createDraftRouting();
  const notes = createObserver((id, text) => {
    quoteDraft(id,text);
    if (activeRoomId()===id && !tileIds().length) {
      setTimeout(() => {
        if (activeRoomId()===id) {
          composerInputRef?.focus();
          composerInputRef?.setSelection(draft().length);
        }
      }, 50);
    } else {
      quotedDraft.set(id);
      setTimeout(() => { if (quotedDraft() === id) quotedDraft.set(""); }, 350);
    }
  });
  const target = () => routing.read(activeRoomId()).target;
  const choose = (to: string) => routing.choose(activeRoomId(), to);
  const peekId = signal("");
  const peekRun = signal("");
  const sourceRun = signal("");
  const detached = signal<string[]>([]);
  const terminalOpen = signal(false);
  const terminalTarget = signal("");
  const panels = createPanelLayout();
  const board = createTileBoard(rooms, activeRoomId, terminalOpen, panels.dock);
  const choosePane = signal(false);
  const tiles = board.ids;
  // Keep the chosen comparison intact when the window temporarily narrows.
  const tileIds = computed(() => windowSize().width < 790 ? [] : board.visible());
  const auxRooms = computed(() => {
    const ids = [peekId(), ...detached(), ...tileIds()].filter((id) => id && id !== activeRoomId());
    return [...new Set(ids)].sort().join(",");
  });
  const tasksOpen = signal(false);
  const viewedTask = signal("");
  const inboxOpen = signal(false);
  const switcherOpen = signal(false);
  const highlighted = signal("");
  const focusTarget = signal<FocusTarget | null>(null);
  const inbox = createInbox(rooms);
  const activeTasks = computed(() => activity(rooms()));
  const pendingTasks = computed(() => activeTasks().filter((entry) => needsAttention(entry.run)));
  const pendingCount = computed(() => attentionCount(pendingTasks()));
  const unreadResults = computed(() => inbox.unread().length);
  // Only count roots as completed. Their nested jobs and issues appear on
  // the same outcome card. Restoring the initial snapshot never marks old results new.
  let previousRoots=new Map<string,string>();
  effect(()=>{
    const next=new Map<string,string>();
    for (const {run} of activeTasks()) if(run.id===run.root_id)next.set(run.id,run.room_id);
    const ended=[...previousRoots.keys()].filter(id=>!next.has(id));
    if(ended.length){
      const shown=new Set([...(activeView()==="chat" && !navOnly() ? (tileIds().length ? tileIds() : [activeRoomId()]) : []),...detached(),peekId()]);
      inbox.completed(ended,ended.filter(id=>!shown.has(previousRoots.get(id)??"")));
    }
    previousRoots=next;
  });
  const focusedRooms = signal(false);
  const shellRooms = signal<string[]>([]);
  const hasDraft = (id: string) => !!drafts()[id]?.trim() || attachments.has(id);
  const filedOpen = signal(false);
  const sidebar = computed(() => sidebarSections(rooms(), {
    project: project(),
    shown: [activeRoomId(), peekId(), ...detached(), ...tiles(), ...shellRooms(), ...attachments.rooms(), terminalOpen() ? terminalTarget() : ""],
    drafts: drafts(),
    focused: focusedRooms(),
  }));
  const topRooms = computed(() => sidebar().primary);
  const groupExpanded = signal<Record<string, boolean>>({});
  const toggleGroup = (rootId: string, currentlyExpanded: boolean) =>
    groupExpanded.update((prev) => ({ ...prev, [rootId]: !currentlyExpanded }));
  const sidebarGroups = computed(() => {
    const pinned = new Set<string>();
    if (activeRoomId()) pinned.add(activeRoomId());
    if (peekId()) pinned.add(peekId());
    for (const [id, text] of Object.entries(drafts())) {
      if (text?.trim()) pinned.add(id);
    }
    for (const id of attachments.rooms()) {
      if (id) pinned.add(id);
    }
    return sidebarTree(topRooms(), rooms(), {
      focused: focusedRooms(),
      expandedMap: groupExpanded(),
      pinnedIds: pinned,
    });
  });
  const warning = signal("");
  const sourceMessage = signal("");
  const citation = signal<Message | null>(null);
  const drawerOpen = signal(false);
  const pickerOpen = signal(false);
  let pickCreatedAgent: ((id: string) => void) | undefined;
  const pickerMode = signal<"create" | "invite" | "home">("create");
  const settingsEntry = signal<"general" | "new-agent" | null>(null);
  const workspaceOpen = signal(false);
  const editingMember = signal<Member | null>(null);
  const expandedThinking = signal<Record<string, boolean>>({});
  const fullThinking = signal<Record<string, boolean>>({});
  const workspaceDiff = signal<{ room: Room; file?: string } | null>(null);
  const pinnedToBottom = signal(true);

  let chatListRef: ListRef | null = null;
  let composerInputRef: InputRef | null = null;


  const getRoomState = (roomId: string): ChatRoomState =>
    roomStates()[roomId] ?? createInitialChatState();

  const dispatchRoom = (roomId: string, event: ChatEvent) => {
    if (event.type === "MESSAGE_UPSERT") toolTrail.observe(event.message);
    if (event.type === "SNAPSHOT" || event.type === "SERVER_SYNC") {
      for (const m of event.messages) toolTrail.observe(m);
    }
    const existing = roomStates()[roomId];
    const cur = existing ?? createInitialChatState();
    const res = transitionChatState(cur, event);
    // Even a confirmed empty history is a cache hit.
    const confirmed = event.type === "SNAPSHOT" || event.type === "SERVER_SYNC";
    if (!res.changed && (existing || !confirmed)) return res;
    roomStates.update((prev) => ({ ...prev, [roomId]: res.state }));
    return res;
  };

  const upsertRoom = (room: Room) => {
    rooms.update((list) => [room, ...list.filter((r) => r.id !== room.id)]);
  };

  const scrollToBottom = (animated: boolean) => {
    chatListRef?.scrollToEnd({ animated });
  };

  let scrollAnchor = createScrollAnchorState();
  const handleChatScroll = (e: ScrollEvent) => {
    const res = evaluateChatScroll(scrollAnchor, pinnedToBottom(), e);
    if (pinnedToBottom() !== res.pinned) {
      pinnedToBottom.set(res.pinned);
    }
    if (res.followBottom) {
      scrollToBottom(false);
    }
  };

  const activeRoom = computed(() => rooms().find((r) => r.id === activeRoomId()));
  const mentions = createMentionMenu({
    room: activeRoom, target, draft,
    onPick: (text) => {
      choose("");
      writeDraft(activeRoomId(), text);
      composerInputRef?.focus();
      composerInputRef?.setSelection(text.length);
    },
  });
  // Memoize structural booleans so room_updated SSE events never remount the
  // chat transcript List, composer, side thread panel, or settings drawer.
  const showTaskHistory = computed(() => activeView() === "chat" && tasksOpen() && !!activeRoom());
  const showDrawer = computed(() => activeView() === "chat" && drawerOpen() && !!activeRoom());
  const hasContextShelf = computed(() => (activeRoom()?.context_count ?? 0) > 0);
  const hasCopyBase = computed(() => !!activeRoom()?.copy_base);
  const isMultiMember = computed(() => (activeRoom()?.members.length ?? 0) > 1);
  const activeRoomState = computed(() => {
    const rm = activeRoom();
    return rm ? getRoomState(rm.id) : createInitialChatState();
  });
  const loadingMessages = computed(() => connected() && !roomStates()[activeRoomId()]);
  const activePhase = computed(() => activeRoomState().phase);
  const peekRoom = computed(() => rooms().find((r) => r.id === peekId()));
  const peekMessages = computed(() => getRoomState(peekId()).messages);
  const peekDraft = computed(() => drafts()[peekId()] ?? "");
  const roomBusy = computed(() => isBusy(activeRoom()) || isPhaseBusy(activePhase()));
  const audience = computed(() => addressedMembers(activeRoom(),target(),draft()));
  const currentRun = computed(() => addressedRun(activeRoom(), target(), draft()));
  const chooseMember = (id: string, toggle = true) => {
    const room = activeRoom();
    if (!room) return;
    const member = room.members.find(m => m.id === id);
    if (!member) return;
    const names = mentionedMembers(room.members, draft());
    if (names.length) {
      if (!names.some(m => m.id === id)) writeDraft(room.id, draft().trimEnd() + " @" + member.alias + " ");
      choose("");
    } else {
      choose(toggle && target() === id ? "" : id);
    }
    composerInputRef?.focus();
    composerInputRef?.setSelection(draft().length);
  };
  const roomQuestion = computed(() => activeRoom()?.active_runs?.find((r) => r.status === "waiting_input" && r.id !== currentRun()?.id));
  const waiting = computed(() => relatedQuestion(rooms(), activeRoom()));
  const showPeekPanel = computed(() => activeView() === "chat" && !!peekRoom());
  const showStopAction = computed(() => !!currentRun() && !hasDraft(activeRoomId()));
  const directApiHintText = computed(() =>
    directApiWorkspaceWarning(audience(), activeRoom()?.work_dir, locale() === "en", (m) =>
      runsInPi(m, localConfig().openai_endpoints ?? [], piInstalled(), activeRoom()?.work_dir)),
  );
  const hasDirectApiHint = computed(() => !!directApiHintText());
  const showWaitingBanner = computed(
    () => !!waiting() && (waiting()?.room.id !== peekId() || (!!peekRun() && peekRun() !== waiting()?.run.id)),
  );
  const showRoomQuestionBanner = computed(() => !!roomQuestion() && !currentRun()?.question);
  const canSendNow = computed(() => !pendingRoom() && !loadingMessages() && (noteCommand(draft()) ? !notes.read(activeRoomId()).pending :
    !!audience().length && currentRun()?.status !== "stopping" &&
    attachments.ready(activeRoomId()) && (connected()
      ? activePhase() !== "submitting" && hasDraft(activeRoomId())
      : !attachments.has(activeRoomId()) && canSendInState(activeRoomState(), draft()))));
  const paneOpen = computed(() => !!peekId() || tasksOpen() || drawerOpen());
  const hideSidebar = computed(() => narrowWindow() ? !navOnly() : activeView() === "chat" && (
    tileIds().length > 0 || terminalOpen() && windowWidth() < 1430 || paneOpen() && windowWidth() < 1100
  ));
  const terminalOverlay = () => tileIds().length ? !board.dockWidth() : windowWidth() < 910;
  const panelShown = () => activeView() === "chat" && (terminalOpen() ? !terminalOverlay() : paneOpen());
  const detailOnly = computed(() => panelShown() && windowWidth() < 790);
  const rightPanel = () => terminalOpen() ? tileIds().length ? "dock" : "terminal" : drawerOpen() ? "settings" : tasksOpen() ? "tasks" : "preview";
  const rightWidth = () => rightPanel() === "dock" ? board.dockWidth() : panels.size(rightPanel());
  const chatWidth = signal(windowWidth());
  const compact = computed(() => chatWidth() < 690);
  const boardHeight = signal(0);
  const draftTextHeight = signal(0);
  const draftTextWidth = signal(0);
  const roomSubtitle = (room?: Room) => {
    if (!room) return "";
    const names = room.members.map(m => m.alias).join("、");
    const detail = room.members.length === 1 ? memberSubtitle(room.members[0]) : names;
    return detail === conversationTitle(room) ? tr().membersCount(room.members.length) : detail;
  };
  const primaryMember = computed(() => audience().length === 1 ? audience()[0] : undefined);
  const primaryInPi = computed(() =>
    runsInPi(primaryMember(), localConfig().openai_endpoints ?? [], piInstalled(), activeRoom()?.work_dir));
  const modelLabel = computed(() => {
    const room = activeRoom();
    const member = primaryMember();
    const detail = room?.copy_base ? word("copyMode")
      : room?.delegated && !room.shared_tools ? word("readOnly")
      : member?.effort ? tr().thinkingShort(member.effort) : "";
    return [member?.alias, detail].filter(Boolean).join(" · ");
  });
  const activeMessages = windowMessages(activeRoomId, () => activeRoomState().messages);
  const turn = computed(() => conversationTurn(activeRoom(), activeMessages(), currentRun()?.id));
  const originRoom = computed(() => {
    const pid = turn().source || activeRoom()?.parent_id;
    return pid ? rooms().find((r) => r.id === pid) : undefined;
  });
  const hasOriginRoom = computed(() => !!originRoom());
  const relatedRooms = computed(() => {
    const rm = activeRoom();
    if (!rm) return [];
    return rooms().filter((r) => r.parent_id === rm.id || rm.linked_room_ids?.includes(r.id));
  });
  const timeline = computed(() => chatTimeline(activeMessages(), sourceMessage() || highlighted(), activeRoom()));
  const memberLiveMood = (memberId: string): BotMood => {
    const list = activeMessages();
    for (let i = list.length - 1; i >= 0; i--) {
      const m = list[i];
      if (m.author_kind === "bot" && m.member_id === memberId) {
        return messageMood(m);
      }
    }
    return "idle";
  };
  const existingAgentIds = computed(() => {
    const rm = activeRoom();
    return rm ? rm.members.map((m) => m.agent_id || m.id) : [];
  });
  // Local CLI discovery can take seconds. A slow catalog must not hide the
  // roster, or briefly tell an existing user to create their first teammate.
  const preview = signal(false);
  const rosterLoaded = signal(false);
  const roomsLoaded = signal(false);
  const metadataRevision = signal(0);
  const opening = computed(() => !preview() && !activeRoom() &&
    (!roomsLoaded() || !rosterLoaded()));
  const mainSurface = computed<"opening" | "home" | "tiles" | "chat">(() => {
    if ((activeView() === "home" && !rosterLoaded() && !preview()) || opening()) return "opening";
    if (activeView() === "home" || !activeRoom()) return "home";
    if (tileIds().length > 0) return "tiles";
    return "chat";
  });
  let disconnected = false;
  effect(() => {
    let alive = true;
    let retry: ReturnType<typeof setTimeout> | undefined;
    const initialize = async () => {
      const ok = await fetchHealth();
      if (!alive) return;
      preview.set(!ok);
      if (ok) connected.set(true);
      else retry = setTimeout(() => void initialize(), 5000);
    };
    void initialize();
    return () => {
      clearTimeout(retry);
      alive = false;
    };
  });

  effect(() => {
    if (!connected()) return;
    metadataRevision();
    let alive = true;
    const timers = new Set<ReturnType<typeof setTimeout>>();
    function sync<T>(read: () => Promise<T>, accept: (value: T) => void) {
      const load = async () => {
        try {
          const result = await read();
          if (alive) accept(result);
        } catch {
          if (!alive) return;
          const timer = setTimeout(() => {
            timers.delete(timer);
            void load();
          }, 5000);
          timers.add(timer);
        }
      };
      void load();
    }
    sync(fetchAgents, items => batch(() => {
      agents.set(items);
      rosterLoaded.set(true);
    }));
    const revision = configRevision;
    sync(fetchConfig, res => {
      if (res.clis) clis.set(res.clis);
      if (res.config && revision === configRevision) {
        localConfig.set(res.config);
        loadedConfig = true;
        separateLocale = !!res.locale_update;
        if (res.config.locale === "en" || res.config.locale === "zh") locale.set(res.config.locale);
      }
    });
    const request = ++catalogRequest;
    sync(fetchCatalog, items => applyCatalog(request, items));
    return () => {
      alive = false;
      for (const timer of timers) clearTimeout(timer);
    };
  });

  // A single subscription owns the sidebar and the selected room's history.
  effect(() => {
    if (!connected()) return;
    const id = subscribedRoom();
    const extras = auxRooms().split(",").filter(Boolean);
    const frames = transcriptFrames((event) => {
      if (subscribedRoom() !== id) return;
      if (event.type === "observer_changed") {
        void notes.refresh(event.room_id);
      } else if (event.type === "storage_changed") {
        storage.set(event.storage ?? "");
        retryFailed.set(false);
      } else if (event.type === "snapshot") {
        roomStates.update(prev => retainHistories(prev, [id, ...extras]));
        notes.snapshot([id,...extras],event.observer_rooms);
        if ("storage" in event) storage.set(event.storage ?? "");
        terminals.refresh();
        const list = event.rooms ?? [];
        batch(() => {
          rooms.set(list);
          roomsLoaded.set(true);
          for (const other of extras) {
            if (event.histories && other in event.histories) {
              dispatchRoom(other, { type: "SNAPSHOT", messages: event.histories[other] ?? [] });
            }
          }
          if (id && list.some((r) => r.id === id)) {
            dispatchRoom(id, { type: "SNAPSHOT", messages: event.messages ?? [] });
            if (pendingRoom() === id) selectRoom(id);
          } else {
            pendingRoom.set("");
            activeRoomId.set(initialConversation(list));
          }
        });
      } else if (event.type === "room_updated") {
        upsertRoom(event.room);
        if (!id) activeRoomId.set(event.room.id);
      } else if (event.type === "message_upsert" && (event.room_id === id || extras.includes(event.room_id))) {
        dispatchRoom(event.room_id, { type: "MESSAGE_UPSERT", message: event.message });
      } else if (event.type === "terminal_changed") {
        void terminals.changed(event.room_id, event.terminal_id, event.view);
      } else if (event.type === "open_rooms") {
        if (event.view === "tiles") openTiles(event.room_id, event.room_ids);
        else {
          const first = event.view === "side" ? 1 : 0;
          if (first && event.room_ids[0]) openPeek(event.room_ids[0]);
          const ids = event.room_ids.slice(first);
          const area = desktopAvailable ? Window.get("main")?.state()?.display?.visibleBounds : undefined;
          const frames = conversationFrames(area, ids.length);
          ids.forEach((id, index) => detachRoom(id, frames[index], "service"));
        }
      } else if (event.type === "open_room") {
        visitRoom(event.room_id, event.view, event.message_id, "service");
      }
    });
    const stop = subscribeRoom(id, frames.receive, extras, (online) => {
      if (!online) frames.flush();
      reconnecting.set(!online);
      if (online && disconnected) metadataRevision.update(value => value + 1);
      disconnected = !online;
      // A healthy SSE snapshot includes the latest storage state.
      if (online) {
        storage.set("");
        retryFailed.set(false);
      }
    });
    return () => {
      frames.discard();
      stop();
    };
  });

  effect(() => {
    const msg = sourceMessage() || (sourceRun() && runHistory(activeMessages(), sourceRun())[0]?.id);
    if (!msg) return;
    const index = timeline().findIndex((m) => m.id === msg || m.assignments?.some(a => a.id === msg));
    if (index === -1) return;
    const timer = setTimeout(() => {
      chatListRef?.scrollToIndex({ index, viewPosition: 0.35, animated: false });
      highlighted.set(msg);
      sourceMessage.set("");
      sourceRun.set("");
    }, 60);
    return () => clearTimeout(timer);
  });

  effect(() => {
    if (!highlighted()) return;
    const timer = setTimeout(() => highlighted.set(""), 3000);
    return () => clearTimeout(timer);
  });

  // Initial list measurement and animated jumps can briefly report an
  // offset away from the end. Keep reading anchors live, delay only the UI.
  const backToBottomRoom = signal("");
  effect(() => {
    const room = activeRoomId();
    backToBottomRoom.set("");
    if (!room || pinnedToBottom() || loadingMessages()) return;
    const timer = setTimeout(() => backToBottomRoom.set(room), 180);
    return () => clearTimeout(timer);
  });

  const selectRoom = (roomId: string, messageId = "", runId = "") => batch(() => {
    if (!roomId) return;
    terminalOpen.set(false);
    board.close();
    choosePane.set(false);
    peekId.set("");
    tasksOpen.set(false);
    warning.set("");
    drawerOpen.set(false);
    browse.set(false);
    activeView.set("chat");
    if (roomId !== activeRoomId()) chatListRef = null;
    if (messageId || runId) readingAt.delete(roomId);
    if (project() !== undefined && (rooms().find(r=>r.id===roomId)?.work_dir ?? "") !== project()) project.set(undefined);
    activeRoomId.set(roomId);
    pendingRoom.set("");
    pinnedToBottom.set(!messageId && !runId && !readingAt.has(roomId));
    highlighted.set("");
    focusTarget.set(null);
    sourceRun.set(runId);
    sourceMessage.set(messageId);
  });

  const switchChat = (id: string) => {
    if (!connected() || roomStates()[id] || id === activeRoomId() || activeView() !== "chat" ||
        tiles().length || panelShown()) {
      selectRoom(id);
    } else {
      pendingRoom.set(id);
    }
  };
  effect(() => {
    const id = pendingRoom();
    if (!id) return;
    // Don't hold the previous chat on a slow or disconnected service.
    const timeout = setTimeout(() => {
      if (pendingRoom() === id) selectRoom(id);
    }, 200);
    return () => clearTimeout(timeout);
  });

  // An active card points to one run, even if the same room has other
  // people working. Never repoint a draft someone is already composing.
  const followTask = (id: string, runId = "") => {
    const room = rooms().find((r) => r.id === id);
    const run = room?.active_runs?.find((r) => r.id === runId);
    if (room && run && room.members.length > 1 && !hasDraft(id)) {
      routing.choose(id, run.member_id);
    }
    return taskHistoryId(room, runId);
  };
  const openPeek = (id: string, runId = "") => {
    browse.set(false);
    terminalOpen.set(false);
    board.close();
    activeView.set("chat");
    const historical = followTask(id, runId);
    if (id === activeRoomId() || !connected() || windowSize().width < 790) {
      selectRoom(id, "", historical);
      return;
    }
    peekRun.set(historical);
    tasksOpen.set(false);
    drawerOpen.set(false);
    peekId.set(id);
  };

  const openAssignment = (m: Message) => {
    if (!m.subthread_id) return;
    const here = activeRoomId();
    const readingHistory = !pinnedToBottom();
    openPeek(m.subthread_id, m.run_id);
    // A narrower main column reflows long reports. Keep the tapped card in
    // sight in history, without breaking bottom-follow on an active chat.
    if (readingHistory && here === activeRoomId() && peekId() === m.subthread_id) {
      sourceMessage.set(m.id);
    }
  };

  const closePreview = async () => {
    const roomId = activeRoomId();
    const preview = peekId();
    const list = chatListRef;
    if (!list || pinnedToBottom()) {
      peekId.set("");
      return;
    }
    // Remember what the reader actually scrolled to in the meantime, even
    // if they moved past the assignment that opened the preview.
    const position = await list.measureScrollPosition().catch(() => null);
    if (activeRoomId() !== roomId || peekId() !== preview) return;
    const anchor = position && timeline()[position.index]?.id;
    peekId.set("");
    if (!position || !anchor) return;
    setTimeout(() => {
      if (activeRoomId() !== roomId || panelShown() || tileIds().length || activeView() !== "chat") return;
      const index = timeline().findIndex((row) => row.id === anchor);
      if (index >= 0) chatListRef?.scrollToIndex({index, viewOffset: -position.offset, animated: false});
    }, 60);
  };

  const visitRun = (run: RunSummary) => {
    inboxOpen.set(false);
    selectRoom(run.room_id);
    followTask(run.room_id, run.id);
    focusMainWindow();
    setTimeout(() => composerInputRef?.focus(), 60);
  };

  const showInbox = () => {
    focusMainWindow();
    switcherOpen.set(false);
    inboxOpen.update((v) => !v);
  };
  const anotherDialog = () => !!fileViewer.current() || !!citation() || !!settingsEntry() || workspaceOpen() ||
    pickerOpen() || !!editingMember();
  const switchView = () => {
    if (!connected() || anotherDialog()) return;
    focusMainWindow();
    inboxOpen.set(false);
    switcherOpen.update(v => !v);
  };
  const showHome = () => {
    if (anotherDialog()) return;
    batch(() => {
      pendingRoom.set("");
      board.close();
      terminalOpen.set(false);
      peekId.set("");
      tasksOpen.set(false);
      drawerOpen.set(false);
      inboxOpen.set(false);
      switcherOpen.set(false);
      browse.set(false);
      activeView.set("home");
    });
  };
  const openSettings = () => {
    if (anotherDialog() || choosePane()) return;
    focusMainWindow();
    batch(() => {
      switcherOpen.set(false);
      inboxOpen.set(false);
      settingsEntry.set("general");
    });
  };
  keymap.bind(settingsShortcut, openSettings);
  keymap.bind("mod+shift+h", showHome);
  keymap.bind("mod+k", switchView);
  keymap.bind("mod+shift+i", () => { if (!anotherDialog()) showInbox(); });
  keymap.bind("mod+shift+u", () => {
    if (anotherDialog()) return;
    switcherOpen.set(false);
    const first = pendingTasks()[0];
    if (first?.run.approval_count) {
      if (!inboxOpen()) showInbox();
      else inbox.attention.update(n=>n+1);
    } else if (first) visitRun(first.run);
    else if (!inboxOpen()) showInbox();
  });

  const openTiles = (id: string, picked?: string[], remember = false) => {
    const item = rooms().find((r) => r.id === id);
    if (!item) return;
    const initial = picked ? [id, ...picked] : initialPanes(item, rooms(), getRoomState(id).messages);
    const restoreDock = terminalOpen() && terminalTarget() === id;
    selectRoom(id);
    board.open(id, initial, remember);
    if (remember && tiles().length === 1 && rooms().length > 1) choosePane.set(true);
    if (restoreDock) terminalOpen.set(true);
  };
  const openTaskTiles = (runs: RunRecord[]) => {
    const {ids,history} = taskPanes(runs);
    if (!ids.length) return;
    selectRoom(ids[0]);
    board.open(ids[0],ids,false,history);
  };
  const toggleTile = board.toggle;

  const detachRoom = (id: string, frame?: WindowFrame, origin: WindowOrigin = "user") => {
    const room = () => rooms().find((r) => r.id === id);
    if (!room()) return;
    try {
      if (!desktopAvailable) throw new Error("desktop unavailable");
      const key = "conversation-" + id;
      const view = openAuxiliary(origin, () => (
        <ThreadPanel rooms={rooms} notes={notes} attachments={attachments} actions={chatActions} onQuote={addDiff} onReview={showInbox} variant="window" focusTarget={focusTarget} onLocate={target => focusTarget.set(target)} room={room} label={() => labelFor(room())}
          messages={() => getRoomState(id).messages} draft={() => drafts()[id] ?? ""}
          submitting={() => getRoomState(id).phase === "submitting"}
          onDraft={(s) => writeDraft(id, s)}
          routing={routing} onSend={() => sendInRoom(room())}
          onClose={() => Window.get(key)?.close()}
          onOpen={(next, msg) => { selectRoom(next, msg); focusMainWindow(); }}
          onPeek={(next, runId) => {
            if (followTask(next, runId)) {
              openPeek(next, runId);
              focusMainWindow();
            } else detachRoom(next);
          }} />
      ), {
        id: key, kind: "normal", title: `Tomo · ${labelFor(room())}`,
        defaultSize: frame?.size ?? { width: 510, height: 680 }, defaultPosition: frame?.origin,
        minSize: { width: 350, height: frame ? 350 : 400 },
        restoreBounds: true, resizable: true,
      });
      if (!view) return;
      detached.update((ids) => [...new Set([...ids, id])]);
      view.on("close", () => detached.update((ids) => ids.filter((k) => k !== id)));
      if (peekId() === id) void closePreview();
    } catch {
      openPeek(id);
      warning.set(word("windowFailed"));
    }
  };

  const visitRoom = (id: string, mode: "main" | FocusTarget["view"], message = "", origin: WindowOrigin = "user") => {
    if (mode === "main") return selectRoom(id, message);
    if (mode === "window") {
      detachRoom(id, undefined, origin);
      if (!detached().includes(id)) mode = "side";
    } else if (mode === "tiles") openTiles(id);
    else openPeek(id);
    if (mode === "side" && peekId() !== id && message) return selectRoom(id, message);
    focusTarget.set(message ? {room:id, view:mode, message} : null);
  };
  effect(() => {
    if (!focusTarget()) return;
    const timer = setTimeout(() => focusTarget.set(null), 4000);
    return () => clearTimeout(timer);
  });

  const terminalRoom = computed(() => rooms().find((r) => r.id === terminalTarget()));
  const showTerminal = (id: string) => {
    const onBoard = tileIds().includes(id);
    if (!onBoard && (activeRoomId() !== id || activeView() !== "chat")) selectRoom(id);
    tasksOpen.set(false);
    drawerOpen.set(false);
    peekId.set("");
    terminalTarget.set(id);
    terminalOpen.set(true);
  };
  const toggleDock = (id: string) => {
    if (terminalOpen() && terminalTarget() === id) terminalOpen.set(false);
    else showTerminal(id);
  };
  effect(() => {
    if (terminalOpen() && !tiles().length && activeRoomId() !== terminalTarget()) {
      terminalOpen.set(false);
    }
  });
  const quoteDraft=(id:string,text:string)=>{
    if(!rooms().some(r=>r.id===id))throw new Error(word("unavailable"));
    const prior = drafts()[id] ?? "";
    const next = prior ? prior.trimEnd() + "\n\n" + text : text;
    if (Array.from(next).length > 24000) throw new Error(word("excerptLong"));
    writeDraft(id,next);
  };
  // Keep a comparison open when the referenced message or draft is
  // already visible. Never replace a different team's panel implicitly.
  const quotedDraft = signal("");
  const chatActions: ChatActions = {
    focusDraft: quotedDraft,
    sourceName: (id) => labelFor(rooms().find((rm) => rm.id === id)),
    cite: (message) => {
      citation.set(message);
      focusMainWindow();
    },
    source: (message) => {
      const dest = referenceTarget(message);
      if (!dest.room || !rooms().some((r) => r.id === dest.room)) return;
      focusMainWindow();
      if (tileIds().includes(dest.room) && dest.message) {
        const history = board.history()[dest.room];
        if (history && !runHistory(getRoomState(dest.room).messages, history).some((m) => m.id === dest.message)) {
          board.latest(dest.room);
        }
        focusTarget.set({ room: dest.room, view: "tiles", message: dest.message });
      } else if (peekId() === dest.room && dest.message) {
        peekRun.set("");
        focusTarget.set({ room: dest.room, view: "side", message: dest.message });
      } else {
        selectRoom(dest.room, dest.message, dest.message ? "" : message.source_run_id);
      }
    },
  };
  const citeInChat = (id: string, quote: string) => {
    quoteDraft(id, quote);
    if (tileIds().includes(id)) {
      board.latest(id);
    } else if (peekId() === id) {
      peekRun.set("");
    } else if (tiles().length || activeRoomId() !== id) {
      selectRoom(id);
    }
    if (!tiles().length && activeRoomId() === id) {
      setTimeout(() => {
        composerInputRef?.focus();
        composerInputRef?.setSelection(draft().length);
      }, 80);
    } else {
      quotedDraft.set(id);
      setTimeout(() => { if (quotedDraft() === id) quotedDraft.set(""); }, 350);
    }
  };
  const addDiff=(id:string,text:string)=>{
    quoteDraft(id,text);
    inboxOpen.set(false);
    switcherOpen.set(false);
    selectRoom(id);
    focusMainWindow();
    setTimeout(()=>composerInputRef?.focus(),80);
  };
  const terminals = createTerminalDeck(showTerminal, (text) => warning.set(text), (id, text) => {
    quoteDraft(id,text);
    showTerminal(id);
    focusMainWindow();
    if (tiles().length) {
      board.latest(id);
      quotedDraft.set(id);
      setTimeout(() => quotedDraft.set(""), 350);
    } else setTimeout(() => composerInputRef?.focus(), 80);
  });

  effect(() => {
    if (!connected()) {
      shellRooms.set([]);
      return;
    }
    terminals.revision();
    let alive = true;
    void terminalAPI.list("").then(({ terminals }) => {
      if (alive) shellRooms.set([...new Set((terminals ?? []).filter((t) => !t.ended).map((t) => t.room_id))]);
    }).catch(() => {});
    return () => { alive = false; };
  });

  const visitTerminal = (term: LocalTerminal, separate: boolean) => {
    if (separate) terminals.detach(term);
    else {
      if (desktopAvailable) Window.get("pty-" + term.id)?.close();
      showTerminal(term.room_id);
      terminals.choose(term.room_id, term.id);
    }
  };

  const visitOutcome = (row:Outcome,details:boolean) => {
    inboxOpen.set(false);
    selectRoom(row.room_id,row.message_id??"",row.message_id?"":row.id);
    if(details){viewedTask.set(row.id); tasksOpen.set(true);}
  };
  const openTaskPanel = () => {
    viewedTask.set("");
    terminalOpen.set(false);
    peekId.set("");
    drawerOpen.set(false);
    tasksOpen.update((v) => !v);
  };

  const toggleRoomInfo = () => {
    terminalOpen.set(false);
    peekId.set("");
    tasksOpen.set(false);
    drawerOpen.update(v => !v);
  };
  const toggleTerminal = () => terminalOpen() ? terminalOpen.set(false) : showTerminal(activeRoomId());
  const newAgent = () => settingsEntry.set("new-agent");
  const newChat = () => {
    pickerMode.set("create");
    pickerOpen.set(true);
  };
  const savingConfig = signal(false);
  const handleSaveConfig = async (next: LocalConfig) => {
    if (!connected()) {
      localConfig.set(next);
      return;
    }
    // Never replace an unseen configuration with the preview defaults.
    if (!loadedConfig || savingConfig()) throw new Error(tr().configUnavailable);
    savingConfig.set(true);
    try {
      const res = await saveConfig(next);
      ++configRevision;
      localConfig.set(res.config);
      applyCatalog(++catalogRequest, res.items ?? []);
    } finally {
      savingConfig.set(false);
    }
  };

  const handleSaveLocale = async (next: NonNullable<LocalConfig["locale"]>) => {
    // Dev can load a new frontend while the previous daemon is still working.
    if (!separateLocale) return handleSaveConfig({ ...localConfig(), locale: next });
    if (savingConfig()) throw new Error(tr().configUnavailable);
    savingConfig.set(true);
    try {
      await saveLocale(next);
      ++configRevision;
      localConfig.update(cfg => ({ ...cfg, locale: next }));
    } finally {
      savingConfig.set(false);
    }
  };

  const handleRefreshCatalog = async () => {
    if (!connected()) return;
    const request = ++catalogRequest;
    applyCatalog(request, await refreshCatalog());
  };

  const handleSaveAgent = async (
    data: Omit<AgentProfile, "id" | "created_at" | "updated_at">,
    editId?: string,
  ) => {
    if (connected()) {
      if (editId) {
        const updated = await updateAgent(editId, data);
        agents.update((prev) => prev.map((a) => (a.id === updated.id ? updated : a)));
      } else {
        const created = await createAgent(data);
        agents.update((prev) => [created, ...prev]);
        pickCreatedAgent?.(created.id);
      }
      return;
    }
    if (editId) {
      agents.update((prev) => prev.map((a) => (a.id === editId ? { ...a, ...data } : a)));
    } else {
      const localAg: AgentProfile = { ...data, id: `agt_${Date.now()}_${Math.random()}` };
      agents.update((prev) => [localAg, ...prev]);
      pickCreatedAgent?.(localAg.id);
    }
  };

  const handleDeleteAgent = async (id: string) => {
    if (connected()) await deleteAgent(id);
    agents.update((prev) => prev.filter((a) => a.id !== id));
  };

  const handleConfirmPicker = async (title: string, picked: AgentProfile[]) => {
    const agentIds = picked.map((a) => a.id);
    if (pickerMode() === "home") {
      home.selected.set(agentIds);
      return;
    }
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
        const rm = await createRoom(title, agentIds);
        upsertRoom(rm);
        dispatchRoom(rm.id, { type: "SERVER_SYNC", messages: [] });
        selectRoom(rm.id);
        return;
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
        upsertRoom(await inviteMembers(rm.id, agentIds));
        return;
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
      upsertRoom(await updateMember(rm.id, memberId, patch));
      return;
    }
    rooms.update((prev) =>
      prev.map((r) => {
        if (r.id !== rm.id) return r;
        const nextSteward = patch.is_steward ? memberId : patch.is_steward === false && r.steward_id === memberId ? "" : r.steward_id;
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

  // A message fork is a snapshot only. It never consumes a draft, starts a
  // model, or creates a callback to someone the user did not choose.
  const branching = signal(false);
  const forkConversation = async (checkpoint: Message) => {
    const rm = activeRoom();
    const author = rm?.members.find((m) => m.id === checkpoint.member_id);
    if (!rm || !author || branching()) return;
    branching.set(true);
    warning.set("");
    try {
      const res = await spawnSubthread(rm.id, {
        member_id: author.id,
        context: "snapshot",
        cutoff: checkpoint.id,
        title: word("branch") + " · " + shortTitle(checkpoint.content),
      });
      if (!rooms().some((r) => r.id === res.subthread.id)) upsertRoom(res.subthread);
      if (!getRoomState(rm.id).messages.some((m) => m.id === res.card.id)) {
        dispatchRoom(rm.id, { type: "MESSAGE_UPSERT", message: res.card });
      }
      if (activeRoomId() === rm.id) openPeek(res.subthread.id);
    } catch (err) {
      warning.set(String(err));
    } finally {
      branching.set(false);
    }
  };

  const sendInRoom = async (rm: Room | undefined): Promise<boolean> => {
    if (!rm) return false;
    const selection = routing.read(rm.id);
    const chosenTarget = selection.target;
    const content = (drafts()[rm.id] ?? "").trim();
    const note = noteCommand(content);
    if (note) {
      if (notes.read(rm.id).pending) return false;
      writeDraft(rm.id,"");
      await notes.act(rm.id,note.action,note.every);
      return true;
    }
    const files = attachments.read(rm.id).files;
    if (!attachments.ready(rm.id) || (files.length && !connected())) return false;
    const state = getRoomState(rm.id);
    const active = addressedRun(rm, chosenTarget, content);
    const busy = isBusy(rm) || isPhaseBusy(state.phase);
    if ((!content && !files.length) || state.phase === "submitting" || active?.status === "stopping") return false;
    const resolved = addressedMembers(rm, chosenTarget, content);
    if (!resolved.length) {
      warning.set(word("needRecipient"));
      return false;
    }
    notes.closeHint(rm.id);
    // Freeze the visible idle recipient for this send. A concurrent completion
    // or an update from another window must not silently change the address.
    const route = mentionedMembers(rm.members, content).length ? ""
      : chosenTarget || (!active && resolved.length === 1 ? resolved[0].id : "");
    warning.set("");
    const now = new Date().toISOString();
    const optUserMsg: Message = {
      id: `opt_u_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`,
      room_id: rm.id,
      author_kind: "user",
      author_name: "You",
      content,
      attachments: files.length ? files : undefined,
      status: "done",
      created_at: now,
    };

    if (!connected()) {
      writeDraft(rm.id, "");
      pinnedToBottom.set(true);
      dispatchRoom(rm.id, {
        type: "SERVER_SYNC",
        messages: [...getRoomState(rm.id).messages, optUserMsg],
      });
      routing.sent(rm.id, selection);
      scrollToBottom(true);
      return true;
    }

    const recipients = busy ? [] : resolved;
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

    // Serialize HTTP acknowledgments, while allowing a new note on a live turn.
    const reqRes = dispatchRoom(rm.id, {
      type: "SEND_REQUEST",
      interjection: busy,
      userMsg: optUserMsg,
      botPlaceholders,
    });
    if (reqRes.rejected) return false;

    routing.submitted(rm.id);
    attachments.take(rm.id);
    writeDraft(rm.id, "");
    if (rm.id === activeRoomId()) {
      pinnedToBottom.set(true);
      scrollToBottom(true);
    }

    try {
      const uploads = files.map(f => f.file);
      const res = active?.status === "waiting_input"
        ? await replyQuestion(active.id, active.step, content, uploads)
        : await sendMessage(rm.id, content, route, "steer", active?.id, uploads);
      // FSM transition: submitting -> waiting | streaming | idle
      dispatchRoom(rm.id, {
        type: "SEND_ACCEPTED",
        userMsg: res.user_message,
        botMsgs: res.bot_messages,
      });
      routing.sent(rm.id, selection);
      return true;
    } catch (err) {
      const next = drafts()[rm.id] ?? "";
      attachments.restore(rm.id, files);
      if (content && next !== content) writeDraft(rm.id, next ? content + "\n" + next : content);
      dispatchRoom(rm.id, {
        type: "SEND_FAILED",
        error: String(err),
        errorMsg: {
          id: `msg_err_${Date.now()}`,
          room_id: rm.id,
          author_kind: "system",
          author_name: "Tomo",
          content: `${word("failedDelivery")} · ${String(err)}`,
          status: "error",
          created_at: new Date().toISOString(),
        },
      });
      if (rm.id === activeRoomId()) scrollToBottom(true);
      return false;
    }
  };

  const handleSend = async () => {
    composerInputRef?.commitComposition();
    if (canSendNow()) await sendInRoom(activeRoom());
  };

  const startFromHome = async () => {
    if (home.sending() || !connected() || reconnecting() || !attachments.ready(HOME_DRAFT) || home.invalid()) return;
    const people = home.people();
    const text = home.text();
    if (!people.length || (!text.trim() && !attachments.has(HOME_DRAFT))) return;
    home.sending.set(true);
    home.error.set("");
    const files = attachments.take(HOME_DRAFT);
    const named = home.mentions().length > 0;
    const initial = activeRoomId();
    let created = false;
    try {
      const title = shortTitle(plainPreview(text) || files[0]?.name || "");
      const room = await createRoom(title, people.map(a => a.id), undefined, home.directory());
      created = true;
      batch(() => {
        upsertRoom(room);
        dispatchRoom(room.id, { type: "SERVER_SYNC", messages: [] });
        if (home.text() === text) home.text.set("");
        writeDraft(room.id, text);
        attachments.restore(room.id, files);
        if (!named && people.length > 1) routing.choose(room.id, "all");
        if (activeView() === "home" || (activeView() === "chat" && (activeRoomId() === initial || activeRoomId() === room.id))) selectRoom(room.id);
      });
      // Don't send to a partial roster after a concurrent agent deletion.
      if (people.some(a => !room.members.some(m => m.agent_id === a.id))) {
        warning.set(local("成员已变化，请核对收件人再发送。", "The roster changed. Check recipients before sending."));
        return;
      }
      await sendInRoom(room);
    } catch (error) {
      if (!created) attachments.restore(HOME_DRAFT, files);
      home.error.set(String(error));
    } finally {
      home.sending.set(false);
    }
  };

  const terminalView = (overlay: boolean) => (
      <Each of={activeView() === "chat" && terminalOpen() && terminalRoom() && terminalOverlay() === overlay ? [terminalTarget()] : []} key={(id) => id}>
        {(id) => {
          const room = () => rooms().find((r) => r.id === id());
          return <TerminalPanel deck={terminals} room={room}
            title={() => tiles().length ? labelFor(room()) : word("terminals")}
            narrow={() => overlay}
            onClose={() => terminalOpen.set(false)} />;
        }}
      </Each>

  );

  return (
    <View class="flex-1 bg-sidebar">
    {narrowWindow() ? (
      <View class="h-10 pl-[80px] pr-3 flex-row items-center gap-2">
        <View role="button" accessibilityLabel={navOnly() ? word("back") : local("会话列表", "Chat list")}
          onPress={() => browse.update(value => !value)}
          class="flex-row items-center gap-1.5 h-8 px-2 rounded-lg hover:bg-sidebar-accent">
          <Icon name={navOnly() ? "chevron-left" : "columns"} size={16} tone="foreground" />
          <Text class="text-[13px] font-medium text-foreground">{navOnly() ? word("back") : tr().roomsSection}</Text>
        </View>
        <View class="flex-1" />
        {development && !navOnly() ? <Text class="text-[10px] font-semibold text-muted-foreground">TOMO DEV</Text> : null}
      </View>
    ) : null}
    <View class="flex-1 flex-row bg-sidebar">
      <ResizablePanelGroup handleAccessibilityLabel={word("resizeSidebar")} handleClass={handleClass} handleThumbClass={thumbClass}>
      <ResizablePanel fixed={!navOnly()} visible={!hideSidebar()} size={navOnly() ? null : panels.size("sidebar")} minSize={218}
        maxSize={navOnly() ? null : Math.max(218, Math.min(450, windowWidth() - (panelShown() ? 740 : 460)))}
        onResize={({size}) => panels.resize("sidebar",size)}>
      <View class={`flex-1 w-full bg-sidebar flex-col ${navOnly() ? "pt-1" : "pt-10"}`}>
        <View class="shrink-0 px-3 pb-2.5 flex-row items-center justify-between gap-1">
          <View role="button" accessibilityLabel={local("首页", "Home")} onPress={showHome}
            tooltip={hint(local("首页","Home")+"  "+keymap.label("mod+shift+h"))}
            style={continuousSurface(10)}
            class="flex-row items-center gap-2 px-1.5 py-1 hover:bg-sidebar-accent active:bg-foreground/10">
            <View
              style={{
                width: 30,
                height: 30,
                borderRadius: 9,
                borderCurve: "continuous",
                overflow: "hidden",
                boxShadow: "0 0 0 0.5px rgba(0,0,0,0.16), 0 1px 3px rgba(0,0,0,0.14)",
              }}
            >
              <Image src={tomoIcon} style={{ width: 30, height: 30 }} class="object-cover" />
            </View>
            <Text class="text-base font-semibold text-foreground">Tomo</Text>
            {development ? <Text class="text-[10px] font-semibold text-primary">DEV</Text> : null}
            <Icon name="home" size={14} tone={activeView()==="home"?"foreground":"muted"} />
          </View>
          {reconnecting() || !connected() || roomBusy() ? (
            <View class="shrink min-w-0 flex-row items-center gap-1.5 px-1">
              <View class={`w-1.5 h-1.5 rounded-full ${reconnecting() || !connected() ? "bg-amber-500" : "bg-sky-500"}`} />
              <Text class="shrink text-xs text-muted-foreground line-clamp-1">
                {reconnecting() ? word("reconnect") : !connected() ? word("offline") : tr().statusWorking}
              </Text>
            </View>
          ) : null}
        </View>

        <View class="shrink-0 px-2.5 pb-2 gap-0.5">
          {connected() ? (
            <View
              role="button"
              accessibilityLabel={word("quick")}
              onPress={switchView}
              style={continuousSurface(10)}
              class="flex-row h-[34px] px-2.5 mb-1.5 items-center gap-2 border border-sidebar-border bg-background/80 hover:bg-background active:bg-sidebar-accent"
            >
              <Icon name="search" size={15} tone="muted" />
              <Text class="flex-1 text-[13px] text-muted-foreground">{word("quick")}</Text>
              <Text class="text-[11px] font-mono text-muted-foreground">{keymap.label("mod+k")}</Text>
            </View>
          ) : null}
          {connected() ? (
            <View
              role="button"
              accessibilityLabel={word("inbox")}
              onPress={showInbox}
              style={continuousSurface(10)}
              class={`flex-row items-center justify-between h-[34px] px-2.5 ${
                pendingCount() ? "bg-amber-500/12" : "hover:bg-sidebar-accent/70 active:bg-sidebar-accent"
              }`}
            >
              <View class="flex-row items-center gap-2">
                <Icon name="inbox" size={16} tone={pendingCount() ? "amber" : "muted"} />
                <Text class="text-[13px] font-medium text-foreground">{word("inbox")}</Text>
              </View>
              {unreadResults() && !pendingCount() ? (
                <View class="px-1.5 py-0.5 rounded-md bg-primary/10">
                  <Text class="text-[11px] font-medium text-accent-foreground">{word("resultNew")} {unreadResults()}</Text>
                </View>
              ) : activeTasks().length ? (
                <View class={`px-1.5 py-0.5 rounded-md ${pendingCount() ? "bg-amber-500/15" : "bg-sidebar-accent"}`}>
                  <Text class="text-[11px] font-medium text-foreground">
                    {pendingCount() ? word("attention") + " " + pendingCount() : word("active") + " " + activeTasks().length}
                  </Text>
                </View>
              ) : <Text class="text-[11px] font-mono text-muted-foreground">{keymap.label("mod+shift+i")}</Text>}
            </View>
          ) : null}
        </View>

        <View class="shrink-0 mx-3 pt-3 pb-2 mt-1 border-t border-sidebar-border/80 flex-row items-center justify-between gap-1">
          <ProjectScope rooms={rooms} project={project} onChoose={dir=>project.set(dir)} />
          <View role="button" accessibilityLabel={word(focusedRooms() ? "focusOff" : "focusOn")}
            accessibilityState={{ selected: focusedRooms() }} tooltip={hint(word(focusedRooms() ? "focusOff" : "focusOn"))}
            onPress={() => focusedRooms.update((on) => !on)} style={continuousSurface(8)}
            class={`h-7 flex-row items-center gap-1 px-2 ${
              focusedRooms() ? "bg-sidebar-accent active:bg-foreground/10" : "hover:bg-sidebar-accent active:bg-foreground/10"
            }`}>
            {focusedRooms() ? <Icon name="check" size={12} tone="foreground" /> : null}
            <Text class={`text-xs font-medium ${focusedRooms() ? "text-foreground" : "text-muted-foreground"}`}>
              {word("focusChats")}
            </Text>
          </View>
          <View role="button" accessibilityLabel={tr().newGroupTitle}
            onPress={newChat} style={continuousSurface(9)}
            class="h-7 px-2 flex-row gap-1 bg-primary items-center justify-center hover:bg-primary/90 active:bg-primary/80">
            <Icon name="plus" size={13} tone="primary-foreground" strokeWidth={2.1} />
            <Text class="text-xs font-medium text-primary-foreground">{tr().newGroup}</Text>
          </View>
        </View>

        <Scroll class="flex-1 overflow-hidden px-2" contentClass="gap-0.5 pb-4">
          <Each of={sidebarGroups()} key={(g) => g.root.id}>
            {(group) => {
              const rm = () => group().root;
              const selected = () => activeView() === "chat" && rm().id === activeRoom()?.id;
              const needsReply = () => rm().active_runs?.some(needsAttention);
              const isWorking = () => isBusy(rm()) || (selected() && roomBusy());
              const hasKids = () => group().children.length > 0;
              return (
                <View class="gap-0.5">
                  <View
                    role="button"
                    accessibilityLabel={labelFor(rm())}
                    onPress={() => switchChat(rm().id)}
                    accessibilityState={{selected:selected()}}
                    style={continuousSurface(13)}
                    class={`flex-row items-center gap-2.5 px-2.5 py-2 ${
                      selected()
                        ? "bg-sidebar-accent"
                        : "hover:bg-sidebar-accent/55 active:bg-sidebar-accent"
                    }`}
                  >
                    <ConversationAvatar room={rm} busy={isWorking} />
                    <View class="flex-1 min-w-0 gap-0.5">
                      <View class="flex-row items-center justify-between gap-1.5">
                        <Text class={`flex-1 text-[13px] line-clamp-1 ${selected()?"font-semibold text-sidebar-accent-foreground":"font-medium text-foreground"}`}>
                          {labelFor(rm())}
                        </Text>
                        {hasKids() ? (
                          <View
                            role="button"
                            accessibilityLabel={`${labelFor(rm())} ${group().expanded ? word("minimize") : word("expand")}`}
                            onPress={() => toggleGroup(rm().id, group().expanded)}
                            style={continuousSurface(7)}
                            class={`shrink-0 h-5 px-1.5 flex-row items-center gap-1 ${
                              !group().expanded && group().attentionCount > 0
                                ? "bg-amber-500/15"
                                : "hover:bg-foreground/5 active:bg-foreground/10"
                            }`}
                          >
                            {!group().expanded && group().attentionCount > 0 ? (
                              <View class="w-1.5 h-1.5 rounded-full bg-amber-500" />
                            ) : !group().expanded && group().activeCount > 0 ? (
                              <View class="w-1.5 h-1.5 rounded-full bg-indigo-500" />
                            ) : null}
                            <Text class="text-[11px] font-medium text-muted-foreground">
                              {group().children.length}
                            </Text>
                            <Icon name={group().expanded ? "chevron-down" : "chevron-right"} size={10} tone="muted" />
                          </View>
                        ) : needsReply() || hasDraft(rm().id) || isWorking() || rm().members.length > 1 ? (
                          <Text class={`shrink-0 text-[11px] font-medium ${needsReply() ? "text-amber-600" : isWorking() ? "text-accent-foreground" : "text-muted-foreground"}`}>
                            {needsReply() ? word("attention") : hasDraft(rm().id) ? word("draftBadge") : isWorking() ? statusLabel(rm().status) : tr().membersCount(rm().members.length)}
                          </Text>
                        ) : null}
                      </View>
                      <Text class="text-xs text-muted-foreground line-clamp-1">
                        {group().parentTitle && focusedRooms()
                          ? `${group().parentTitle} · `
                          : ""}
                        {rm().resolution ? eventLabel(rm().resolution!) :
                          plainPreview(roomPreview(rm()).replace(/^\[子区\] /, "")) || rm().members.map((m) => m.alias).join("、")}
                      </Text>
                    </View>
                  </View>

                  {/* Nested compact subchat rows under this root */}
                  {group().visibleChildren.length > 0 || group().hiddenCount > 0 ? (
                    <View class="ml-[19px] pl-2.5 border-l border-sidebar-border/90 gap-0.5 mb-1">
                      <Each of={group().visibleChildren} key={(c) => c.id}>
                        {(child) => {
                          const cSelected = () => activeView() === "chat" && child().id === activeRoom()?.id;
                          const cNeedsReply = () => child().active_runs?.some(needsAttention);
                          const cWorking = () => isBusy(child()) || (cSelected() && roomBusy());
                          const cDraft = () => hasDraft(child().id);
                          const lead = () => child().members[0];
                          return (
                            <View
                              role="button"
                              accessibilityLabel={labelFor(child())}
                              onPress={() => switchChat(child().id)}
                              style={continuousSurface(8)}
                              class={`h-8 px-2 flex-row items-center gap-2 ${
                                cSelected()
                                  ? "bg-sidebar-accent"
                                  : "hover:bg-sidebar-accent/55 active:bg-sidebar-accent"
                              }`}
                            >
                              <Avatar
                                color={() => lead()?.avatar_color}
                                glyph={() => lead()?.avatar_glyph}
                                seedHint={() => lead()?.alias || child().title}
                                mood={() => (cWorking() ? "thinking" : "idle")}
                                size={22}
                                animate={false}
                              />
                              <Text class="flex-1 text-[13px] text-foreground line-clamp-1">
                                {labelFor(child())}
                              </Text>
                              {cNeedsReply() ? (
                                <View class="flex-row items-center gap-1 shrink-0">
                                  <View class="w-1.5 h-1.5 rounded-full bg-amber-500" />
                                  <Text class="text-[10px] font-medium text-amber-600">{word("attention")}</Text>
                                </View>
                              ) : cWorking() ? (
                                <View class="w-1.5 h-1.5 rounded-full bg-indigo-500 shrink-0" />
                              ) : cDraft() ? (
                                <Text class="text-[10px] text-muted-foreground shrink-0">{word("draftBadge")}</Text>
                              ) : child().resolution ? (
                                <Text class="text-[10px] text-muted-foreground shrink-0">{eventLabel(child().resolution!)}</Text>
                              ) : null}
                            </View>
                          );
                        }}
                      </Each>
                      {group().hiddenCount > 0 ? (
                        <View
                          role="button"
                          accessibilityLabel={`${labelFor(rm())} +${group().hiddenCount}`}
                          onPress={() => toggleGroup(rm().id, false)}
                          style={continuousSurface(8)}
                          class="h-6 px-2 flex-row items-center gap-1.5 active:bg-sidebar-accent/65"
                        >
                          <Icon name="chevron-right" size={10} tone="muted" />
                          <Text class="text-[11px] text-muted-foreground">
                            {locale() === "zh"
                              ? `展开其余 ${group().hiddenCount} 个关联会话`
                              : `Show ${group().hiddenCount} more`}
                          </Text>
                        </View>
                      ) : null}
                    </View>
                  ) : null}
                </View>
              );
            }}
          </Each>
        </Scroll>

        {sidebar().filed.length ? (
          <View class="shrink-0 px-2 py-1 border-t border-sidebar-border/60">
            <View role="button" accessibilityLabel={word("filedTasks")} accessibilityState={{ expanded: filedOpen() }}
              onPress={() => filedOpen.update((value) => !value)}
              style={continuousSurface(8)}
              class="h-8 px-2.5 gap-1.5 flex-row items-center active:bg-sidebar-accent/65">
              <Icon name={filedOpen() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
              <Text class="flex-1 text-xs font-medium text-muted-foreground">{word("filedTasks")}</Text>
              <Text class="text-xs font-mono text-muted-foreground">{sidebar().filed.length}</Text>
            </View>
            {filedOpen() ? (
              <Scroll class="shrink-0 overflow-hidden" contentClass="gap-0.5"
                style={{ height: Math.min(sidebar().filed.length * 56, Math.floor(windowSize().height * 0.3)) }}>
                <Each of={sidebar().filed} key={(r) => r.id}>
                  {(r) => (
                    <View role="button" accessibilityLabel={labelFor(r())}
                      onPress={() => { filedOpen.set(false); switchChat(r().id); }} style={continuousSurface(8)}
                      class="flex-row items-center px-2.5 py-2 gap-2 active:bg-sidebar-accent/65">
                      <ConversationAvatar room={r} busy={() => false} />
                      <View class="flex-1 min-w-0 gap-0.5">
                        <Text class="text-[13px] text-foreground line-clamp-1">{labelFor(r())}</Text>
                        <Text class="text-xs text-muted-foreground line-clamp-1">
                          {r().resolution ? eventLabel(r().resolution!) : statusLabel(r().status)} · {r().members.map((m) => m.alias).join("、")}
                        </Text>
                      </View>
                    </View>
                  )}
                </Each>
              </Scroll>
            ) : null}
          </View>
        ) : null}

        <View class="shrink-0 px-2.5 py-2 border-t border-sidebar-border/80">
          <View role="button" accessibilityLabel={tr().settingsTitle} onPress={openSettings}
            style={continuousSurface(10)}
            class="flex-row items-center gap-2 h-[36px] px-2.5 hover:bg-sidebar-accent active:bg-foreground/10">
            <Icon name="settings" size={16} tone="muted" />
            <Text class="flex-1 text-[13px] font-medium text-foreground">{tr().settingsTitle}</Text>
            <Text class="text-[11px] font-mono text-muted-foreground">{keymap.label(settingsShortcut)}</Text>
          </View>
        </View>
      </View>

      </ResizablePanel>
      <ResizablePanel visible={!navOnly()} class={narrowWindow() && (activeView() !== "chat" || !activeRoom()) ? "pl-2" : ""} minSize={narrowWindow() || detailOnly() ? 0 : panelShown() ? 712 : 420}>
        <ResizablePanelGroup handleAccessibilityLabel={word("resizePanel")} handleClass={handleClass} handleThumbClass={thumbClass}>
          <ResizablePanel visible={!detailOnly()} minSize={narrowWindow() ? 0 : tileIds().length ? 710 : 395}
            onLayout={({bounds}) => chatWidth.set(bounds.size.width)}>
      {mainSurface() === "opening" ? (
        <View class="flex-1 h-full py-2 pr-2">
          <View style={continuousSurface(18)} class="flex-1 bg-background border border-border/75 items-center justify-center">
            <Text class="text-[13px] text-muted-foreground">
              {reconnecting() ? word("reconnect") : local("正在打开工作区…", "Opening workspace…")}
            </Text>
          </View>
        </View>
      ) : mainSurface() === "home" ? (
        <Home agents={agents} rooms={rooms} tasks={activeTasks} unread={unreadResults}
          state={home} compact={compact} connected={()=>connected() && !reconnecting()}
          attachments={attachments} viewer={fileViewer}
          pick={()=>{pickerMode.set(connected() ? "home" : "create");pickerOpen.set(true);}} create={newAgent}
          send={()=>void startFromHome()} resume={switchChat} visit={visitRun} inbox={showInbox} search={switchView} />
      ) : mainSurface() === "tiles" ? (
        <View class="flex-1 h-full bg-sidebar px-1 pb-1">
          <View class="shrink-0 flex-row items-center gap-2 h-[48px] pl-[78px] pr-2.5">
            <ToolbarAction label={word("back")} icon="chevron-left" text={word("back")} onPress={board.close} />
            <ToolbarAction label={word("inbox")} icon="inbox" onPress={showInbox}
              text={pendingCount() ? word("attention") + " " + pendingCount() :
                unreadResults() ? word("resultNew") + " " + unreadResults() : undefined}
              busy={!!pendingCount()} />
            <View class="w-px h-4 bg-foreground/10" />
            <Text class="shrink-0 px-1 text-[13px] font-medium text-muted-foreground">
              {tileIds().length > 1 ? tileIds().length + " " + word("paneCount") : word("tiles")}
            </Text>
            <Scroll horizontal class="flex-1 h-10 overflow-hidden" contentClass="flex-row gap-1 items-center">
              <Each of={board.tabs().filter((rm) => !tileIds().includes(rm.id))} key={(rm) => rm.id}>
                {(rm) => (
                  <View role="button" accessibilityLabel={word("changePane") + " " + labelFor(rm())}
                    tooltip={hint(word("tileAny") + " · " + labelFor(rm()))}
                    onPress={() => toggleTile(rm().id)} style={continuousSurface(9)}
                    class="max-w-[186px] h-7 pl-2 pr-2.5 flex-row items-center gap-1.5 bg-sidebar-accent/85 hover:bg-foreground/10">
                    {isBusy(rm()) ? <View class={`w-1.5 h-1.5 rounded-full ${statusDotClass(rm().status)}`} /> : null}
                    <Icon name="plus" size={12} tone="muted" />
                    <Text class="shrink min-w-0 text-xs text-foreground line-clamp-1">{shortTitle(labelFor(rm()), 18)}</Text>
                  </View>
                )}
              </Each>
            </Scroll>
            {board.issue() ? <Text class="text-xs text-destructive">{board.issue()}</Text> : null}
            <ToolbarAction label={word("tileAny")} icon="plus" onPress={() => choosePane.set(true)} />
            {board.wide() && tiles().length >= 3 && !board.forcedGrid() ? (
              <ToolbarAction label={word(board.useGrid() ? "columnView" : "gridView")}
                onPress={() => board.grid.set(!board.useGrid())} icon={board.useGrid() ? "columns" : "grid"} />
            ) : null}
            {board.canPin() || board.pending() ? (
              <ToolbarAction label={word(board.matches() ? "unpinLayout" : board.saved() ? "replaceLayout" : "pinLayout")}
                onPress={() => void board.pin()} icon={board.matches() ? "check" : "pin"}
                active={board.matches()}
                text={board.pending() ? "…" : word(board.matches() ? "unpinLayout" : board.saved() ? "replaceLayout" : "pinLayout")} />
            ) : null}
          </View>
          <ResizablePanelGroup axis="vertical" class="flex-1 w-full" handleClass={handleClass} handleThumbClass={thumbClass}
            handleAccessibilityLabel={word("resizeRow")}
            onLayout={({bounds}) => boardHeight.set(bounds.size.height)}
            onResize={({sizes}) => panels.proportions("row",sizes)}>
            <Each of={board.rows()} key={row => String(row.row)}>
              {row => (
                <ResizablePanel minSize={235} size={panels.share("row",board.rows().length,row().row,boardHeight())}>
                  <ResizablePanelGroup handleAccessibilityLabel={word("resizeColumn")} handleClass={handleClass}
                    handleThumbClass={thumbClass} onResize={({sizes}) => panels.proportions("col", sizes)}>
                    <Each of={row().ids} key={id => id}>
                      {id => {
                        const r = () => rooms().find(room => room.id === id());
                        const share = () => panels.share("col",row().ids.length,row().ids.indexOf(id()),chatWidth());
                        return (
                          <ResizablePanel minSize={310} size={share()}>
                            <View class="flex-1 min-w-0 min-h-0 w-full p-[3px]">
                            <ThreadPanel rooms={rooms} notes={notes} attachments={attachments} actions={chatActions} onQuote={addDiff} onReview={showInbox} variant="tile" focusTarget={focusTarget} onLocate={target => focusTarget.set(target)} room={r}
                              small={board.useGrid} historyId={()=>board.history()[id()]??""} onLatest={()=>board.latest(id())} label={() => labelFor(r())} messages={() => getRoomState(id()).messages}
                              draft={() => drafts()[id()] ?? ""}
                              submitting={() => getRoomState(id()).phase === "submitting"}
                              onDraft={(s) => writeDraft(id(), s)}
                              routing={routing} onSend={() => sendInRoom(r())}
                              onDetach={() => detachRoom(id())}
                              onTerminal={() => toggleDock(id())}
                              hasTerminal={() => terminalOpen() && terminalTarget() === id()}
                              onClose={() => toggleTile(id())}
                              onOpen={selectRoom}
                              onPeek={(next, runId) => {
                                board.reveal(next, followTask(next, runId));
                              }} />
                            </View>
                          </ResizablePanel>
                        );
                      }}
                    </Each>
                  </ResizablePanelGroup>
                </ResizablePanel>
              )}
            </Each>
          </ResizablePanelGroup>
        </View>
      ) : (
        /* Keep the header, list and composer inside one resizable chat pane. */
        <View class={`flex-1 min-w-0 h-full py-2 pr-2 ${hideSidebar() ? "pl-2" : ""}`}>
        <View style={continuousSurface(18)} class="flex-1 min-w-0 h-full flex-col bg-background border border-border/75 overflow-hidden">
          <View class={`shrink-0 h-[58px] px-4 gap-2 flex-row items-center justify-between border-b border-border/80 bg-card ${hideSidebar() && !narrowWindow() ? "pt-3" : ""}`}>
            {hideSidebar() && !narrowWindow() ? <View class="w-[64px]" /> : null}
            {hasOriginRoom() ? (
              <ToolbarAction icon="chevron-left" label={turn().source ? word("goToCaller") : tr().backToParent}
                text={compact() ? undefined : word("source")} onPress={() => { const orig = originRoom(); if (orig) selectRoom(orig.id); }} />
            ) : null}
            <View class="flex-1 min-w-0 flex-row items-center gap-1">
              <View class="flex-row items-center">
                <Each of={(activeRoom()?.members ?? []).slice(0, 3)} key={(m) => m.id}>
                  {(m) => (
                    <View role="button" accessibilityLabel={word("addressAvatar")+" "+m().alias}
                      tooltip={hint(word("addressAvatar")+" "+m().alias)} onPress={()=> chooseMember(m().id)}
                      accessibilityState={{selected: target()===m().id}}
                      style={continuousSurface(12)}
                      class={`p-0.5 border ${target() === m().id ? "border-foreground/65 bg-accent" : "border-transparent hover:bg-muted active:bg-accent"}`}>
                      <Avatar color={() => m().avatar_color} glyph={() => m().avatar_glyph}
                        seedHint={() => m().alias} mood={() => memberLiveMood(m().id)} size={compact() ? 26 : 32} />
                    </View>
                  )}
                </Each>
              </View>
              <View role="button" accessibilityLabel={tr().roomInfo} onPress={toggleRoomInfo}
                tooltip={hint((conversationTitle(activeRoom()) || "Tomo") + " · " + tr().roomInfo)}
                style={continuousSurface(8)}
                class="flex-1 min-w-0 gap-0.5 py-1 px-1.5 hover:bg-muted active:bg-accent">
                <View class="flex-row items-center gap-1.5">
                  <Text class="shrink text-[15px] font-semibold text-foreground line-clamp-1">
                    {conversationTitle(activeRoom()) || "Tomo"}
                  </Text>
                  <Icon name={drawerOpen() ? "chevron-up" : "chevron-down"} size={12} tone="muted" />
                </View>
                <Text class="text-xs text-muted-foreground line-clamp-1">
                  {originRoom()
                    ? (turn().caller ? word("lead") + " " + turn().caller + " · " : "") + conversationTitle(originRoom())
                    : roomSubtitle(activeRoom())}
                </Text>
              </View>
            </View>

            <View class="shrink-0 flex-row justify-end items-center gap-1">
              {hideSidebar() && connected() ? (
                <View role="button" accessibilityLabel={word("inbox")} onPress={showInbox}
                  style={continuousSurface(10)}
                  class={`h-8 px-2 flex-row gap-1 items-center justify-center active:bg-accent ${pendingCount() ? "bg-amber-500/12" : ""}`}>
                  <Icon name="inbox" size={15} tone={pendingCount() ? "amber" : "muted"} />
                  {pendingCount() ? <Text class="text-xs font-medium text-foreground">{pendingCount()}</Text> : null}
                </View>
              ) : null}
              {connected() && rooms().length > 1 && windowSize().width >= 790 && !tasksOpen() ? (
                <ToolbarAction label={word("tileView")} icon="grid" text={compact() ? undefined : word("layoutView")}
                  onPress={() => openTiles(activeRoomId(), undefined, true)} />
              ) : null}
              {connected() && activeRoom()?.members.length ? (
                <ToolbarAction label={word("history")} icon="layers" active={tasksOpen()} busy={roomBusy()}
                  text={compact() ? undefined : word("workspaceTasks")} onPress={openTaskPanel} />
              ) : null}
              <ActionMenu label={word("roomActions")} active={drawerOpen() || terminalOpen()} items={[
                ...(connected() ? [{
                  label: word(terminalOpen() ? "hideTerminal" : "terminals"), icon: "terminal" as const, run: toggleTerminal,
                }] : []),
                ...(desktopAvailable && connected() ? [{
                  label: word("detach"), icon: "window" as const, run: () => detachRoom(activeRoomId()),
                }] : []),
                {label: tr().roomInfo, icon: "settings", run: toggleRoomInfo},
              ]} />
            </View>
          </View>

          {hasContextShelf() ? <ContextShelf room={activeRoom} onSource={selectRoom} /> : null}

          {/* A short fade behind the controls avoids masking the entire scrolling layer. */}
          <View class="flex-1 min-h-0 relative">
            <View class="flex-1 min-h-0">
            {loadingMessages() ? (
              <View class="flex-1 items-center justify-center">
                <Text class="text-xs text-muted-foreground">{word("loadingMessages")}</Text>
              </View>
            ) : (
            <Each of={[activeRoomId()]} key={(id) => id}>
              {(id) => {
                // Set the viewport before the first frame. A deferred scroll
                // from the previous list could otherwise move this one.
                const saved = readingAt.get(id());
                const start = saved ? timeline().findIndex(row => row.id === saved) : -1;
                scrollAnchor = createScrollAnchorState();
                let first = "";
                return <List
              testID="chat-transcript"
              ref={(el) => {
                if (id() === activeRoomId()) chatListRef = el;
              }}
              each={timeline()}
              empty={() => (
                <View class="items-center justify-center gap-3.5 py-24 px-6">
                  <View class="flex-row gap-3 items-center">
                    {(activeRoom()?.members ?? []).slice(0, 5).map((m) => (
                      <View role="button" accessibilityLabel={word("chatWith")+" "+m.alias}
                        onPress={()=>chooseMember(m.id)} class="rounded-2xl p-1 active:bg-muted">
                        <Avatar color={m.avatar_color} glyph={m.avatar_glyph} seedHint={m.alias} size={48} />
                      </View>
                    ))}
                  </View>
                  <Text class="text-base font-semibold text-foreground">{word("emptyTitle")}</Text>
                  <Text class="text-[13px] text-muted-foreground">{word((activeRoom()?.members.length ?? 0) > 1 ? "emptyBody" : "emptySolo")}</Text>
                </View>
              )}
              keyExtractor={(m) => m.id}
              initialScrollAtEnd={start < 0}
              initialScrollIndex={start < 0 ? undefined : start}
              maintainVisibleContentPosition={{ autoscrollToBottomThreshold: 96 }}
              estimatedItemSize={108}
              onViewableItemsChange={({ viewableItems }) => {
                if (id() !== activeRoomId() || !viewableItems.length) return;
                first = viewableItems[0].item.id;
                if (!pinnedToBottom()) readingAt.set(id(), first);
              }}
              onScroll={(e) => {
                if (id() !== activeRoomId()) return;
                handleChatScroll(e);
                if (pinnedToBottom()) readingAt.delete(id());
                else if (first) readingAt.set(id(), first);
              }}
              scrollEventThrottle={60}
              class="flex-1 overflow-hidden"
              contentStyle={{ paddingHorizontal: compact() ? 16 : 24, paddingTop: 24, gap: 20, paddingBottom: composerInset() }}
            >
              {(msg) => {
                const shape = messageShape(msg);
                const markdown = computed(() => hasMarkdownSyntax(msg().content));
                return <View class={`w-full max-w-[756px] self-center ${highlighted() === msg().id ? "rounded-2xl bg-amber-500/12 px-2 py-1" : ""}`}>
                  {shape.kind() === "system" ? (
                    <View class="items-center py-1">
                      <View class="px-3 py-1 rounded-full bg-muted/70">
                        <Text class={`text-xs ${shape.status() === "error" ? "text-destructive" : "text-muted-foreground"}`}>{msg().content}</Text>
                      </View>
                    </View>
                  ) : shape.kind() === "subthread" && shape.assignment() ? (
                    <CollaborationCard message={msg} compact={compact()}
                      selected={(m) => selectedCard(m, peekRoom(), peekRun())}
                      open={openAssignment}
                      canTile={() => connected() && !tasksOpen() && windowSize().width >= 790}
                      tile={(items) => {
                        const id = activeRoomId();
                        const history: Record<string,string> = {};
                        for (const item of items) {
                          const task = followTask(item.subthread_id!, item.run_id);
                          if (task) history[item.subthread_id!] = task;
                        }
                        selectRoom(id);
                        board.open(id,[id,...items.map((m) => m.subthread_id!)],false,history);
                      }}
                    />
                  ) : shape.kind() === "relay" ? (
                    <View class="max-w-[92%] border-l-2 border-emerald-500/55 pl-3.5 py-1 gap-1.5">
                      <View class="flex-row gap-2 items-center">
                        <Text class="text-xs font-medium text-foreground">{msg().author_name}</Text>
                        <Text class="text-xs text-accent-foreground">{word(msg().delivery === "cancelled" ? "relayCancelled" : msg().caller_alias ? "assignment" : msg().peer_question ? "peerQuestion" : msg().in_reply_to ? "peerAnswer" : "relay")}</Text>
                        <SourceButton message={msg} actions={chatActions} />
                        {msg().delivery === "queued" ? <Text class="text-xs text-muted-foreground">{word("queuedNote")}</Text> : null}
                      </View>
                      <MessageAttachments message={msg} viewer={fileViewer} />
                      <Text class="text-[15px] text-foreground">{msg().content}</Text>
                    </View>
                  ) : shape.kind() === "user" ? (
                    <View class="items-end gap-1">
                      {msg().caller_alias ? (
                        <View class="flex-row gap-2 items-center">
                          <Text class="text-xs text-muted-foreground">{word("lead")} · {msg().caller_alias}</Text>
                          <SourceButton message={msg} actions={chatActions} />
                        </View>
                      ) : null}
                      <MessageAttachments message={msg} viewer={fileViewer} />
                      {shape.content() ? <View style={continuousSurface(18)} class="max-w-[78%] px-4 py-2.5 bg-accent">
                        <Text class="text-[15px] text-accent-foreground">{msg().content}</Text>
                      </View> : null}
                      {msg().delivery || msg().deliveries ? <DeliveryReceipt message={msg} /> : null}
                    </View>
                  ) : (
                    <View class="flex-row items-start gap-3">
                      <View class="pt-0.5">
                        <Avatar
                          color={() => msg().avatar_color}
                          glyph={() => msg().avatar_glyph}
                          seedHint={() => msg().author_name}
                          mood={() => messageMood(msg())}
                          size={36}
                        />
                      </View>
                      <View class="flex-1 min-w-0 items-start gap-1.5">
                        <View class="flex-row items-center gap-2">
                          <Text class="shrink text-sm font-semibold text-foreground line-clamp-1">
                            {msg().author_name}
                          </Text>
                          {(msg().step ?? 0) > 1 ? (
                            <View class="flex-row items-center gap-1">
                              <Icon name="branch" size={13} tone="muted" />
                              <Text class="text-xs text-muted-foreground">{word("resumed")} · {msg().step}</Text>
                            </View>
                          ) : null}
                        </View>

                        <View class="self-stretch min-w-0 gap-2">
                          {(shape.status() === "waiting" || shape.status() === "streaming") &&
                          !shape.content() ? (
                            <PendingPill
                              stage={() => msg().stage || tr().waitingDefault}
                              createdAt={() => msg().created_at}
                              tokens={() => msg().completion_tokens}
                            />
                          ) : null}

                          <ToolTrail
                            message={msg}
                            onInspectDiff={
                              activeRoom()?.work_dir
                                ? (file) => {
                                    const r = activeRoom();
                                    if (r?.work_dir) workspaceDiff.set({ room: r, file });
                                  }
                                : undefined
                            }
                          />
                          {shape.progress() ? <ProgressNote text={() => msg().progress!} live={() => shape.status() === "streaming"} /> : null}
                          {shape.thinking() ? (
                            <ThinkingBlock
                              thinking={() => msg().thinking ?? ""}
                              live={() =>
                                shape.status() === "streaming" &&
                                (!shape.content() || /思考|thinking/i.test(msg().stage ?? ""))
                              }
                              expanded={() => !!expandedThinking()[msg().id]}
                              full={() => !!fullThinking()[msg().id]}
                              onToggle={() =>
                                expandedThinking.update((prev) => ({
                                  ...prev,
                                  [msg().id]: !prev[msg().id],
                                }))
                              }
                              onToggleFull={() =>
                                fullThinking.update((prev) => ({
                                  ...prev,
                                  [msg().id]: !prev[msg().id],
                                }))
                              }
                            />
                          ) : null}

                          {shape.content() ? (
                            markdown() ? (
                              <TextView
                                class="max-w-full min-w-0"
                                markdown={msg().content}
                                options={{ streaming: shape.status() !== "done" }}
                                selectable
                              />
                            ) : (
                              <Text class="text-[15px] text-foreground">{msg().content}</Text>
                            )
                          ) : null}

                          {shape.status() === "cancelled" ? <Text class="text-xs text-muted-foreground">{msg().stage || word("cancelled")}</Text> : null}
                          {msg().error ? (
                            <Text class="text-xs text-destructive">{failureText(msg().error, msg().task_issue)}</Text>
                          ) : null}
                        </View>

                        {shape.writing() ? (
                          <LiveActivityBar message={msg} />
                        ) : null}

                        {shape.status() === "done" || (msg().error && msg().run_id) ? (
                          <View class="flex-row items-center gap-2 pt-0.5">
                            <CopyButton text={() => msg().content} />
                            {formatMessageFooter(msg(), locale() === "en") || formatMeta(msg()) ? (
                              <View
                                tooltip={hint(formatMeta(msg(), true))}
                                accessibilityLabel={formatMeta(msg(), true)}
                                class="shrink min-w-0 py-1"
                              >
                                <Text class="text-xs font-mono text-muted-foreground/85 line-clamp-1">
                                  {formatMessageFooter(msg(), locale() === "en") || formatMeta(msg())}
                                </Text>
                              </View>
                            ) : null}
                          </View>
                        ) : null}
                      </View>
                    </View>
                  )}
                </View>;
              }}
            </List>;
              }}
            </Each>
            )}
            </View>

            {/* Keep the jump button out of the measured inset to avoid scroll feedback. */}
            {backToBottomRoom() === activeRoomId() && !pinnedToBottom() && activeMessages().length > 0 ? (
              <View style={{ position: "absolute", left: 0, right: 0, bottom: composerInset() - 4, pointerEvents: "box-none" }} class="items-center">
                <View
                  role="button"
                  accessibilityLabel={tr().backToBottom}
                  onPress={() => {
                    pinnedToBottom.set(true);
                    scrollToBottom(false);
                  }}
                  style={interactiveGlassPill(isDarkAppearance())}
                  class="px-3 h-7 flex-row gap-1.5 items-center justify-center"
                >
                  <Icon name="arrow-down" size={12} tone="foreground" />
                  <Text class="text-xs font-medium text-foreground">{tr().backToBottom}</Text>
                </View>
              </View>
            ) : null}

            {/* Always measure the controls independently of the transcript. */}
            <View
              style={{ position: "absolute", left: 0, right: 0, bottom: 0, pointerEvents: "box-none" }}
              testID="chat-composer-overlay"
              onLayout={({ bounds }) => composerInset.set(Math.max(120, Math.ceil(bounds.size.height) + 12))}
              class={`pb-3 pt-2 items-center ${compact() ? "px-3.5" : "px-6"}`}
            >
              <View style={{
                pointerEvents: "none", position:"absolute", left:0, right:0, top:-12, bottom:0,
                backgroundImage: `linear-gradient(to bottom, ${token("background").slice(0, 7)}00, ${token("background")} 32px, ${token("background")})`,
              }} />
              <View style={{ pointerEvents: "box-none" }} class="w-full max-w-[772px] gap-1.5">
                {warning() ? (
                  <View role="button" onPress={() => warning.set("")} style={continuousSurface(12)} class="py-2 px-3 bg-destructive/10">
                    <Text class="text-xs text-destructive line-clamp-3">{warning()}</Text>
                  </View>
                ) : null}
                {showWaitingBanner() ? (
                  <View role="button" accessibilityLabel={word("reply")} onPress={() => { const w = waiting(); if (w) openPeek(w.room.id, w.run.id); }}
                    style={continuousSurface(14)}
                    class="flex-row gap-2 items-center border border-amber-500/30 bg-amber-500/12 px-3 py-2">
                    <View class="w-2 h-2 rounded-full bg-amber-500" />
                    <Text class="text-xs font-medium text-foreground">{word("waiting_input")}</Text>
                    <Text class="flex-1 text-xs text-foreground line-clamp-2">
                      {waiting()?.run.alias} · {waiting()?.run.question || waiting()?.room.title}
                    </Text>
                    <Text class="text-xs font-medium text-foreground">{word("reply")}</Text>
                    <Icon name="chevron-right" size={12} tone="foreground" />
                  </View>
                ) : null}
                {showRoomQuestionBanner() ? (
                  <View role="button" accessibilityLabel={word("reply") + " " + roomQuestion()?.alias}
                    onPress={() => { const q = roomQuestion(); if (q) choose(q.member_id); }}
                    style={continuousSurface(14)}
                    class="flex-row gap-2 items-center border border-amber-500/30 bg-amber-500/12 px-3 py-2">
                    <Text class="text-xs font-medium text-foreground">{roomQuestion()?.alias}</Text>
                    <Text class="flex-1 text-xs text-foreground line-clamp-1">{roomQuestion()?.question}</Text>
                    <Text class="text-xs font-medium text-foreground">{word("reply")}</Text>
                    <Icon name="chevron-right" size={12} tone="foreground" />
                  </View>
                ) : null}
                <RunNotice messages={activeMessages} onReview={showInbox} run={currentRun} />
                <ObserverNote id={activeRoomId} notes={notes} source={message => {
                  pinnedToBottom.set(false);
                  highlighted.set("");
                  sourceRun.set("");
                  sourceMessage.set(message);
                }} />
                <MentionSuggestions menu={mentions} />
                <View
                  style={paneComposer(isDarkAppearance(), hasDraft(activeRoomId()))}
                  onFileDrop={({uris}) => attachments.drop(activeRoomId(), uris)}
                  class="gap-2.5 pt-3.5 pb-2.5 px-3"
                >
                  <DraftAttachments id={activeRoomId} drafts={attachments} viewer={fileViewer} />
                  <View class="px-1.5">
                    <Input
                      ref={(el) => {
                        composerInputRef = el;
                      }}
                      value={draft()} multiline
                      pasteBehavior="report" pasteMaxSize={maxFile}
                      onPaste={event => attachments.paste(activeRoomId(), event, composerInputRef)}
                      onContentSizeChange={({size}) => draftTextHeight.set(size.height)}
                      onLayout={({bounds}) => draftTextWidth.set(bounds.size.width)}
                      style={{height:composerHeight(draftTextHeight(), "main", draft(), draftTextWidth()), placeholderColor: token("muted-foreground")}}
                      accessibilityLabel={tr().composerPlaceholder(activeRoom()?.title ?? "Tomo")}
                      placeholder={
                        currentRun()?.question ? word("awaitingHint") : currentRun() ? word("feedbackHint")
                          : !audience().length ? word("needRecipient") : (activeRoom()?.members.length ?? 0) > 1 ? word("mentionHint") : tr().composerPlaceholder(activeRoom()?.title ?? "Tomo")
                      }
                      submitBehavior="submit"
                      onFocus={mentions.focus}
                      onBlur={mentions.blur}
                      onSelectionChange={mentions.selection}
                      onCompositionChange={mentions.composition}
                      onChange={({ value }) => {
                        mentions.reset();
                        routing.typed(activeRoom(), value);
                        writeDraft(activeRoomId(), value);
                      }}
                      onSubmit={() => { if (!mentions.submit()) void handleSend(); }}
                      class="text-[15px] text-foreground"
                    />
                  </View>
                  {hasDirectApiHint() ? (
                    <View
                      style={continuousSurface(8)}
                      class="px-2.5 py-1 bg-amber-500/10 border border-amber-500/20 flex-row items-center gap-1.5"
                    >
                      <Icon name="lightbulb" size={12} tone="amber" />
                      <Text class="flex-1 text-[11px] text-amber-700 dark:text-amber-400 line-clamp-1">
                        {directApiHintText()}
                      </Text>
                    </View>
                  ) : null}
                  <View class="flex-row items-center gap-1.5">
                    <AttachButton id={activeRoomId} drafts={attachments} focus={() => composerInputRef?.focus()} />
                    <WorkflowPicker
                      roomId={activeRoomId}
                      workDir={() => activeRoom()?.work_dir}
                      connected={connected}
                      compact={compact}
                      onApply={(tpl) => {
                        writeDraft(activeRoomId(), applyWorkflowPrompt(draft(), tpl));
                        composerInputRef?.focus();
                      }}
                    />
                    {isMultiMember() ? (
                      <Recipients room={activeRoom} target={target} draft={draft} compact={compact}
                        onTarget={(id) => {choose(id); composerInputRef?.focus();}} />
                    ) : (
                      <View class="flex-1 min-w-0">
                        <View role="button" accessibilityLabel={tr().engineModelLabel}
                          tooltip={hint(tr().engineModelLabel)}
                          onPress={() => { const m = primaryMember(); if (m) editingMember.set(m); }}
                          style={continuousSurface(8)}
                          class="flex-row items-center gap-1.5 px-1.5 h-7 self-start hover:bg-muted active:bg-foreground/10">
                          <Text class="shrink text-xs text-muted-foreground line-clamp-1">
                            {modelLabel()}
                          </Text>
                          {primaryMember() && engineShortBadge(primaryMember()?.engine) ? (
                            <View
                              style={continuousSurface(5)}
                              class={`shrink-0 px-1.5 py-0.5 ${isDirectApiEngine(primaryMember()?.engine) && !primaryInPi() ? "bg-amber-500/12" : "bg-foreground/6"}`}
                            >
                              <Text
                                class={`text-[10px] font-medium ${isDirectApiEngine(primaryMember()?.engine) && !primaryInPi() ? "text-amber-600" : "text-muted-foreground"}`}
                              >
                                {engineShortBadge(primaryMember()?.engine, primaryInPi())}
                              </Text>
                            </View>
                          ) : null}
                          <Icon name="chevron-down" size={11} tone="muted" />
                        </View>
                      </View>
                    )}
                    {hasCopyBase() ? <ChangesButton onQuote={addDiff} room={activeRoom} /> : (
                      <View
                        role="button"
                        accessibilityLabel={tr().workDirLabel}
                        tooltip={hint(activeRoom()?.work_dir || tr().workDirLabel)}
                        onPress={() => workspaceOpen.set(true)}
                        style={continuousSurface(8)}
                        class="max-w-[34%] flex-row items-center gap-1.5 px-2 h-7 hover:bg-muted active:bg-foreground/10"
                      >
                        <Icon name="folder" size={14} tone="muted" />
                        <Text class="shrink text-xs font-medium text-muted-foreground line-clamp-1">
                          {activeRoom()?.work_dir
                            ? shortWorkDir(activeRoom()?.work_dir)
                            : tr().blankWorkspace}
                        </Text>
                        <Icon name="chevron-down" size={11} tone="muted" />
                      </View>
                    )}
                    {showStopAction() ? (
                      <RunStopButton variant="main" rooms={rooms} justSubmitted={routing.justSubmitted} run={currentRun} onError={(s) => warning.set(s)} />
                    ) : (
                      <View
                        role="button"
                        accessibilityLabel="Send"
                        accessibilityState={{ disabled: !canSendNow() }}
                        onPress={() => void handleSend()}
                        style={glassMainAction(isDarkAppearance(), !canSendNow(), "opaque")}
                        class="w-[34px] h-[34px] items-center justify-center"
                      >
                        {activePhase() === "submitting" ? (
                          <Text class={`text-xs font-medium ${canSendNow() ? "text-primary-foreground" : "text-muted-foreground"}`}>…</Text>
                        ) : (
                          <Icon
                            name="arrow-up"
                            size={18}
                            strokeWidth={2.2}
                            tone={canSendNow() ? "primary-foreground" : "muted"}
                          />
                        )}
                      </View>
                    )}
                  </View>
                </View>
              </View>
            </View>
          </View>
        </View>
        </View>
      )}

          </ResizablePanel>
          <ResizablePanel fixed={!detailOnly()} visible={panelShown()} size={detailOnly() ? null : rightWidth()}
            minSize={terminalOpen() ? 380 : 318}
            maxSize={detailOnly() ? null : Math.max(318,windowWidth() - (hideSidebar() ? 0 : panels.size("sidebar")) - (tileIds().length ? 710 : 395))}
            onResize={({size}) => panels.resize(rightPanel(),size)}>
      <View class={`flex-1 h-full pb-2 pr-2 ${detailOnly() ? narrowWindow() ? "pl-2 pt-1" : "pl-2 pt-10" : "pt-2"}`}>
      <View style={continuousSurface(18)} class="flex-1 h-full bg-background border border-border/75 overflow-hidden">
      {showPeekPanel() ? (
        <ThreadPanel rooms={rooms} notes={notes} attachments={attachments} actions={chatActions} onQuote={addDiff} onReview={showInbox} focusTarget={focusTarget} onLocate={target => focusTarget.set(target)} room={peekRoom} messages={peekMessages} draft={peekDraft}
          label={() => labelFor(peekRoom())} historyId={peekRun} onLatest={() => peekRun.set("")}
          submitting={() => getRoomState(peekId()).phase === "submitting"}
          onDraft={(s) => writeDraft(peekId(), s)}
          routing={routing} onSend={() => sendInRoom(peekRoom())}
          onDetach={() => detachRoom(peekId())}
          onClose={() => void closePreview()} onOpen={selectRoom} onPeek={openPeek} />
      ) : null}

      {terminalView(false)}

      {showTaskHistory() ? (
        <TaskPanel onQuote={addDiff} initialRun={viewedTask} canTile={() => windowWidth() >= 790} onTile={openTaskTiles} onReview={showInbox} room={activeRoom} rooms={rooms} messages={activeMessages} terminalRevision={terminals.revision}
          onTerminal={(t) => visitTerminal(t,false)} onPeek={openPeek} onDetach={detachRoom} onClose={() => tasksOpen.set(false)} />
      ) : null}

      {/* Right Room Settings Drawer */}
      {showDrawer() ? (
        <Drawer
          onQuote={addDiff}
          room={activeRoom}
          onDetach={() => detachRoom(activeRoomId())}
          onUpdate={upsertRoom}
          onPatch={async (id, patch) => {
            const rm = rooms().find((r) => r.id === id);
            if (!rm) return;
            if (connected()) upsertRoom(await patchRoom(id, patch));
            else upsertRoom({
              ...rm, ...patch,
              members: patch.steward_id === undefined ? rm.members :
                rm.members.map((m) => ({ ...m, is_steward: m.id === patch.steward_id })),
            });
          }}
          onChangeTeam={async (mode) => {
            const rm = activeRoom();
            if (!rm) return;
            if (connected()) upsertRoom(await setTeamMode(rm.id, mode));
            else upsertRoom({ ...rm, team_mode: mode });
          }}
          memberMood={memberLiveMood}
          onSaveWorkspace={async (id, dir) => {
            const updated = await updateWorkspace(id, dir);
            rooms.update((list) => list.map((r) => (r.id === id ? updated : r)));
          }}
          rooms={rooms} relatedRooms={relatedRooms}
          onClose={() => drawerOpen.set(false)}
          onInvite={() => {
            pickerMode.set("invite");
            pickerOpen.set(true);
          }}
          onEditMember={(m) => editingMember.set(m)}
          onOpenRoom={(id) => selectRoom(id)}
          onAddress={(m) => { drawerOpen.set(false); chooseMember(m.id, false); }}
        />
      ) : null}
      </View>
      </View>

          </ResizablePanel>
        </ResizablePanelGroup>
      </ResizablePanel>
      </ResizablePanelGroup>
      {terminalView(true)}
      <AttachmentViewer viewer={fileViewer} />
      {choosePane() && tileIds().length ? <ConversationPicker mode="tile" room={activeRoom} rooms={rooms}
        selected={tileIds} onChoose={(id) => toggleTile(id)} onClose={() => choosePane.set(false)} /> : null}

      {citation() ? (
        <ChatReference message={citation()!} rooms={rooms()} shown={tileIds()}
          fork={connected() && citation()?.room_id === activeRoomId() && citation()?.author_kind === "bot" ? forkConversation : undefined}
          add={citeInChat} close={() => citation.set(null)} />
      ) : null}

      {switcherOpen() ? (
        <Switcher rooms={rooms} current={activeRoom} revision={terminals.revision}
          close={() => switcherOpen.set(false)} inbox={showInbox} answer={(r)=>r.approval_count?showInbox():visitRun(r)} terminal={visitTerminal}
          visit={visitRoom}
          check={id => {
            if (activeView() !== "chat" || (tiles().length && !tileIds().includes(id))) selectRoom(id);
            else if (tileIds().includes(id)) board.latest(id);
            void notes.act(id, "check");
          }}
          history={() => { selectRoom(activeRoomId()); openTaskPanel(); }}
          shells={() => showTerminal(activeRoomId())} />
      ) : null}
      {inboxOpen() ? (
        <InboxDialog onQuote={addDiff} rooms={rooms} inbox={inbox} onOutcome={visitOutcome}
          terminalRevision={terminals.revision}
          onTerminal={visitTerminal}
          onClose={() => inboxOpen.set(false)} onVisit={visitRun}
          onPeek={openPeek} onDetach={detachRoom} />
      ) : null}

      <PickerDialog
        open={() => pickerOpen() && !settingsEntry()}
        mode={pickerMode}
        initialSelection={() => home.people().map(agent => agent.id)}
        agents={agents}
        existingAgentIds={existingAgentIds}
        onClose={() => { pickerOpen.set(false); pickerMode.set("create"); }}
        onCreateAgent={(pick) => {
          pickCreatedAgent = pick;
          newAgent();
        }}
        onConfirm={handleConfirmPicker}
      />

      {/* Centered Member Profile Modal */}
      <MemberModal
        member={editingMember}
        onRefreshCatalog={handleRefreshCatalog}
        canMakeSteward={() => (activeRoom()?.members.length ?? 0) > 1}
        catalog={catalog}
        onClose={() => editingMember.set(null)}
        onSave={handleSaveMemberPatch}
      />

      {/* Centered Workspace Directory Picker Modal */}
      <WorkspaceDialog
        open={workspaceOpen}
        room={activeRoom}
        connected={connected}
        onClose={() => workspaceOpen.set(false)}
        onSave={async (id, dir) => {
          const updated = await updateWorkspace(id, dir);
          rooms.update((list) => list.map((r) => (r.id === id ? updated : r)));
        }}
      />

      {workspaceDiff() ? (
        <ReviewDialog
          room={workspaceDiff()!.room}
          file={workspaceDiff()!.file}
          workspace
          onQuote={addDiff}
          close={() => workspaceDiff.set(null)}
        />
      ) : null}

      {settingsEntry() ? (
        <SettingsDialog
          creating={settingsEntry() === "new-agent"}
          connected={connected}
          agents={agents}
          catalog={catalog}
          clis={clis}
          config={localConfig}
          saving={savingConfig}
          onClose={() => {
            pickCreatedAgent = undefined;
            settingsEntry.set(null);
          }}
          onSaveConfig={handleSaveConfig}
          onSaveLocale={handleSaveLocale}
          onSaveAgent={handleSaveAgent}
          onDeleteAgent={handleDeleteAgent}
          onRefreshCatalog={handleRefreshCatalog}
          onRefreshRuntimes={async () => {
            const [runtimes] = await Promise.all([fetchRuntimes(), handleRefreshCatalog()]);
            clis.set(runtimes);
          }}
          onDirect={(profile) => {
            pickerMode.set("create");
            return handleConfirmPicker(profile.name, [profile]);
          }}
        />
      ) : null}
    </View>
    {storage() || (reconnecting() && hideSidebar()) ? (
      <View class="shrink-0 flex-row items-center px-5 py-2 gap-3 bg-amber-500/15 border-t border-amber-500/40">
        <Text class="text-xs font-medium flex-1 text-foreground">
          {storage() === "unreadable" ? word("readFailure") : storage() === "pending"
            ? word(retryFailed() ? "saveFailed" : "unsaved") : word("reconnect")}
        </Text>
        {storage() === "pending" ? (
          <View role="button" onPress={() => void retryHistory()} accessibilityLabel={word("retrySave")}
            class="px-3 py-1.5 rounded-lg bg-primary active:bg-primary/80">
            <Text class="text-xs font-medium text-primary-foreground">{saving() ? "…" : word("retrySave")}</Text>
          </View>
        ) : null}
      </View>
    ) : null}
    </View>
  );
}

mount(App);
