import { signal } from "nsh";
import { mentionedMembers } from "./collaboration";
import type { Room } from "./types";

interface Route {
  target: string;
}

// A draft can be edited from the transcript, a pane and a detached window.
// All of them must show (and send to) the same people.
export function createDraftRouting() {
  const routes = signal<Record<string, Route>>({});
  const automatic: Route = { target: "" };
  const read = (id: string) => routes()[id] ?? automatic;
  const choose = (id: string, target = "") => {
    routes.update((items) => ({ ...items, [id]: { target } }));
  };
  const typed = (room: Room | undefined, text: string) => {
    if (room && read(room.id).target && mentionedMembers(room.members, text).length) choose(room.id);
  };
  const sent = (id: string, previous: Route) => {
    // Don't erase a new selection made while the network request was in flight.
    if (read(id) === previous && previous.target) choose(id);
  };
  return { read, choose, typed, sent };
}

export type DraftRouting = ReturnType<typeof createDraftRouting>;
