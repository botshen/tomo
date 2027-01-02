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
    <View class="gap-1.5 min-w-0 max-w-[680px]">
      <View
        role="button"
        accessibilityLabel={tr().thinking}
        accessibilityState={{ expanded: props.expanded() }}
        onPress={props.onToggle}
        style={continuousSurface(8)}
        class="self-start max-w-full flex-row items-center gap-1.5 -ml-1.5 px-1.5 py-0.5 hover:bg-muted/65 active:bg-accent"
      >
        <Text class="shrink-0 text-[13px] font-medium text-muted-foreground">{tr().thinking}</Text>
        {length() > 0 ? (
          <Text class="shrink-0 text-xs font-mono text-muted-foreground/70">
            {formatCharCount(length(), locale() === "en")}
          </Text>
        ) : null}
        {props.live() && !props.expanded() && snippet() ? (
          <Text class="shrink min-w-0 text-xs text-muted-foreground/65 line-clamp-1">
            · {snippet()}
          </Text>
        ) : null}
        <Icon name={props.expanded() ? "chevron-down" : "chevron-right"} size={12} tone="muted" />
      </View>

      {props.expanded() ? (
        <View class="pl-2.5 gap-1.5 min-w-0 max-w-[640px]">
          <Text class="text-[13px] leading-[21px] text-muted-foreground/85">{body()}</Text>
          {excerpt().truncated ? (
            <View class="flex-row flex-wrap items-center gap-3 pt-0.5">
              <Text class="text-[11px] text-muted-foreground/70">
                {props.full()
                  ? local("已展开全部思考内容", "Showing full reasoning")
                  : local("仅展示最近思考片段", "Showing latest excerpt")}
              </Text>
              <View
                role="button"
                onPress={props.onToggleFull}
                style={continuousSurface(6)}
                class="px-2 py-0.5 bg-muted/60 hover:bg-muted active:bg-accent"
              >
                <Text class="text-[11px] font-medium text-foreground/85">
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
