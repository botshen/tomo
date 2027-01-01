import type { Member, Message } from "./types";

/**
 * Explicit Finite State Machine (FSM) phases for a single chat room's turn lifecycle.
 *
 * Legal transitions:
 *   idle       --SEND_REQUEST-->  submitting
 *   error      --SEND_REQUEST-->  submitting
 *   submitting --SEND_ACCEPTED--> waiting | streaming | idle | error
 *   submitting --SEND_FAILED-->   error
 *   waiting    --SERVER_SYNC-->   waiting | streaming | idle | error
 *   streaming  --SERVER_SYNC-->   streaming | waiting | idle | error
 *   idle       --SERVER_SYNC-->   idle | waiting | streaming | error
 *   error      --SERVER_SYNC-->   idle | waiting | streaming | error
 *   error      --RESET_ERROR-->   idle
 */
export type ChatPhase = "idle" | "submitting" | "waiting" | "streaming" | "error";

export type ChatEvent =
  | { type: "SNAPSHOT"; messages: Message[] }
  | { type: "MESSAGE_UPSERT"; message: Message }
  | {
      type: "SEND_REQUEST";
      interjection?: boolean;
      userMsg: Message;
      botPlaceholders: Message[];
    }
  | {
      type: "SEND_ACCEPTED";
      userMsg: Message;
      botMsgs: Message[];
    }
  | {
      type: "SEND_FAILED";
      error: string;
      errorMsg: Message;
    }
  | {
      type: "SERVER_SYNC";
      messages: Message[];
    }
  | {
      type: "RESET_ERROR";
    };

export interface ChatRoomState {
  phase: ChatPhase;
  messages: Message[];
  /** Optimistic message IDs currently awaiting server confirmation (phase === "submitting"). */
  optimisticIds: string[];
  // The POST response may arrive after the first streamed reply.
  pending?: Message[];
  snapshot?: Message[];
  lastError?: string;
  lastTransition?: {
    from: ChatPhase;
    to: ChatPhase;
    event: ChatEvent["type"];
  };
}

export interface TransitionResult {
  state: ChatRoomState;
  changed: boolean;
  rejected?: boolean;
}

const ALLOWED_EVENTS: Record<ChatPhase, ReadonlyArray<ChatEvent["type"]>> = {
  idle: ["SNAPSHOT", "MESSAGE_UPSERT", "SEND_REQUEST", "SERVER_SYNC"],
  submitting: ["SNAPSHOT", "MESSAGE_UPSERT", "SEND_ACCEPTED", "SEND_FAILED"],
  waiting: ["SNAPSHOT", "MESSAGE_UPSERT", "SERVER_SYNC"],
  streaming: ["SNAPSHOT", "MESSAGE_UPSERT", "SERVER_SYNC"],
  error: ["SNAPSHOT", "MESSAGE_UPSERT", "SEND_REQUEST", "SERVER_SYNC", "RESET_ERROR"],
};

// Messages are immutable JSON. Compare the whole wire value on reconnect so
// same-length edits, new attachment IDs and task metadata are never lost.
// Keep no second copy of history or concatenation of the message bodies.
function equalValue(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (!a || !b || typeof a !== "object" || typeof b !== "object") return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  const left = a as Record<string, unknown>, right = b as Record<string, unknown>;
  const keys = Object.keys(left);
  if (keys.length !== Object.keys(right).length) return false;
  for (const key of keys) {
    if (!Object.prototype.hasOwnProperty.call(right, key) || !equalValue(left[key], right[key])) return false;
  }
  return true;
}

function reconcile(previous: Message[], incoming: Message[]) {
  if (previous === incoming || (!previous.length && incoming.length)) return incoming;
  let rows = previous.length === incoming.length ? previous : previous.slice(0, incoming.length);
  for (let i = 0; i < incoming.length; i++) {
    if (equalValue(previous[i], incoming[i])) continue;
    if (rows === previous) rows = previous.slice();
    rows[i] = incoming[i];
  }
  return rows;
}

function upsert(messages: Message[], message: Message): Message[] {
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i].id !== message.id) continue;
    if (equalValue(messages[i], message)) return messages;
    const result = messages.slice();
    // Reconnecting can re-anchor an empty placeholder after a correction.
    // Preserve the same id so selection, scroll anchors and links survive.
    const prev = messages[i];
    if (i < result.length - 1 && prev.author_kind === "bot" && prev.status === "waiting" &&
        !prev.content && message.created_at !== prev.created_at) {
      result.splice(i, 1);
      result.push(message);
      return result;
    }
    result[i] = message;
    return result;
  }
  return [...messages, message];
}

export function createInitialChatState(messages: Message[] = []): ChatRoomState {
  return { phase: derivePhaseFromMessages(messages), messages, optimisticIds: [] };
}

// The daemon owns the full history. Pin every visible pane plus a few recent
// transcripts for fast back navigation. Never evict a POST in flight, local
// demo messages or submission errors. Editor drafts live outside this cache.
export function createHistoryCache(keep = 8) {
  let recent: string[] = [];
  return (states: Record<string, ChatRoomState>, visible: string[]) => {
    const pins = new Set(visible.filter(Boolean));
    recent = [...pins, ...recent.filter(id => !pins.has(id))].slice(0, pins.size + keep);
    const retained = new Set(recent);
    let next = states;
    for (const id of Object.keys(states)) {
      if (retained.has(id)) continue;
      const s = states[id];
      if (s.phase === "submitting" || s.lastError || s.messages.some(m => m.id.startsWith("opt_"))) continue;
      if (next === states) next = { ...states };
      delete next[id];
    }
    return next;
  };
}

