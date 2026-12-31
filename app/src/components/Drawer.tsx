import { Scroll, Text, View } from "nsh";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { Member, Room } from "../types";

interface DrawerProps {
  room: () => Room | undefined;
  subthreads: () => Room[];
  onClose: () => void;
  onInvite: () => void;
  onEditMember: (member: Member) => void;
  onOpenSubthread: (roomId: string) => void;
  onSpawnSubthread: (member: Member) => void;
}

export function Drawer(props: DrawerProps) {
  const rm = props.room();
  if (!rm) return null;

  return (
    <View class="w-[304px] h-full border-l border-border bg-muted/25 flex-col">
      <View class="shrink-0 h-12 px-4 flex-row items-center justify-between border-b border-border/60 bg-background/80">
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

      <Scroll class="flex-1 overflow-hidden px-3.5" contentClass="gap-3.5 py-4 pb-6">
        {/* Room identity */}
        <View class="items-center gap-2 py-2">
          <View class="flex-row items-center gap-1.5">
            {rm.members.slice(0, 4).map((m) => (
              <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={42} />
            ))}
          </View>
          <Text class="text-base font-semibold text-foreground">{rm.title}</Text>
          <Text class="text-xs text-muted-foreground">
            {rm.members[0]?.model ? `${rm.members[0].model} · ` : ""}
            {tr().membersCount(rm.members.length)}
          </Text>
        </View>

        {/* Card 1: Members */}
        <View class="rounded-2xl bg-background border border-border/75 overflow-hidden">
          <View class="px-3.5 pt-3 pb-2 flex-row items-center justify-between">
            <Text class="text-xs font-semibold text-muted-foreground">
              {tr().membersHeader(rm.members.length)}
            </Text>
            {!rm.parent_id ? (
              <View role="button" onPress={props.onInvite}>
                <Text class="text-xs font-medium text-primary">{tr().inviteShort}</Text>
              </View>
            ) : null}
          </View>

          <View class="px-2 pb-2 gap-1">
            {rm.members.map((m) => (
              <View
                role="button"
                accessibilityLabel={m.alias}
                onPress={() => props.onEditMember(m)}
                class="flex-row items-center gap-2.5 px-2 py-2 rounded-xl active:bg-muted/70"
              >
                <Avatar color={m.avatar_color} glyph={m.avatar_glyph} size={30} />
                <View class="flex-1 gap-0.5">
                  <View class="flex-row items-center gap-1.5">
                    <Text class="text-sm font-medium text-foreground line-clamp-1">{m.alias}</Text>
                    {m.is_steward && rm.members.length > 1 ? (
                      <View class="px-1.5 py-0.5 rounded bg-emerald-500/15">
                        <Text class="text-xs font-medium text-emerald-600">{tr().steward}</Text>
                      </View>
                    ) : (
                      <View class="px-1.5 py-0.5 rounded bg-accent">
                        <Text class="text-xs font-medium text-primary">{tr().botBadge}</Text>
                      </View>
                    )}
                  </View>
                  <Text class="text-xs text-muted-foreground line-clamp-1">
                    {m.model || m.engine}
                    {m.effort ? ` · ${tr().thinkingShort(m.effort)}` : ""}
                  </Text>
                </View>
                <View
                  role="button"
                  onPress={() => props.onSpawnSubthread(m)}
                  class="px-2 h-6 rounded-md bg-accent border border-primary/25 items-center justify-center"
                >
                  <Text class="text-xs font-medium text-primary">{tr().spawnSubthreadShort}</Text>
                </View>
                <Text class="text-sm text-muted-foreground">›</Text>
              </View>
            ))}

            {!rm.parent_id ? (
              <View
                role="button"
                onPress={props.onInvite}
                class="mt-1 px-2.5 py-2 rounded-xl border-t border-border/50 flex-row items-center justify-between active:bg-muted/60"
              >
                <Text class="text-xs font-medium text-foreground">{tr().inviteMoreAI}</Text>
                <Text class="text-sm text-muted-foreground">›</Text>
              </View>
            ) : null}
          </View>
        </View>

        {/* Card 2: Child sub-threads */}
        {props.subthreads().length > 0 ? (
          <View class="rounded-2xl bg-background border border-border/75 p-3 gap-2">
            <Text class="text-xs font-semibold text-muted-foreground">
              {tr().subthreadsHeader(props.subthreads().length)}
            </Text>
            {props.subthreads().map((sub) => {
              const owner = sub.members[0];
              return (
                <View
                  role="button"
                  onPress={() => props.onOpenSubthread(sub.id)}
                  class="flex-row items-center gap-2 px-2 py-2 rounded-xl bg-accent/55 border border-primary/20 active:bg-accent"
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

        {/* Card 3: Room metadata */}
        <View class="rounded-2xl bg-background border border-border/75 px-3.5 py-2.5 gap-2.5">
          <View class="flex-row items-center justify-between">
            <Text class="text-xs text-muted-foreground">{tr().roomTitleLabel}</Text>
            <Text class="text-xs font-medium text-foreground line-clamp-1">{rm.title}</Text>
          </View>
          <View class="h-[1px] bg-border/50" />
          <View class="flex-row items-center justify-between">
            <Text class="text-xs text-muted-foreground">{tr().workDirLabel}</Text>
            <Text class="text-xs font-medium text-foreground line-clamp-1">
              {rm.work_dir || tr().blankWorkspace}
            </Text>
          </View>
        </View>
      </Scroll>
    </View>
  );
}
