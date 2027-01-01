import { computed, Text, View } from "nsh";
import { local, locale, tr } from "../i18n";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { formatCharCount, formatThinkingPreview, thinkingHeaderSnippet } from "../ui/toolTrail";

export function ThinkingBlock(props: {
  thinking: () => string;
  live: () => boolean;
  expanded: () => boolean;
  full: () => boolean;
  onToggle: () => void;
  onToggleFull: () => void;
}) {
  const length = computed(() => props.thinking().trim().length);
  const excerpt = computed(() => formatThinkingPreview(props.thinking(), 480));
  const snippet = computed(() => thinkingHeaderSnippet(props.thinking(), 58));
  const body = computed(() => (props.full() ? props.thinking().trim() : excerpt().preview));

  return (
    <View class="gap-1.5 min-w-0">
      <View
        role="button"
        accessibilityLabel={tr().thinking}
        accessibilityState={{ expanded: props.expanded() }}
        onPress={props.onToggle}
        style={continuousSurface(8)}
        class="self-start max-w-full flex-row items-center gap-1.5 px-1.5 py-1 hover:bg-muted/70 active:bg-accent"
      >
        <Icon name="lightbulb" size={13} tone="muted" />
        <Text class="shrink-0 text-xs font-medium text-muted-foreground">{tr().thinking}</Text>
        {length() > 0 ? (
          <Text class="shrink-0 text-[11px] font-mono text-muted-foreground/75">
            {formatCharCount(length(), locale() === "en")}
          </Text>
        ) : null}
        {props.live() ? <View class="shrink-0 w-1.5 h-1.5 rounded-full bg-amber-500/80" /> : null}
        {!props.expanded() && snippet() ? (
          <Text class="shrink min-w-0 text-[11px] text-muted-foreground/70 line-clamp-1">
            · {snippet()}
          </Text>
        ) : null}
        <Icon name={props.expanded() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>

      {props.expanded() ? (
        <View
          style={continuousSurface(12)}
          class="px-3.5 py-2.5 bg-muted/35 border border-border/55 gap-2"
        >
          <Text class="text-xs leading-[19px] text-muted-foreground">{body()}</Text>
          {excerpt().truncated ? (
            <View class="pt-1.5 border-t border-border/45 flex-row items-center justify-between gap-2">
              <Text class="text-[11px] text-muted-foreground/75">
                {props.full()
                  ? local("已展开全部思考内容", "Showing full reasoning")
                  : local("仅展示最近思考片段", "Showing latest excerpt")}
              </Text>
              <View
                role="button"
                onPress={props.onToggleFull}
                style={continuousSurface(6)}
                class="px-2 py-0.5 bg-background/80 hover:bg-muted active:bg-accent"
              >
                <Text class="text-[11px] font-medium text-foreground">
                  {props.full()
                    ? local("只看最近片段", "Show latest only")
                    : local("查看完整思考", "Show full reasoning")}
                </Text>
              </View>
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
