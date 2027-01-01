import { computed, effect, signal, Scroll, Text, View, type ScrollRef } from "nsh";
import { Dialog, Input } from "nsh/base";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { word } from "../collabText";
import { tr } from "../i18n";
import { quoteOutput, terminalLines } from "../terminal";

export function QuoteDialog(props: {
  screen: string;
  title: string;
  close: () => void;
  onQuote: (text: string) => void;
}) {
  const lines = terminalLines(props.screen);
  const selected = signal<number[]>([]);
  const editing = signal(false);
  const content = signal("");
  const error = signal("");
  let list: ScrollRef | null = null;
  effect(() => {
    if (editing()) return;
    const timer = setTimeout(() => list?.scrollToEnd({ animated: false }), 16);
    return () => clearTimeout(timer);
  });
  const toggle = (n: number) =>
    selected.update((ids) => (ids.includes(n) ? ids.filter((i) => i !== n) : [...ids, n]));
  const excerpt = computed(() =>
    lines
      .filter((l) => selected().includes(l.number))
      .map((l) => l.text)
      .join("\n"),
  );
  const enabled = () => !!(editing() ? content() : excerpt()).trim();
  const next = () => {
    if (!enabled()) return;
    if (!editing()) {
      content.set(excerpt());
      editing.set(true);
      return;
    }
    try {
      props.onQuote(quoteOutput(word("terminals") + " · " + props.title, content()));
      props.close();
    } catch (e) {
      error.set(String(e));
    }
  };
  return (
    <Dialog
      open
      onCancel={props.close}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/40"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-4"
    >
      <View style={continuousSurface(20)} class="w-[660px] max-w-full h-[520px] max-h-full overflow-hidden bg-card border border-border shadow-xl">
        <View class="shrink-0 flex-row items-center px-5 h-[52px] border-b border-border/70 gap-3">
          <Text class="text-[15px] text-foreground font-semibold">{word("excerpt")}</Text>
          <Text class="flex-1 min-w-0 text-xs font-mono text-muted-foreground line-clamp-1">{props.title}</Text>
          <View
            role="button"
            accessibilityLabel={word("cancel")}
            onPress={props.close}
            style={continuousSurface(8)}
            class="items-center justify-center w-7 h-7 active:bg-muted"
          >
            <Icon name="close" size={14} tone="muted" />
          </View>
        </View>
        <Text class="shrink-0 px-4 py-3 text-xs text-muted-foreground">
          {word(editing() ? "excerptReview" : "excerptHint")}
        </Text>
        {editing() ? (
          <View class="flex-1 mx-4 rounded-xl border border-border bg-muted/30 p-3">
            <Input
              multiline
              value={content()}
              accessibilityLabel={word("excerptEdit")}
              onChange={({ value }) => {
                error.set("");
                content.set(value);
              }}
              class="flex-1 font-mono text-sm text-foreground"
            />
          </View>
        ) : (
          <Scroll
            ref={(el) => {
              list = el;
            }}
            class="flex-1 overflow-hidden mx-4 rounded-xl bg-[#151820]"
            contentClass="p-2 gap-0.5"
          >
            {!lines.length ? <Text class="p-3 text-sm text-zinc-300">{word("excerptNone")}</Text> : null}
            <Each of={lines} key={(line) => line.number}>
              {(line) => (
                <View
                  role="button"
                  accessibilityLabel={line().number + " · " + line().text}
                  onPress={() => toggle(line().number)}
                  class={`py-1.5 px-2 rounded-md flex-row gap-2 ${selected().includes(line().number) ? "bg-emerald-500/20" : "active:bg-zinc-700"}`}
                >
                  <Text class="text-xs font-mono w-4 text-emerald-300">
                    {selected().includes(line().number) ? "✓" : " "}
                  </Text>
                  <Text class="text-xs font-mono w-9 text-zinc-400">{line().number}</Text>
                  <Text class="flex-1 min-w-0 text-xs font-mono text-zinc-100">{line().text}</Text>
                </View>
              )}
            </Each>
          </Scroll>
        )}
        {error() ? <Text class="text-xs text-destructive px-4 pt-2">{error()}</Text> : null}
        <View class="shrink-0 flex-row items-center justify-between px-4 py-3 gap-2">
          {editing() ? (
            <View
              role="button"
              onPress={() => {
                editing.set(false);
                error.set("");
              }}
              style={continuousSurface(8)}
              class="px-2 h-8 flex-row items-center gap-1 active:bg-accent"
            >
              <Icon name="chevron-left" size={13} tone="muted" />
              <Text class="text-xs text-muted-foreground">{word("excerptBack")}</Text>
            </View>
          ) : (
            <View class="flex-row gap-2 items-center">
              <View
                role="button"
                onPress={() => selected.set(lines.slice(-10).map((l) => l.number))}
                class="bg-muted px-2 h-8 rounded-lg justify-center"
              >
                <Text class="text-xs text-foreground">{word("excerptLast")}</Text>
              </View>
              <View
                role="button"
                onPress={() => selected.set([])}
                class="px-1 h-8 rounded-lg justify-center"
              >
                <Text class="text-xs text-muted-foreground">
                  {tr().clear} · {selected().length}
                </Text>
              </View>
            </View>
          )}
          <View
            role="button"
            onPress={next}
            accessibilityLabel={word(editing() ? "excerptAdd" : "excerptEdit")}
            accessibilityState={{ disabled: !enabled() }}
            class={`h-8 px-3 rounded-lg justify-center ${enabled() ? "bg-primary" : "bg-muted"}`}
          >
            <Text
              class={`text-xs font-medium ${enabled() ? "text-primary-foreground" : "text-muted-foreground"}`}
            >
              {word(editing() ? "excerptAdd" : "excerptEdit")}
            </Text>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