/** Derives the canonical FSM phase from server-authoritative messages. */
export function derivePhaseFromMessages(messages: Message[]): ChatPhase {
  let hasWaiting = false;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.author_kind !== "bot") continue;
    if (m.status === "streaming" && m.content.length > 0) {
      return "streaming";
    } else if (m.status === "waiting" || m.status === "streaming") {
      hasWaiting = true;
    }
  }
  if (hasWaiting) return "waiting";
  return "idle";
}

/** Strict FSM guard: sending is ONLY allowed when idle or recovering from error. */
export function canSendInState(state: ChatRoomState, draftText: string): boolean {
  if (state.phase !== "idle" && state.phase !== "error") return false;
  return draftText.trim().length > 0;
}

export function isPhaseBusy(phase: ChatPhase): boolean {
  return phase === "submitting" || phase === "waiting" || phase === "streaming";
}

export function canAcceptNewSend(phase: ChatPhase): boolean {
  return phase === "idle" || phase === "error";
}

/**
 * Pure FSM transition function: validates the (phase, event) pair against
 * ALLOWED_EVENTS and produces the next immutable ChatRoomState.
 */
export function transitionChatState(
  state: ChatRoomState,
  event: ChatEvent,
): TransitionResult {
  const canInterject = event.type === "SEND_REQUEST" && event.interjection &&
    (state.phase === "waiting" || state.phase === "streaming");
  if (!canInterject && !ALLOWED_EVENTS[state.phase].includes(event.type)) {
    return { state, changed: false, rejected: true };
  }

  switch (event.type) {
    case "SNAPSHOT": {
      if (state.phase === "submitting") {
        return { changed: true, state: { ...state, snapshot: reconcile(state.snapshot ?? state.messages, event.messages), pending: [] } };
      }
      return transitionChatState(state, { type: "SERVER_SYNC", messages: event.messages });
    }

    case "MESSAGE_UPSERT": {
      if (state.phase === "submitting") {
        return { changed: true, state: { ...state, pending: upsert(state.pending ?? [], event.message) } };
      }
      const messages = upsert(state.messages, event.message);
      if (messages === state.messages) return { state, changed: false };
      const phase = derivePhaseFromMessages(messages);
      return {
        changed: true,
        state: {
          ...state, messages, phase,
          lastError: undefined,
          lastTransition: { from: state.phase, to: phase, event: event.type },
        },
      };
    }

    case "SEND_REQUEST": {
      const nextMsgs = [...state.messages, event.userMsg, ...event.botPlaceholders];
      const optIds = [event.userMsg.id, ...event.botPlaceholders.map((m) => m.id)];
      return {
        changed: true,
        state: {
          phase: "submitting",
          messages: nextMsgs,
          optimisticIds: optIds,
          lastError: undefined,
          lastTransition: { from: state.phase, to: "submitting", event: event.type },
        },
      };
    }

    case "SEND_ACCEPTED": {
      const optSet = new Set(state.optimisticIds);
      const base = state.snapshot ?? state.messages.filter((m) => !optSet.has(m.id));
      const confirmed = [event.userMsg, ...event.botMsgs];
      const known = new Set(base.map((m) => m.id));
      const nextMsgs = (state.pending ?? []).reduce(upsert, [...base, ...confirmed.filter((m) => !known.has(m.id))]);
      const nextPhase = derivePhaseFromMessages(nextMsgs);
      return {
        changed: true,
        state: {
          phase: nextPhase,
          messages: nextMsgs,
          optimisticIds: [],
          lastError: undefined,
          lastTransition: { from: state.phase, to: nextPhase, event: event.type },
        },
      };
    }

    case "SEND_FAILED": {
      const optSet = new Set(state.optimisticIds);
      // The editor restores the draft. Only daemon-confirmed messages may look sent.
      const base = state.snapshot ?? state.messages.filter((m) => !optSet.has(m.id));
      const nextMsgs = (state.pending ?? []).reduce(upsert, [...base, event.errorMsg]);
      const livePhase = derivePhaseFromMessages(nextMsgs);
      const phase = livePhase === "idle" ? "error" : livePhase;
      return {
        changed: true,
        state: {
          phase,
          messages: nextMsgs,
          optimisticIds: [],
          lastError: event.error,
          lastTransition: { from: state.phase, to: phase, event: event.type },
        },
      };
    }

    case "SERVER_SYNC": {
      const messages = reconcile(state.messages, event.messages);
      // Preserve local failure information until the server actually changes.
      if (messages === state.messages) return { state, changed: false };
      const nextPhase = derivePhaseFromMessages(messages);
      return {
        changed: true,
        state: {
          phase: nextPhase,
          messages,
          optimisticIds: [],
          lastError: nextPhase === "idle" ? undefined : state.lastError,
          lastTransition:
            nextPhase !== state.phase
              ? { from: state.phase, to: nextPhase, event: event.type }
              : state.lastTransition,
        },
      };
    }

    case "RESET_ERROR": {
      return {
        changed: true,
        state: {
          ...state,
          phase: "idle",
          lastError: undefined,
          lastTransition: { from: state.phase, to: "idle", event: event.type },
        },
      };
    }
  }
}

/** Resolves which room member(s) will reply to a send action for optimistic loading bubbles. */
export function resolveTurnRecipients(members: Member[], targetId: string): Member[] {
  if (targetId === "all") return members;
  if (targetId) {
    const picked = members.find((m) => m.id === targetId);
    if (picked) return [picked];
  }
  const steward = members.find((m) => m.is_steward) ?? (members.length === 1 ? members[0] : undefined);
  return steward ? [steward] : [];
}
