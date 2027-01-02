import { computed, effect, signal, View } from "nsh";
import { messageMood } from "../botMood";
import { clips } from "../ui/botMotion";
import type { Message, Room } from "../types";
import { BotAvatar, type BotAvatarProps } from "./BotAvatar";

export type AvatarProps = BotAvatarProps;

export function Avatar(props: AvatarProps) {
  return <BotAvatar {...props} size={props.size ?? 34} />;
}

// Show a group as a group. Picking a different default recipient never
// promotes a member to the room icon or rearranges the people in it.
export function ConversationAvatar(props: { room: () => Room; busy: () => boolean }) {
  const members = () => props.room()?.members ?? [];
  const first = () => members()[0];
  const pair = ["top-0 left-0", "bottom-0 right-0"];
  const trio = ["top-0 left-2", "bottom-0 left-0", "bottom-0 right-0"];
  return (
    <View class="w-10 h-10 shrink-0 items-center justify-center">
      {members().length < 2 ? (
        <Avatar
          color={() => first()?.avatar_color}
          glyph={() => first()?.avatar_glyph}
          seedHint={() => first()?.alias || props.room()?.title}
          mood={() => (props.busy() ? "thinking" : "idle")}
          animate={false}
          statusDot={() => (props.busy() ? "busy" : "none")}
          size={38}
        />
      ) : (
        <View class="w-10 h-10">
          {members()
            .slice(0, 3)
            .map((m, index) => (
              <View class={`absolute ${(members().length === 2 ? pair : trio)[index]}`}>
                <Avatar
                  color={m.avatar_color}
                  glyph={m.avatar_glyph}
                  seedHint={m.alias}
                  size={members().length === 2 ? 25 : 21}
                  animate={false}
                />
              </View>
            ))}
          {props.busy() ? (
            <View class="absolute -bottom-0.5 -right-0.5 rounded-full bg-sky-500 border-2 border-background w-2.5 h-2.5" />
          ) : null}
        </View>
      )}
    </View>
  );
}

// Runs retain the sender's historical alias. Use the stable, room-scoped
// member ID for a portrait, never match a potentially re-used display name.
export function RunAvatar(props: {
  rooms: () => Room[];
  run: () => { room_id: string; member_id?: string };
  size?: number;
}) {
  const member = computed(() => {
    const { room_id, member_id } = props.run();
    return member_id ? props.rooms().find(r => r.id === room_id)?.members.find(m => m.id === member_id) : undefined;
  });
  return member() ? (
    <Avatar color={() => member()?.avatar_color} glyph={() => member()?.avatar_glyph}
      seedHint={() => member()?.alias} size={props.size ?? 28} animate={false} />
  ) : null;
}

// A row can be recycled by the native list. Celebrate only a completion
// observed on this same, mounted message, never when scrolling into history.
export function ReplyAvatar(props: {
  message: () => Message;
  room: () => Room | undefined;
  history?: () => string;
  size: number;
}) {
  const id = computed(() => props.message().id);
  const status = computed(() => props.message().status);
  const reaction = signal<"happy" | "error" | null>(null);
  const live = computed(() => !props.history?.() && (status() === "waiting" || status() === "streaming"));
  let previous = "";
  effect(() => {
    const completed = previous === id() && !!previous && !props.history?.();
    previous = live() ? id() : "";
    const next = completed && status() === "done" ? "happy" : completed && status() === "error" ? "error" : null;
    reaction.set(next);
    if (next) {
      const timer = setTimeout(() => reaction.set(null), clips[next].duration);
      return () => clearTimeout(timer);
    }
  });
  const mood = computed(() => {
    const m = messageMood(props.message(), live() ? props.room() : undefined);
    return reaction() === "happy" && m === "idle" ? "happy" : m;
  });
  return (
    <Avatar color={() => props.message().avatar_color} glyph={() => props.message().avatar_glyph}
      seedHint={() => props.message().author_name} mood={mood} size={props.size}
      animate={props.history?.() ? false : undefined} />
  );
}
