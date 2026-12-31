import { Scroll, signal, Text, View } from "nsh";
import { Input } from "nsh/base";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { Member, Room } from "../types";

interface DrawerProps {
  room: () => Room | undefined;
  subthreads: () => Room[];
  onClose: () => void;
  onInvite: () => void;
  onOpenSubthread: (roomId: string) => void;
  onSpawnSubthread: (member: Member) => void;
  onSetSteward: (memberId: string) => void;
  onSaveSoul: (memberId: string, soul: string) => void;
}

export function Drawer(props: DrawerProps) {
  const editingId = signal<string | null>(null);
  const soulDraft = signal("");

  const startEdit = (m: Member) => {
    editingId.set(m.id);
    soulDraft.set(m.soul ?? "");
  };

  const commitSoul = (memberId: string) => {
    props.onSaveSoul(memberId, soulDraft());
    editingId.set(null);
  };

  const rm = props.room();
  if (!rm) return null;

  return (
    <View class="w-[304px] h-full border-l border-border bg-background flex-col">
      <View class="shrink-0 h-12 px-4 flex-row items-center justify-between border-b border-border/70">
        <Text class="text-sm font-semibold text-foreground">{tr().roomInfo}</Text>
        <View
          role="button"
          accessibilityLabel={tr().cancel}
          onPress={props.onClose}
          class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
        >
          <Text class="text-sm text-muted-foreground">✕</Text>
        </View>
      </View>

      <Scroll class="flex-1 overflow-hidden px-4" contentClass="gap-4 py-3 pb-6">
        {/* Room summary */}
        <View class="items-center gap-2 py-2">
          <View class="flex-row items-center gap-1.5">
            {rm.members.slice(0, 4).map((m) => (
              <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={36} />
            ))}
          </View>
          <Text class="text-base font-semibold text-foreground">{rm.title}</Text>
          <Text class="text-xs text-muted-foreground">{tr().membersCount(rm.members.length)}</Text>
        </View>

        {/* Active child sub-threads of this room */}
        {props.subthreads().length > 0 ? (
          <View class="gap-2">
            <Text class="text-xs font-semibold text-muted-foreground">
              {tr().subthreadsHeader(props.subthreads().length)}
            </Text>
            {props.subthreads().map((sub) => {
              const owner = sub.members[0];
              return (
                <View
                  role="button"
                  onPress={() => props.onOpenSubthread(sub.id)}
                  class="flex-row items-center gap-2 px-2.5 py-2 rounded-xl bg-accent/60 border border-primary/25 active:bg-accent"
                >
                  <Avatar
                    color={owner?.avatar_color ?? "#3B82F6"}
                    glyph={owner?.avatar_glyph ?? "◈"}
                    size={22}
                  />
                  <View class="flex-1 gap-0.5">
                    <Text class="text-xs font-medium text-foreground line-clamp-1">
                      {sub.title}
                    </Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {sub.last_preview || owner?.alias || tr().subthreadBadge}
                    </Text>
                  </View>
                  <Text class="text-xs font-medium text-primary">›</Text>
                </View>
              );
            })}
          </View>
        ) : null}

        {/* Members roster */}
        <View class="gap-2">
          <View class="flex-row items-center justify-between">
            <Text class="text-xs font-semibold text-muted-foreground">
              {tr().membersHeader(rm.members.length)}
            </Text>
            {!rm.parent_id ? (
              <View
                role="button"
                onPress={props.onInvite}
                class="px-2.5 h-6 rounded-md bg-accent items-center justify-center"
              >
                <Text class="text-xs font-medium text-primary">{tr().inviteShort}</Text>
              </View>
            ) : null}
          </View>

          {rm.members.map((m) => {
            const isEditing = editingId() === m.id;
            return (
              <View class="p-2.5 rounded-xl bg-muted/55 border border-border/70 gap-2">
                <View class="flex-row items-center gap-2.5">
                  <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={28} />
                  <View class="flex-1 gap-0.5">
                    <View class="flex-row items-center gap-1.5">
                      <Text class="text-sm font-medium text-foreground line-clamp-1">
                        {m.alias}
                      </Text>
                      {m.is_steward ? (
                        <View class="px-1.5 py-0.5 rounded bg-emerald-500/15">
                          <Text class="text-xs font-medium text-emerald-600">{tr().steward}</Text>
                        </View>
                      ) : null}
                    </View>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {m.engine} · {m.model || "default"}
                    </Text>
                  </View>
                </View>

                {m.soul && !isEditing ? (
                  <Text class="text-xs text-muted-foreground line-clamp-2">
                    {tr().soulPrefix}
                    {m.soul}
                  </Text>
                ) : null}

                {isEditing ? (
                  <View class="gap-2">
                    <View class="bg-background rounded-lg px-2.5 py-1.5 border border-border">
                      <Input
                        value={soulDraft()}
                        placeholder={tr().soulPlaceholder}
                        multiline
                        onChange={({ value }) => soulDraft.set(value)}
                        class="text-xs text-foreground min-h-[48px]"
                      />
                    </View>
                    <View class="flex-row justify-end gap-1.5">
                      <View
                        role="button"
                        onPress={() => editingId.set(null)}
                        class="px-2.5 h-6 rounded-md border border-border items-center justify-center"
                      >
                        <Text class="text-xs text-foreground">{tr().cancel}</Text>
                      </View>
                      <View
                        role="button"
                        onPress={() => commitSoul(m.id)}
                        class="px-2.5 h-6 rounded-md bg-primary items-center justify-center"
                      >
                        <Text class="text-xs font-medium text-primary-foreground">
                          {tr().saveSoul}
                        </Text>
                      </View>
                    </View>
                  </View>
                ) : (
                  <View class="flex-row flex-wrap items-center gap-1.5">
                    <View
                      role="button"
                      onPress={() => props.onSpawnSubthread(m)}
                      class="px-2 h-6 rounded-md bg-accent border border-primary/25 items-center justify-center"
                    >
                      <Text class="text-xs font-medium text-primary">{tr().spawnSubthreadShort}</Text>
                    </View>
                    <View
                      role="button"
                      onPress={() => startEdit(m)}
                      class="px-2 h-6 rounded-md bg-background border border-border items-center justify-center"
                    >
                      <Text class="text-xs text-foreground">{tr().editSoul}</Text>
                    </View>
                    {!m.is_steward && !rm.parent_id ? (
                      <View
                        role="button"
                        onPress={() => props.onSetSteward(m.id)}
                        class="px-2 h-6 rounded-md bg-background border border-border items-center justify-center"
                      >
                        <Text class="text-xs text-foreground">{tr().makeSteward}</Text>
                      </View>
                    ) : null}
                  </View>
                )}
              </View>
            );
          })}
        </View>
      </Scroll>
    </View>
  );
}
