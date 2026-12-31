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
  | {
      type: "SEND_REQUEST";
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
  /** Structural hash of `messages` used to skip no-op renders & prevent scroll jitter. */
  fingerprint: string;
  /** Optimistic message IDs currently awaiting server confirmation (phase === "submitting"). */
  optimisticIds: string[];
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
  idle: ["SEND_REQUEST", "SERVER_SYNC"],
  submitting: ["SEND_ACCEPTED", "SEND_FAILED"],
  waiting: ["SERVER_SYNC"],
  streaming: ["SERVER_SYNC"],
  error: ["SEND_REQUEST", "SERVER_SYNC", "RESET_ERROR"],
};

export function createInitialChatState(messages: Message[] = []): ChatRoomState {
  return {
    phase: derivePhaseFromMessages(messages),
    messages,
    fingerprint: fingerprintMessages(messages),
    optimisticIds: [],
  };
}

/**
 * Pure fingerprint over rendered message fields.
 * If two polls produce the same fingerprint, the FSM returns `changed: false`
 * so the UI skips re-rendering the `<Scroll>` list (zero scroll bounce!).
 */
export function fingerprintMessages(messages: Message[]): string {
  if (messages.length === 0) return "0";
  let out = `${messages.length}|`;
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i];
    out += `${m.id}:${m.status}:${m.stage ?? ""}:${m.content.length}:${m.thinking?.length ?? 0}:${m.error ?? ""}:${m.subthread_status ?? ""}:${m.completion_tokens ?? 0};`;
  }
  return out;
}

/** Derives the canonical FSM phase from server-authoritative messages. */
export function derivePhaseFromMessages(messages: Message[]): ChatPhase {
  let hasWaiting = false;
  let hasStreamingText = false;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.author_kind !== "bot") continue;
    if (m.status === "streaming" && m.content.length > 0) {
      hasStreamingText = true;
    } else if (m.status === "waiting" || m.status === "streaming") {
      hasWaiting = true;
    }
  }
  if (hasStreamingText) return "streaming";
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
  if (!ALLOWED_EVENTS[state.phase].includes(event.type)) {
    return { state, changed: false, rejected: true };
  }

  switch (event.type) {
    case "SEND_REQUEST": {
      const nextMsgs = [...state.messages, event.userMsg, ...event.botPlaceholders];
      const optIds = [event.userMsg.id, ...event.botPlaceholders.map((m) => m.id)];
      return {
        changed: true,
        state: {
          phase: "submitting",
          messages: nextMsgs,
          fingerprint: fingerprintMessages(nextMsgs),
          optimisticIds: optIds,
          lastError: undefined,
          lastTransition: { from: state.phase, to: "submitting", event: event.type },
        },
      };
    }

    case "SEND_ACCEPTED": {
      const optSet = new Set(state.optimisticIds);
      const base = state.messages.filter((m) => !optSet.has(m.id));
      const nextMsgs = [...base, event.userMsg, ...event.botMsgs];
      const nextPhase = derivePhaseFromMessages(nextMsgs);
      return {
        changed: true,
        state: {
          phase: nextPhase,
          messages: nextMsgs,
          fingerprint: fingerprintMessages(nextMsgs),
          optimisticIds: [],
          lastError: undefined,
          lastTransition: { from: state.phase, to: nextPhase, event: event.type },
        },
      };
    }

    case "SEND_FAILED": {
      const optSet = new Set(state.optimisticIds);
      // Keep the user's message so they can see what failed, drop optimistic bot placeholders, append error notice
      const userOnly = state.messages.filter(
        (m) => !optSet.has(m.id) || m.author_kind === "user",
      );
      const nextMsgs = [...userOnly, event.errorMsg];
      return {
        changed: true,
        state: {
          phase: "error",
          messages: nextMsgs,
          fingerprint: fingerprintMessages(nextMsgs),
          optimisticIds: [],
          lastError: event.error,
          lastTransition: { from: state.phase, to: "error", event: event.type },
        },
      };
    }

    case "SERVER_SYNC": {
      const nextFp = fingerprintMessages(event.messages);
      const nextPhase = derivePhaseFromMessages(event.messages);
      // Preserve error phase if nothing changed since SEND_FAILED
      if (state.phase === "error" && nextPhase === "idle") {
        // Only overwrite if server has strictly newer/different messages
        if (nextFp === state.fingerprint) {
          return { state, changed: false };
        }
      }
      if (nextFp === state.fingerprint && nextPhase === state.phase) {
        return { state, changed: false };
      }
      return {
        changed: true,
        state: {
          phase: nextPhase,
          messages: event.messages,
          fingerprint: nextFp,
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
  const steward = members.find((m) => m.is_steward) ?? members[0];
  return steward ? [steward] : [];
}
