import { computed, Scroll, signal, Text, token, View, windowSize, type InputRef } from "nsh";
import { Input, Menu, MenuItem } from "nsh/base";
import { pickDirectory } from "../api";
import { maxFile, type AttachmentDrafts } from "../attachments";
import { needsAttention, plainPreview, roomLabel } from "../collaboration";
import { roomPreview, statusLabel, word } from "../collabText";
import { HOME_DRAFT, homeTime, recentWork, type homeDraft } from "../home";
import { local, tr } from "../i18n";
import type { AgentProfile, Room, RunSummary } from "../types";
import { hint } from "../ui/Actions";
import { continuousSurface, floatingGlass, glassMainAction, isDarkAppearance } from "../ui/glass";
import { Horizon } from "../ui/Horizon";
import { Icon } from "../ui/Icon";
import { AgentFace } from "./AgentIdentity";
import { AttachButton, DraftAttachments, type createFileViewer } from "./Attachments";
import { ConversationAvatar } from "./Avatar";
import { shortWorkDir as folder } from "./ProjectScope";
import { FirstChat } from "./FirstChat";
import { createMentionMenu, MentionSuggestions } from "./Recipients";

interface Props {
  agents: () => AgentProfile[];
  rooms: () => Room[];
  tasks: () => {room: Room; run: RunSummary}[];
  unread: () => number;
  state: ReturnType<typeof homeDraft>;
  compact: () => boolean;
  connected: () => boolean;
  attachments: AttachmentDrafts;
  viewer: ReturnType<typeof createFileViewer>;
  pick: () => void;
  create: () => void;
  send: () => void;
  resume: (id: string) => void;
  visit: (run: RunSummary) => void;
  inbox: () => void;
  search: () => void;
}

const draftKey = () => HOME_DRAFT;

function ProjectMenu(props: Props) {
  const {directory, error} = props.state;
  const recent = computed(() => [...new Set(props.rooms().map(r => r.work_dir).filter((s): s is string => !!s))].slice(0, 6));
  const pick = async () => {
    try {
      const result = await pickDirectory();
      if (!result.cancelled && result.path) directory.set(result.path);
    } catch (e) { error.set(String(e)); }
  };
  return (
    <Menu align="end" offset={4} popupClass="w-[310px] p-1.5" popupStyle={floatingGlass(14, isDarkAppearance())}
      trigger={
        <View role="button" accessibilityLabel={tr().workDirLabel} tooltip={hint(directory() || tr().workDirLabel)}
          class="flex-row max-w-[40%] items-center gap-1.5 h-8 px-2 hover:bg-muted rounded-lg">
          <Icon name="folder" size={15} />
          <Text class="shrink text-xs text-muted-foreground line-clamp-1">{folder(directory()) || tr().blankWorkspace}</Text>
          <Icon name="chevron-down" size={11} />
        </View>
      }>
      <MenuItem accessibilityLabel={tr().blankWorkspace} onSelect={()=>directory.set("")} class="h-9 px-2 gap-2 flex-row items-center hover:bg-muted rounded-lg">
        <Icon name="chat" size={14} /><Text class="flex-1 text-[13px] text-foreground">{tr().blankWorkspace}</Text>
        {!directory() ? <Icon name="check" size={14} /> : null}
      </MenuItem>
      {recent().map(dir => (
        <MenuItem onSelect={()=>directory.set(dir)} accessibilityLabel={dir}
          class="px-2 gap-2 flex-row items-center hover:bg-muted h-12 rounded-lg">
          <Icon name="folder" size={15} />
          <View class="flex-1 min-w-0 gap-0.5">
            <Text class="text-[13px] font-medium text-foreground line-clamp-1">{folder(dir)}</Text>
            <Text class="text-[11px] text-muted-foreground line-clamp-1">{dir}</Text>
          </View>
          {directory()===dir ? <Icon name="check" size={14} /> : null}
        </MenuItem>
      ))}
      <MenuItem accessibilityLabel={local("选择其他目录…", "Choose a folder…")} onSelect={()=>void pick()} class="h-9 px-2 gap-2 flex-row items-center hover:bg-muted rounded-lg">
        <Icon name="plus" size={14} /><Text class="text-[13px] text-foreground">{local("选择其他目录…","Choose a folder…")}</Text>
      </MenuItem>
    </Menu>
  );
}

