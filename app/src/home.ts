import { computed, signal } from "nsh";
import { mentionedMembers, missingMention } from "./collaboration";
import type { AgentProfile, Room } from "./types";

// A home draft is kept separately from the most recently viewed chat. Moving
// between the two surfaces must never retarget a draft or its attachments.
export const HOME_DRAFT = "home:draft";
export function homeDraft(agents: () => AgentProfile[]) {
  const text = signal("");
  const selected = signal<string[]>([]);
  const directory = signal("");
  const error = signal("");
  const sending = signal(false);
  const roster = computed(() => ({ members: agents().map(a => ({
    ...a, agent_id: a.id, alias: a.name, is_steward: false,
  })) }));
  const mentions = computed(() => mentionedMembers(roster().members, text()));
  const invalid = computed(() => missingMention(roster(), "", text()));
  const people = computed(() => {
    const byId = new Map(agents().map(a => [a.id, a]));
    const ids = new Set(selected());
    for (const member of mentions()) ids.add(member.id);
    if (!ids.size) return agents().slice(0, 1);
    return [...ids].map(id => byId.get(id)).filter((a): a is AgentProfile => !!a);
  });
  return { text, selected, directory, error, sending, roster, mentions, invalid, people };
}

export function recentWork(rooms: Room[]) {
  return rooms.filter(r => !r.temporary && !r.active_runs?.length)
    .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at)).slice(0, 5);
}

export function homeTime(value: string, now: Date) {
  const at = new Date(value);
  if (!Number.isFinite(at.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  if (at.toDateString() === now.toDateString()) return pad(at.getHours()) + ":" + pad(at.getMinutes());
  return (at.getFullYear() === now.getFullYear() ? "" : at.getFullYear() + "/") + (at.getMonth()+1) + "/" + at.getDate();
}
