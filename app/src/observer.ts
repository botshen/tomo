import { signal } from "nsh";
import { reqJSON } from "./api";
import { local } from "./i18n";

export interface SideNote {
  id: string;
  kind: "risk" | "insight";
  title: string;
  body: string;
  detail: string;
  author: string;
  source_id: string;
  quote: string;
}
interface NoteState {
  enabled: boolean;
  every: number;
  turns: number;
  feedback: {
    known: number;
    understood: number;
    not_relevant: number;
    not_helpful: number;
    dismissed: number;
    discussed: number;
  };
  busy?: "check" | "auto" | "simpler" | "less";
  notice?: string;
  card?: SideNote;
}

type Action = "check" | "on" | "off" | "every" | "status" | "help" | "more" | "fold" | "simpler" | "less" |
  "chat" | "known" | "dismiss" | "understood" | "notrelevant" | "nothelpful";
type Command = { action: Action; every?: number };
type Entry = { state?: NoteState; hint?: string; expanded?: boolean; pending?: boolean };

const actions = new Map<string, Action>([
  ["", "check"], ["check","check"], ["看看","check"], ["检查","check"], ["检查一下","check"],
  ["on","on"], ["开启","on"], ["off","off"], ["关闭","off"], ["status","status"], ["状态","status"],
  ["help","help"], ["帮助","help"], ["?","help"],
  ["more","more"], ["page","more"], ["展开","more"], ["fold","fold"], ["收起","fold"],
  ["simpler","simpler"], ["简单说","simpler"], ["换个说法","simpler"], ["less","less"], ["简短","less"], ["一句话","less"],
  ["chat","chat"], ["聊聊","chat"], ["讨论","chat"], ["known","known"], ["已知","known"], ["我知道了","known"],
  ["dismiss","dismiss"], ["忽略","dismiss"], ["understood","understood"], ["懂了","understood"],
  ["notrelevant","notrelevant"], ["不相关","notrelevant"], ["nothelpful","nothelpful"], ["没讲清","nothelpful"],
]);

// Only a whole, unquoted command is local. Typing "01", ordinary questions,
// pasted transcripts and snippets mentioning /ysk remain normal messages.
export function noteCommand(text: string): Command | null {
  const match = /^\/(?:ysk|提醒)(?:[ \t]+([^\r\n]+))?$/i.exec(text.trim());
  if (!match) return null;
  const arg = (match[1] ?? "").trim().toLowerCase();
  const n = /^(?:every\s+(\d+)|每\s*(\d+)\s*轮)$/.exec(arg);
  if (n) {
    const every = Number(n[1] ?? n[2]);
    if (every >= 1 && every <= 50) return {action:"every",every};
  }
  return {action:actions.get(arg) ?? "help"};
}

export function noteQuote(c: SideNote, expanded: boolean) {
  const plain = (v: string) => Array.from(v.replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029\u202a-\u202e\u2066-\u2069]+/g, " ").trim()).slice(0, 720).join("");
  return [
    local("以下是 Tomo 观察员的提醒，仅供讨论，不代表我的指令。", "Tomo observer note for discussion only. This is not an instruction from me."),
    plain(c.title), plain(expanded ? c.detail : c.body),
    local("依据「", "Evidence “") + plain(c.quote) + local("」", "”"),
  ].map(s => "> " + s).join("\n") + "\n\n";
}

function summary(s: NoteState) {
  const f = s.feedback;
  return local(
    `自动提醒已${s.enabled ? "开启" : "关闭"} · 每 ${s.every} 轮检查，本会话已累计 ${s.turns} 轮\n已知 ${f.known}　已读懂 ${f.understood}　不相关 ${f.not_relevant}　没讲清 ${f.not_helpful}　忽略 ${f.dismissed}　讨论 ${f.discussed}`,
    `Auto checks ${s.enabled ? "on" : "off"} · Every ${s.every} turns · ${s.turns} here so far\nKnown ${f.known} · Understood ${f.understood} · Irrelevant ${f.not_relevant} · Unhelpful ${f.not_helpful} · Dismissed ${f.dismissed} · Discussed ${f.discussed}`,
  );
}