function HomeComposer(props: Props) {
  const h = props.state;
  let input: InputRef | null = null;
  const height = signal(40);
  const files = props.attachments;
  const menu = createMentionMenu({
    room: h.roster, target: () => "", draft: h.text,
    onPick: text => { h.text.set(text); input?.focus(); input?.setSelection(text.length); },
  });
  const canSend = computed(() => !h.sending() && props.connected() && h.people().length > 0 &&
    !h.invalid() && files.ready(HOME_DRAFT) && (!!h.text().trim() || files.has(HOME_DRAFT)));
  const submit = () => {
    input?.commitComposition();
    if (canSend()) props.send();
  };
  const recipients = computed(() => h.mentions().length ? h.mentions().map(m=>m.alias) : h.people().map(a=>a.name));
  return (
    <View class="w-full max-w-[772px] gap-1.5">
      <MentionSuggestions menu={menu} />
      {h.error() ? <Text class="text-[13px] text-destructive line-clamp-3">{h.error()}</Text> : null}
      <View style={floatingGlass(22, isDarkAppearance(), h.text() || files.has(HOME_DRAFT) ? "composerActive" : "composer")}
        onFileDrop={({uris})=>files.drop(HOME_DRAFT,uris)}
        class="w-full pt-4 px-3.5 pb-3 gap-2">
        <DraftAttachments id={draftKey} drafts={files} viewer={props.viewer} />
        <View class="px-1">
          <Input ref={el=>{input=el;}} multiline value={h.text()} class="text-[15px] text-foreground"
            accessibilityLabel={local("首页输入框","Home composer")}
            placeholder={local("说说你想做什么，或用 @ 点名成员…","Describe a task or @mention a teammate…")}
            onChange={({value})=>{ menu.reset(); h.error.set(""); h.text.set(value); }}
            onContentSizeChange={({size})=>height.set(Math.min(122,Math.max(40,Math.ceil(size.height)+2)))}
            style={{ height: height(), placeholderColor: token("muted-foreground") }}
            pasteBehavior="report" pasteMaxSize={maxFile}
            onPaste={event=>files.paste(HOME_DRAFT,event,input)}
            onFocus={menu.focus} onBlur={menu.blur} onCompositionChange={menu.composition} onSelectionChange={menu.selection}
            submitBehavior="submit" onSubmit={()=>{if(!menu.submit())submit();}} />
        </View>
        <View class="flex-row items-center gap-1.5">
          <AttachButton id={draftKey} drafts={files} focus={()=>input?.focus()} />
          <View class="flex-1 min-w-0">
            <View role="button" accessibilityLabel={tr().pickMembers} onPress={props.pick}
              tooltip={hint(tr().pickMembers)} style={continuousSurface(9)}
              class="self-start max-w-full h-8 px-2 flex-row items-center gap-1.5 bg-muted hover:bg-accent">
              {h.people().length===1 ? <AgentFace agent={()=>h.people()[0]} size={20} /> : <Icon name="agents" size={15} />}
              <Text class="shrink text-xs font-medium text-foreground line-clamp-1">
                {!props.connected() ? tr().pickMembers : recipients().join(local("、",", ")) || tr().pickMembers}
              </Text>
              <Icon name="chevron-down" size={11} />
            </View>
          </View>
          <ProjectMenu {...props} />
          <View role="button" accessibilityLabel="Send" accessibilityState={{disabled:!canSend()}}
            style={glassMainAction(isDarkAppearance(),!canSend(),"opaque")} onPress={submit}
            class="w-9 h-9 items-center justify-center">
            <Icon name="arrow-up" size={19} strokeWidth={2.1} tone={canSend()?"primary-foreground":"muted"} />
          </View>
        </View>
      </View>
    </View>
  );
}

