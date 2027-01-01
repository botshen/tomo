import { Scroll, Text, View, windowSize } from "nsh";
import { local } from "../i18n";
import type { Observer } from "../observer";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";

export function ObserverNote(props: {
  id: () => string;
  notes: Observer;
  source: (message: string) => void;
  compact?: boolean;
  focus?: () => void;
}) {
  const view = () => props.notes.read(props.id());
  const note = () => view().state?.card;
  const risk = () => note()?.kind === "risk";
  const more = () => !!view().expanded;
  const waiting = () => view().state?.busy;
  const rewriting = () => waiting()==="simpler" || waiting()==="less";
  const call = (action: Parameters<Observer["act"]>[1]) => {
    void props.notes.act(props.id(),action);
    if (action==="chat") props.focus?.();
  };
  const text = () => view().hint || (waiting()==="check" && !note()
    ? local("正在查看最近的对话…","Checking the recent conversation…") : "");
  const toggle = () => more() ? local("收起提醒","Collapse note") : local("展开提醒","Expand note");
  const labels = (): ReadonlyArray<{action: Parameters<Observer["act"]>[1], text:string}> => more()
    ? [{action:"understood",text:local("懂了","Understood")}, {action:"chat",text:local("聊聊","Discuss")},
       {action:"notrelevant",text:local("不相关","Irrelevant")}, {action:"nothelpful",text:local("没讲清","Unhelpful")}] as const
    : [{action:"known",text:local("已知","Known")}, {action:"chat",text:local("聊聊","Discuss")}] as const;

  return (
    <>
      {text() ? (
        <View style={continuousSurface(12)} class="shrink-0 flex-row items-center gap-2 px-3 py-2 bg-card border border-border">
          <Icon name="lightbulb" size={15} />
          <Text class="flex-1 text-xs text-muted-foreground">{text()}</Text>
          {view().hint ? (
            <View role="button" accessibilityLabel={local("关闭提醒提示","Close note status")} onPress={() => props.notes.closeHint(props.id())}
              class="w-6 h-6 rounded-full items-center justify-center active:bg-accent">
              <Icon name="close" size={13} />
            </View>
          ) : null}
        </View>
      ) : null}
      {note() ? (
        <View class={`shrink-0 gap-1.5 px-3 pt-2.5 pb-1.5 bg-card shadow-sm border ${risk() ? "border-amber-500/45" : "border-emerald-500/35"}`}
          style={continuousSurface(15)}>
          <View class="flex-row gap-2 items-center">
            <View role="button" accessibilityLabel={toggle()} accessibilityState={{expanded:more()}}
              onPress={() => call(more() ? "fold" : "more")} class="flex-1 min-w-0 flex-row items-center gap-1.5">
              <Icon name="lightbulb" size={16} tone={risk() ? "amber" : "emerald"} />
              <Text class={`text-xs font-semibold ${risk() ? "text-amber-600" : "text-emerald-600"}`}>
                {risk() ? local("请留意","Heads up") : local("你可能想知道","You should know")}
              </Text>
              <Text class={`shrink min-w-0 font-semibold text-foreground line-clamp-1 ${props.compact ? "text-[13px]" : "text-sm"}`}>{note()?.title}</Text>
              <Icon name={more() ? "chevron-up" : "chevron-down"} size={13} />
            </View>
            <View role="button" accessibilityLabel={local("忽略这条提醒","Dismiss note")} onPress={() => call("dismiss")}
              class="h-6 w-6 rounded-full items-center justify-center active:bg-accent">
              <Icon name="close" size={14} />
            </View>
          </View>
          {more() ? (
            <Scroll style={{maxHeight:Math.min(148,Math.floor(windowSize().height * 0.22))}} contentClass="gap-2 pb-0.5">
              <View selectable><Text class={props.compact ? "text-[13px] text-foreground" : "text-sm text-foreground"}>{note()?.detail}</Text></View>
              <View role="button" accessibilityLabel={local("查看提醒依据","Go to evidence")}
                class="flex-row items-center gap-2 border-l-2 border-border pl-2 py-0.5 active:bg-muted"
                onPress={() => { const id=note()?.source_id; if (id) {call("fold"); props.source(id);} }}>
                <Text class="flex-1 min-w-0 text-xs text-muted-foreground line-clamp-2">{note()?.quote}</Text>
                <Icon name="external" size={13} />
              </View>
            </Scroll>
          ) : (
            <View role="button" accessibilityLabel={local("阅读提醒详情","Read full note")} onPress={() => call("more")}>
              <Text class={`text-foreground line-clamp-3 ${props.compact ? "text-[13px]" : "text-sm"}`}>{note()?.body}</Text>
            </View>
          )}
          <View class="flex-row items-center flex-wrap gap-1">
            <Each of={labels()} key={l => l.action}>
              {item => (
                <View role="button" accessibilityLabel={item().text}
                  onPress={() => call(item().action)}
                  style={continuousSurface(7)}
                  class={`h-6 px-2 justify-center active:bg-accent ${item().action==="chat" ? "bg-muted" : ""}`}>
                  <Text class={`text-xs ${item().action==="chat" ? "font-medium text-foreground" : "text-muted-foreground"}`}>{item().text}</Text>
                </View>
              )}
            </Each>
            <View class="flex-1" />
            {rewriting() || waiting()==="check" ? (
              <Text class="text-xs text-muted-foreground">{rewriting() ? local("换个说法…","Rewriting…") : local("检查中…","Checking…")}</Text>
            ) : !props.compact || !more() ? (
              <Text class="text-[11px] text-muted-foreground line-clamp-1">{props.compact ? "/ysk" : note()?.author + " · /ysk"}</Text>
            ) : null}
          </View>
        </View>
      ) : null}
    </>
  );
}