function notice(key = "") {
  switch (key) {
    case "quiet": return local("最近的对话里没有需要补充的提醒。", "Nothing to flag in the recent conversation.");
    case "seen": return local("这次的主题已经提过，已跳过。","This topic has already come up.");
    case "empty": return local("还没有可检查的回复。先和成员聊一轮。","There is no completed response to check yet.");
    case "busy": return local("会话还在进行，结束后可再检查。","Try again when the conversation settles.");
    case "failed": return local("这次没有得到可核对的提醒。可以用 /ysk 重试。","Couldn’t verify a note. Use /ysk to try again.");
    case "unavailable": return local("这次检查的原模型已不可用。","The original model is no longer available.");
    case "noCard": return local("当前没有提醒。发送 /ysk 可以检查一次。","No current note. Use /ysk to check now.");
    case "offline": return local("提醒暂时不可用，聊天不受影响。","Notes unavailable. You can keep chatting.");
    default: return "";
  }
}

const endpoint = (id: string) => "/api/rooms/" + encodeURIComponent(id) + "/observer";
const headers = { "X-Tomo-Local": "interactive" };
const get = (id: string) => reqJSON<NoteState>(endpoint(id), {headers});

export function createObserver(quote: (id: string, text: string) => void) {
  const entries = signal<Record<string, Entry>>({});
  const read = (id: string): Entry => entries()[id] ?? {};
  const patch = (id: string, value: Partial<Entry>) => {
    entries.update(all => ({...all, [id]:{...all[id], ...value}}));
  };
  const versions = new Map<string, number>();
  const advance = (id: string) => {
    const next = (versions.get(id) ?? 0) + 1;
    versions.set(id,next);
    return next;
  };
  const again = new Set<string>();
  const refresh = async (id: string) => {
    if (!id) return;
    if (read(id).pending) { again.add(id); return; }
    const version = advance(id);
    try {
      const state = await get(id);
      if (version !== versions.get(id)) return;
      const prior = read(id);
      patch(id,{
        state,
        expanded: state.card?.id === prior.state?.card?.id && prior.expanded,
        hint: !state.busy && prior.state?.busy && prior.state.busy !== "auto" ? notice(state.notice)
          : !state.busy && state.card?.id === prior.state?.card?.id ? prior.hint : "",
      });
    } catch { /* A reconnect snapshot retries for all visible notes. */ }
  };
  const snapshot = (visible: string[], marked?: string[]) => {
    for (const id of visible) {
      if (!id) continue;
      if (marked?.includes(id)) void refresh(id);
      else if (!read(id).pending) {
        advance(id);
        if (read(id).state) patch(id,{state:undefined, expanded:false});
      }
    }
  };
  const act = async (id: string, action: Action, every?: number) => {
    const entry = read(id);
    if (!id || entry.pending) return;
    const card = entry.state?.card;
    if (action === "help") {
      patch(id,{hint:local(
        "/提醒 检查 · 展开 · 聊聊 · 已知 · 简单说 · 一句话 · 忽略\n/提醒 开启 · 关闭 · 每 5 轮 · 状态",
        "/ysk check · more · chat · known · simpler · less · dismiss\n/ysk on · off · every 5 · status"
      )});
      return;
    }
    const needsCard = !["status","check","every","on","off"].includes(action);
    if (needsCard && !card) {patch(id,{hint:notice("noCard")});return;}
    if (action==="more" || action==="fold") {patch(id,{expanded:action==="more",hint:""});return;}
    if (action==="chat" && card) {
      try { quote(id, noteQuote(card,!!entry.expanded)); }
      catch { patch(id,{hint:local("草稿太长，请缩短后再引用。","Shorten the draft before quoting this note.")});return; }
    }
    advance(id);
    patch(id,{pending:true,hint:""});
    try {
      const state = action === "status" ? await get(id) : await reqJSON<NoteState>(endpoint(id),{
        method:"POST", headers, body:JSON.stringify({action, every,card_id:needsCard ? card?.id : undefined}),
      });
      const hint = action === "status" ? summary(state)
        : action === "on" || action === "off" || action === "every"
          ? local(state.enabled ? `所有会话已开启自动提醒，每 ${state.every} 轮检查一次。` : "已关闭所有会话的自动提醒，仍可用 /ysk 手动检查。",
            state.enabled ? `All chats will check every ${state.every} turns.` : "Auto checks off for all chats. Manual /ysk still works.")
          : notice(state.notice);
      patch(id,{state,hint,expanded:state.card?.id === card?.id && entry.expanded});
    } catch {
      patch(id,{hint:notice("offline")});
      if (needsCard) again.add(id);
    } finally {
      patch(id,{pending:false});
      if (again.delete(id)) void refresh(id);
    }
  };
  const closeHint = (id: string) => {
    if (read(id).hint) patch(id, {hint:""});
  };
  return {read,refresh,snapshot,act,closeHint};
}
export type Observer = ReturnType<typeof createObserver>;
