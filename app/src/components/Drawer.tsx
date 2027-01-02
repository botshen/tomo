import { Scroll, signal, Text, View } from "nsh";
import { limits, defaultProfile, profileName, profiles, profileHint } from "../budget";
import { Input } from "nsh/base";
import { ConversationPicker } from "./ConversationPicker";
import { setConversationLink, pickDirectory } from "../api";
import { roomPreview, word } from "../collabText";
import { isBusy, roomLabel } from "../collaboration";
import { local, tr } from "../i18n";
import type { BotMood } from "../botAppearance";
import { ProjectAccess } from "./ProjectAccess";
import { CodexAccess } from "./CodexAccess";
import { CopyAccess, ChangesButton } from "./Changes";
import { Avatar } from "./Avatar";
import { memberSubtitle } from "./AgentIdentity";
import { Icon } from "../ui/Icon";
import { ToolbarAction, hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import type { Member, Room, TeamMode } from "../types";

interface DrawerProps {
  room: () => Room | undefined;
  rooms: () => Room[];
  relatedRooms: () => Room[];
  memberMood?: (memberId: string) => BotMood;
  onUpdate: (room: Room) => void;
  onPatch: (id: string, patch: Partial<Pick<Room, "title" | "budget_profile" | "handoff_budget" | "steward_id">>) => Promise<void>;
  onChangeTeam: (mode: TeamMode) => Promise<void>;
  onSaveWorkspace: (id: string, dir: string) => Promise<void>;
  onQuote: import("../diffQuote").AddDiffQuote;
  onClose: () => void;
  onDetach: () => void;
  onInvite: () => void;
  onEditMember: (member: Member) => void;
  onOpenRoom: (roomId: string) => void;
  onAddress: (member: Member) => void;
}

export function Drawer(props: DrawerProps) {
  const rm = props.room();
  if (!rm) return null;
  const members = () => props.room()?.members ?? [];
  const selectingDefault = signal(false);
  const defaultName = () => members().find((m) => m.id === props.room()?.steward_id)?.alias ?? word("noDefault");
  const failedDefault = signal("");
  const setDefault = async (id: string) => {
    if (patching()) return;
    patching.set(true);
    failedDefault.set("");
    try {
      await props.onPatch(rm.id, { steward_id: id });
      selectingDefault.set(false);
    } catch (err) {
      failedDefault.set(String(err));
    } finally {
      patching.set(false);
    }
  };
  const mode = () => props.room()?.team_mode ?? "invited";
  const teamError = signal("");
  const linking = signal(false);
  const editing = signal(false);
  const name = signal(rm.title);
  const nameError = signal("");
  const patching = signal(false);
  const saveName = async () => {
    if (patching()) return;
    const title = name().trim();
    if (!title) { nameError.set(word("renameEmpty")); return; }
    patching.set(true);
    nameError.set("");
    try { await props.onPatch(rm.id, { title }); editing.set(false); }
    catch (e) { nameError.set(String(e)); }
    finally { patching.set(false); }
  };
  const profile = () => props.room()?.budget_profile || defaultProfile;
  const budget = () => props.room()?.handoff_budget || limits[profile()].calls;
  const chooseProfile = async (key: typeof profiles[number]) => {
    if (patching() || isBusy(props.room()) || profile() === key) return;
    teamError.set("");
    patching.set(true);
    try { await props.onPatch(rm.id, { budget_profile: key, handoff_budget: 0 }); }
    catch (e) { teamError.set(String(e)); }
    finally { patching.set(false); }
  };
  const setBudget = async (next: number) => {
    if (patching() || isBusy(props.room()) || budget() === next) return;
    teamError.set("");
    patching.set(true);
    try { await props.onPatch(rm.id, { handoff_budget: next }); }
    catch (e) { teamError.set(String(e)); }
    finally { patching.set(false); }
  };
  const change = async (next: TeamMode) => {
    if (patching() || isBusy(props.room()) || mode() === next) return;
    patching.set(true);
    teamError.set("");
    try { await props.onChangeTeam(next); }
    catch (e) { teamError.set(String(e)); }
    finally { patching.set(false); }
  };
  const dir = signal(rm.work_dir ?? "");
  const saving = signal(false);
  const failed = signal(false);
  const saveWorkspace = async () => {
    if (saving()) return;
    saving.set(true);
    failed.set(false);
    try {
      await props.onSaveWorkspace(rm.id, dir().trim());
      props.onClose();
    } catch {
      failed.set(true);
    } finally {
      saving.set(false);
    }
  };

  return (
    <View class="flex-1 w-full bg-sidebar border-l border-sidebar-border flex-col">
      <View class="shrink-0 h-[58px] pl-4 pr-3 flex-row items-center justify-between border-b border-border/80 bg-card">
        <Text class="text-sm font-semibold text-foreground">{tr().roomInfo}</Text>
        <ToolbarAction label={tr().cancel} icon="close" onPress={props.onClose} />
      </View>

      <Scroll class="flex-1 overflow-hidden px-3.5" contentClass="gap-3 py-3.5 pb-6">
        {/* Room identity */}
        <View class="items-center gap-2 py-1.5">
          <View class="flex-row items-center gap-2">
            {members().slice(0, 4).map((m) => {
              const mood = props.memberMood?.(m.id) ?? "idle";
              return (
                <Avatar
                  color={m.avatar_color}
                  glyph={m.avatar_glyph}
                  seedHint={m.alias}
                  mood={mood}
                  size={42}
                  statusDot={mood === "thinking" || mood === "speaking" ? "busy" : "none"}
                />
              );
            })}
          </View>
          {editing() ? (
            <View class="w-full gap-1">
              <View style={continuousSurface(10)} class="flex-row items-center gap-2 border border-border bg-card pl-2.5 pr-1 py-1">
                <Input accessibilityLabel={tr().roomTitleLabel} value={name()} onChange={({ value }) => name.set(value)}
                  onSubmit={() => void saveName()} submitBehavior="submit" class="flex-1 text-sm text-foreground" />
                <View role="button" accessibilityLabel={tr().save} onPress={() => void saveName()}
                  style={continuousSurface(8)}
                  class="px-2.5 py-1 bg-primary">
                  <Text class="text-xs font-medium text-primary-foreground">{tr().save}</Text>
                </View>
                <View role="button" onPress={() => editing.set(false)} style={continuousSurface(8)} class="w-7 h-7 items-center justify-center active:bg-muted">
                  <Icon name="close" size={13} tone="muted" />
                </View>
              </View>
              {nameError() ? <Text class="text-xs text-destructive">{nameError()}</Text> : null}
            </View>
          ) : (
            <View role="button" accessibilityLabel={word("rename")} style={continuousSurface(10)} class="flex-row items-center gap-1.5 py-1 px-2.5 hover:bg-sidebar-accent active:bg-accent"
              onPress={() => { name.set(props.room()?.title ?? ""); nameError.set(""); editing.set(true); }}>
              <Text class="shrink text-[15px] font-semibold text-foreground line-clamp-2">{props.room()?.title}</Text>
              <Icon name="edit" size={13} tone="muted" />
            </View>
          )}
          <View class="flex-row gap-2 items-center">
            <View role="button" accessibilityLabel={word("detach")} onPress={props.onDetach}
              style={continuousSurface(10)}
              class="px-3 h-8 flex-row gap-1.5 items-center justify-center bg-sidebar-accent active:bg-accent">
              <Icon name="window" size={13} tone="foreground" />
              <Text class="text-xs font-medium text-foreground">{word("detach")}</Text>
            </View>
            {mode() !== "off" && !rm.copy_base ? (
              <View role="button" accessibilityLabel={word("linkedChats")} onPress={() => linking.set(true)}
                style={continuousSurface(10)}
                class="px-3 h-8 justify-center bg-sidebar-accent active:bg-accent">
                <Text class="text-xs font-medium text-foreground">{word("linkedChats")} · {props.room()?.linked_room_ids?.length ?? 0}</Text>
              </View>
            ) : null}
          </View>
        </View>

        {props.room()?.danger_mode ? (
          <Text class="text-xs text-destructive">{local("危险模式已开启 · 在全局设置中管理", "Danger mode is on · Manage in global settings")}</Text>
        ) : props.room()?.work_dir && !props.room()?.copy_base ? (
          <ProjectAccess room={props.room} rooms={props.rooms} onUpdate={props.onUpdate} />
        ) : null}

        <View style={continuousSurface(16)} class="bg-card border border-border/70 px-3 py-2.5 gap-1">
          <View class="flex-row items-center justify-between py-1">
            <Text class="text-[13px] font-semibold text-foreground">{tr().membersHeader(members().length)}</Text>
            <View role="button" accessibilityLabel={tr().inviteMoreAI} onPress={props.onInvite}
              style={continuousSurface(8)}
              class="px-2 h-7 justify-center hover:bg-muted active:bg-accent">
              <Text class="text-xs font-medium text-primary">{tr().inviteShort}</Text>
            </View>
          </View>
          <Each of={members()} key={(m) => m.id}>
            {(m) => (
              <View class="flex-row items-center gap-2 py-1">
                <View role="button" accessibilityLabel={tr().editBtn + " " + m().alias}
                  tooltip={hint(m().alias + " · " + memberSubtitle(m()))}
                  onPress={() => props.onEditMember(m())} style={continuousSurface(10)} class="flex-1 min-w-0 flex-row items-center gap-2.5 px-1 py-1 hover:bg-muted active:bg-accent">
                  <Avatar color={() => m().avatar_color} glyph={() => m().avatar_glyph}
                    seedHint={() => m().alias} mood={() => props.memberMood?.(m().id) ?? "idle"} size={32} />
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-[13px] font-medium text-foreground line-clamp-1">{m().alias}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">{memberSubtitle(m())}</Text>
                  </View>
                  <Icon name="chevron-right" size={13} tone="muted" />
                </View>
                {members().length > 1 ? (
                  <View role="button" accessibilityLabel={word("sendChat") + " " + m().alias}
                    onPress={() => props.onAddress(m())} style={continuousSurface(8)} class="w-8 h-8 items-center justify-center hover:bg-accent bg-muted active:bg-foreground/10">
                    <Icon name="at" size={14} tone="foreground" />
                  </View>
                ) : null}
              </View>
            )}
          </Each>
          {members().length > 1 ? (
            <View class="border-t border-border/65 pt-2 pb-1 gap-1.5">
              <View role="button" accessibilityLabel={word("pickDefault")} onPress={() => selectingDefault.update((v) => !v)}
                style={continuousSurface(8)}
                class="flex-row gap-3 items-center justify-between h-8 px-1 hover:bg-muted active:bg-accent">
                <Text class="text-xs font-medium text-foreground">{tr().steward}</Text>
                <View style={continuousSurface(8)} class="shrink min-w-0 h-7 bg-muted px-2 flex-row items-center gap-1.5">
                  <Text class="shrink text-xs font-medium text-foreground line-clamp-1">{defaultName()}</Text>
                  <Icon name={selectingDefault() ? "chevron-up" : "chevron-down"} size={12} tone="muted" />
                </View>
              </View>
              {selectingDefault() ? (
                <View style={continuousSurface(12)} class="p-1 border border-border/75 gap-0.5">
                  <Each of={[{id: "", alias: word("noDefault")}, ...members()]} key={(m) => m.id}>
                    {(m) => (
                      <View role="button" accessibilityLabel={m().id ? tr().makeSteward + " " + m().alias : word("unsetDefault")}
                        accessibilityState={{ disabled: patching() }} onPress={() => void setDefault(m().id)}
                        style={continuousSurface(8)}
                        class="h-8 flex-row items-center gap-2 px-2 active:bg-accent">
                        <Text class="flex-1 text-xs font-medium text-foreground line-clamp-1">{m().alias}</Text>
                        {(props.room()?.steward_id || "") === m().id ? <Icon name="check" size={13} tone="foreground" /> : null}
                      </View>
                    )}
                  </Each>
                </View>
              ) : null}
              <Text class="text-xs text-muted-foreground">{word(props.room()?.steward_id ? "defaultHint" : "noDefaultHint")}</Text>
              {failedDefault() ? <Text class="text-xs text-destructive">{failedDefault()}</Text> : null}
            </View>
          ) : null}
        </View>

        <View style={continuousSurface(16)} class="bg-card border border-border/70 p-3 gap-2">
          <Text class="text-[13px] font-semibold text-foreground">{word("teamTitle")}</Text>
          <View class="flex-row gap-1 items-center flex-wrap">
            {(["invited", "roster", "off"] as const).map((key) => (
              <View role="button" accessibilityLabel={word(key)} accessibilityState={{ disabled: isBusy(props.room()) }}
                onPress={() => void change(key)}
                style={continuousSurface(8)}
                class={`px-2.5 h-7 items-center justify-center ${mode() === key ? "bg-primary" : "bg-muted"}`}>
                <Text class={`text-xs font-medium ${mode() === key ? "text-primary-foreground" : "text-muted-foreground"}`}>{word(key)}</Text>
              </View>
            ))}
          </View>
          <Text class="text-xs text-muted-foreground">
            {word(isBusy(props.room()) ? "waitSettings" : mode() === "invited" ? "invitedHint" : mode() === "off" ? "offHint" : "rosterHint")}
          </Text>
          <View class="h-[1px] bg-border/60" />
          <Text class="text-xs font-medium text-foreground">{local("自主协作预算", "Autonomous work budget")}</Text>
          <View class="flex-row gap-1.5">
            {profiles.map(key => (
              <View role="button" accessibilityLabel={profileName(key)}
                accessibilityState={{ disabled: patching() || isBusy(props.room()), selected: profile() === key }}
                onPress={() => void chooseProfile(key)} style={continuousSurface(8)}
                class={`flex-1 h-8 items-center justify-center ${profile() === key ? "bg-primary" : "bg-muted"}`}>
                <Text class={`text-xs font-medium ${profile() === key ? "text-primary-foreground" : "text-foreground"}`}>{profileName(key)}</Text>
              </View>
            ))}
          </View>
          <Text class="text-xs text-muted-foreground">{profileHint(profile(), budget())}</Text>
          <Text class="text-xs text-muted-foreground">{local("对本会话的新任务生效。编程和深度档默认自动续跑，可能增加费用。", "Applies to new tasks here. Coding and Deep resume automatically and may cost more.")}</Text>
          <Text class="text-xs font-medium text-foreground">{word("budget")} · {budget()}</Text>
          <View class="flex-row gap-1.5">
            {[4, 8, 16, 24, 32].map((n) => (
              <View role="button" accessibilityLabel={word("budget") + " " + n}
                accessibilityState={{ disabled: patching() || isBusy(props.room()) }}
                onPress={() => void setBudget(n)}
                style={continuousSurface(8)}
                class={`flex-1 h-7 items-center justify-center ${n === budget() ? "border border-border bg-accent" : "bg-muted"}`}>
                <Text class="text-xs font-mono font-medium text-foreground">{n}</Text>
              </View>
            ))}
          </View>
          <Text class="text-xs text-muted-foreground">{word("budgetHint")}</Text>
          {teamError() ? <Text class="text-xs text-destructive">{teamError()}</Text> : null}
        </View>

        {!props.room()?.danger_mode && !rm.delegated && members().some(m => m.engine === "codex") ? <CodexAccess room={props.room} onUpdate={props.onUpdate} /> : null}
        {!rm.delegated && mode() !== "off" ? <CopyAccess room={props.room} onUpdate={props.onUpdate} /> : null}
        {/* Creation and collaboration links do not change a conversation's position. */}
        {props.relatedRooms().length > 0 ? (
          <View style={continuousSurface(16)} class="bg-card border border-border/70 p-3 gap-2">
            <Text class="text-xs font-medium text-muted-foreground">
              {tr().subthreadsHeader(props.relatedRooms().length)}
            </Text>
            {props.relatedRooms().map((sub) => {
              const owner = sub.members[0];
              return (
                <View
                  role="button"
                  onPress={() => props.onOpenRoom(sub.id)}
                  style={continuousSurface(12)}
                  class="flex-row items-center gap-2 px-2.5 py-2 bg-muted/65 active:bg-accent"
                >
                  <Avatar
                    color={owner?.avatar_color ?? "#3B82F6"}
                    glyph={owner?.avatar_glyph ?? "◈"} seedHint={owner?.alias}
                    size={24}
                  />
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-xs font-medium text-foreground line-clamp-1">
                      {roomLabel(sub, props.relatedRooms())}
                    </Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {roomPreview(sub) || owner?.alias || tr().subthreadBadge}
                    </Text>
                  </View>
                  <Icon name="chevron-right" size={13} tone="muted" />
                </View>
              );
            })}
          </View>
        ) : null}

        {/* Card 3: Room metadata */}
        <View style={continuousSurface(16)} class="bg-card border border-border/70 px-3.5 py-3 gap-2.5">
          <View class="flex-row items-center justify-between">
            <Text class="text-xs text-muted-foreground">{tr().roomTitleLabel}</Text>
            <Text class="text-xs font-medium text-foreground line-clamp-1">{props.room()?.title}</Text>
          </View>
          <View class="h-[1px] bg-border/50" />
          {rm.copy_base ? (
            <View class="gap-2">
              <Text class="text-xs font-mono text-muted-foreground">{word("copyMode")} · {rm.copy_base.slice(0,8)}</Text>
              <ChangesButton onQuote={props.onQuote} room={props.room} />
            </View>
          ) : (
          <View class="gap-2">
          <View class="flex-row items-center justify-between">
            <Text class="text-xs text-muted-foreground">{tr().workDirLabel}</Text>
            <View
              role="button"
              onPress={() => {
                void pickDirectory().then((res) => {
                  if (!res.cancelled && res.path) {
                    dir.set(res.path);
                  }
                });
              }}
              style={continuousSurface(8)}
              class="px-2 h-6 flex-row gap-1 bg-muted border border-border/70 items-center justify-center active:bg-accent"
            >
              <Icon name="folder" size={12} tone="muted" />
              <Text class="text-xs font-medium text-foreground">选择…</Text>
            </View>
          </View>
          <View style={continuousSurface(10)} class="px-2.5 py-1.5 bg-muted/60 border border-border/60">
            <Input
              value={dir()}
              placeholder={tr().blankWorkspace}
              onChange={({ value }) => dir.set(value)}
              class="text-xs font-mono text-foreground"
            />
          </View>
          {failed() ? <Text class="text-xs text-destructive">{tr().workspaceError}</Text> : null}
          <View role="button" onPress={() => void saveWorkspace()} style={continuousSurface(10)} class="bg-primary py-2 items-center active:bg-primary/90">
            <Text class="text-[13px] font-medium text-primary-foreground">{saving() ? "…" : tr().save}</Text>
          </View>
          </View>
          )}
        </View>
      </Scroll>
      {linking() ? <ConversationPicker mode="link" room={props.room} rooms={props.rooms}
        selected={() => props.room()?.linked_room_ids ?? []}
        onChoose={async (id, enabled) => props.onUpdate(await setConversationLink(rm.id, id, enabled))}
        onClose={() => linking.set(false)} /> : null}
    </View>
  );
}