export function Home(props: Props) {
  const now = new Date();
  const greeting = () => now.getHours() < 6 ? local("夜深了","Good evening") :
    now.getHours() < 12 ? local("早上好","Good morning") : now.getHours() < 18 ? local("下午好","Good afternoon") : local("晚上好","Good evening");
  const date = () => local((now.getMonth()+1)+" 月 "+now.getDate()+" 日  ·  星期"+"日一二三四五六"[now.getDay()],
    ["Sun","Mon","Tue","Wed","Thu","Fri","Sat"][now.getDay()] + "  ·  " +
    ["Jan","Feb","Mar","Apr","May","Jun","Jul","Aug","Sep","Oct","Nov","Dec"][now.getMonth()]+" "+now.getDate());
  const recently = computed(() => recentWork(props.rooms()));
  const visible = computed(() => props.tasks().slice(0, 3));
  const heroHeight = computed(() => Math.round(Math.max(148, Math.min(236, windowSize().height * 0.255))));
  const sides = () => props.compact() ? "px-3.5" : "px-6";
  return (
    <View class="flex-1 min-w-0 h-full py-2 pr-2">
      <View style={continuousSurface(18)} class="flex-1 min-w-0 bg-background border border-border/75 overflow-hidden">
        <Scroll testID="home-content" class="flex-1 min-h-0 overflow-hidden" contentClass="items-center pb-6">
          <Horizon height={() => heroHeight() + 88} />
          <View class={`w-full max-w-[820px] items-center ${sides()}`}>
            <View style={{ height: heroHeight() }} class="items-center justify-center gap-2">
              <Text class="text-[13px] font-medium text-foreground">{date()}</Text>
              <Text class="text-[28px] font-semibold text-foreground">{greeting()}</Text>
            </View>
            {!props.agents().length ? <FirstChat onCreate={props.create} /> : null}
            {props.tasks().length || props.unread() ? (
              <View class="w-full pt-5 gap-2">
                <View role="button" onPress={props.inbox} accessibilityLabel={local("查看全部协作","All activity")}
                  class="flex-row items-center gap-1 px-1 h-7">
                  <Text class="flex-1 font-semibold text-sm text-foreground">{word("inbox")}</Text>
                  <Text class="text-xs text-muted-foreground">{props.unread() ? word("resultNew")+" "+props.unread() : word("active")+" "+props.tasks().length}</Text>
                  <Icon name="chevron-right" size={13} />
                </View>
                <Each of={visible()} key={t=>t.run.id}>
                  {item=>(
                    <View role="button" onPress={()=>item().run.approval_count ? props.inbox() : props.visit(item().run)}
                      accessibilityLabel={item().run.alias+" · "+item().run.title} style={continuousSurface(12)}
                      class={`flex-row items-center px-3 py-3 gap-3 hover:bg-accent ${needsAttention(item().run)?"bg-amber-500/10":"bg-card"}`}>
                      <View class={`w-2 h-2 rounded-full ${needsAttention(item().run)?"bg-amber-500":"bg-indigo-400"}`} />
                      <View class="flex-1 min-w-0 gap-1">
                        <Text class="text-[13px] font-medium text-foreground line-clamp-1">{item().run.alias} · {item().run.title || item().room.title}</Text>
                        <Text class="text-xs text-muted-foreground line-clamp-1">{item().run.question || item().run.progress || item().run.activity || item().room.title}</Text>
                      </View>
                      <Text class="text-xs font-medium text-foreground">{needsAttention(item().run) ? word("attention") : statusLabel(item().run.status)}</Text>
                      <Icon name="chevron-right" size={13}/>
                    </View>
                  )}
                </Each>
              </View>
            ) : null}
            {recently().length ? (
              <View class="w-full pt-6 gap-1.5">
                <View class="flex-row items-center gap-2 px-1 h-7">
                  <Text class="flex-1 text-sm font-semibold text-foreground">{local("继续工作","Pick up where you left off")}</Text>
                  <View role="button" accessibilityLabel={local("搜索所有会话","Search all chats")} onPress={props.search}
                    class="flex-row items-center gap-1 px-1.5 h-7 rounded-md hover:bg-muted">
                    <Text class="text-xs text-muted-foreground">{local("全部会话","All chats")}</Text><Icon name="chevron-right" size={13} />
                  </View>
                </View>
                <View style={continuousSurface(16)} class="w-full bg-card border border-border overflow-hidden">
                  <Each of={recently()} key={r=>r.id}>
                    {(room,i)=>(
                      <View role="button" onPress={()=>props.resume(room().id)}
                        accessibilityLabel={local("继续 ","Resume ")+roomLabel(room(),props.rooms())}
                        class={`flex-row items-center gap-3 px-4 h-[64px] hover:bg-muted active:bg-accent ${i()?"border-t border-border/65":""}`}>
                        <ConversationAvatar room={room} busy={()=>false}/>
                        <View class="flex-1 min-w-0 gap-1">
                          <Text class="text-[14px] font-medium text-foreground line-clamp-1">{roomLabel(room(),props.rooms())}</Text>
                          <Text class="text-xs text-muted-foreground line-clamp-1">{plainPreview(roomPreview(room())) || room().members.map(m=>m.alias).join(" · ")}</Text>
                        </View>
                        {!props.compact() && room().work_dir ? <View class="flex-row max-w-[21%] gap-1.5 items-center pr-2">
                          <Icon name="folder" size={13} /><Text class="shrink text-xs text-muted-foreground line-clamp-1">{folder(room().work_dir!)}</Text>
                        </View> : null}
                        <Text class="text-xs text-muted-foreground">{homeTime(room().updated_at,now)}</Text>
                      </View>
                    )}
                  </Each>
                </View>
              </View>
            ) : null}
          </View>
        </Scroll>
        {props.agents().length ? (
          <View testID="home-composer" class={`shrink-0 items-center pt-2 pb-3 ${sides()}`}>
            <View style={{
              pointerEvents: "none", position: "absolute", left: 0, right: 0, top: -24, height: 24,
              backgroundImage: `linear-gradient(to bottom, ${token("background").slice(0, 7)}00, ${token("background")})`,
            }} />
            <HomeComposer {...props} />
          </View>
        ) : null}
      </View>
    </View>
  );
}
