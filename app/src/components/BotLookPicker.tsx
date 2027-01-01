import { signal, Text, View } from "nsh";
import {
  BOT_COLORS,
  BOT_EYES,
  BOT_PRESETS,
  BOT_SHAPES,
  encodeBotGlyph,
  randomBotLook,
  resolveBotLook,
  type BotMood,
} from "../botAppearance";
import { Icon } from "../ui/Icon";
import { locale } from "../i18n";
import { BotAvatar } from "./BotAvatar";

interface BotLookPickerProps {
  color: () => string;
  glyph: () => string;
  seedHint: () => string;
  defaultCustomOpen?: boolean;
  onChange: (nextColor: string, nextGlyph: string) => void;
}

const MOOD_SAMPLES: ReadonlyArray<{ id: BotMood; zh: string; en: string }> = [
  { id: "idle", zh: "待机", en: "Idle" },
  { id: "thinking", zh: "思考", en: "Thinking" },
  { id: "speaking", zh: "发言", en: "Speaking" },
  { id: "happy", zh: "开心", en: "Happy" },
  { id: "error", zh: "异常", en: "Error" },
];

export function BotLookPicker(props: BotLookPickerProps) {
  const previewMood = signal<BotMood>("idle");
  const customOpen = signal(Boolean(props.defaultCustomOpen));

  const currentLook = () => resolveBotLook(props.glyph(), props.color(), props.seedHint());
  const isZh = () => locale() === "zh";

  const applyPartial = (
    patch: Partial<{
      shape: (typeof BOT_SHAPES)[number]["id"];
      eyes: (typeof BOT_EYES)[number]["id"];
      finish: "3d" | "2d";
      color: string;
    }>,
  ) => {
    const cur = currentLook();
    // Editing custom traits switches from studio portrait preset to procedural custom build.
    const next = { ...cur, ...patch, presetId: undefined };
    props.onChange(next.color, encodeBotGlyph(next));
  };

  return (
    <View class="gap-4">
      {/* Live Animated Hero Preview + Expression Preview Bar + Roll Random */}
      <View
        style={{ borderCurve: "continuous" }}
        class="p-3 rounded-2xl bg-muted/60 flex-row items-center gap-4"
      >
        <View style={{ borderCurve: "continuous" }} class="w-[84px] h-[84px] items-center justify-center">
          <BotAvatar
            color={currentLook().color}
            glyph={encodeBotGlyph(currentLook())}
            size={76}
            mood={previewMood()}
            animate
          />
        </View>

        <View class="flex-1 min-w-0 gap-2.5">
          <View class="flex-row items-center justify-between gap-2">
            <Text class="text-xs font-medium text-foreground">{isZh() ? "状态动画预览" : "Live State"}</Text>
            <View
              role="button"
              onPress={() => {
                const rolled = randomBotLook(currentLook().presetId ?? currentLook().shape);
                props.onChange(rolled.color, encodeBotGlyph(rolled));
              }}
              class="px-2.5 h-6 rounded-full bg-background border border-border items-center justify-center active:bg-muted"
            >
              <Text class="text-xs font-medium text-foreground">{isZh() ? "随机换一个" : "Shuffle"}</Text>
            </View>
          </View>

          <View class="flex-row flex-wrap gap-1">
            {MOOD_SAMPLES.map((m) => {
              const on = previewMood() === m.id;
              return (
                <View
                  role="button"
                  onPress={() => previewMood.set(m.id)}
                  class={`px-2.5 h-6 rounded-full border items-center justify-center ${
                    on ? "bg-primary border-primary" : "bg-background border-border/80 active:bg-muted"
                  }`}
                >
                  <Text
                    class={`text-xs font-medium ${on ? "text-primary-foreground" : "text-muted-foreground"}`}
                  >
                    {isZh() ? m.zh : m.en}
                  </Text>
                </View>
              );
            })}
          </View>
        </View>
      </View>

      {/* Built-in Handcrafted 3D Studio Companion Gallery */}
      <View class="gap-2">
        <Text class="text-xs font-medium text-muted-foreground">
          {isZh() ? "内置 Tomo Studio 形象" : "Tomo Studio Companions"}
        </Text>
        <View class="flex-row flex-wrap gap-2.5">
          {BOT_PRESETS.map((p) => {
            const cur = currentLook();
            const active = cur.presetId === p.id;
            return (
              <View
                role="button"
                accessibilityLabel={isZh() ? p.zh : p.en}
                onPress={() => props.onChange(p.look.color, encodeBotGlyph(p.look))}
                accessibilityState={{ selected: active }}
                style={{ borderCurve: "continuous", width: "23.5%" }}
                class={`py-2 px-1.5 rounded-2xl border items-center gap-1.5 ${
                  active
                    ? "bg-accent border-primary/80"
                    : "bg-background border-border/65 hover:bg-muted active:bg-accent"
                }`}
              >
                <BotAvatar color={p.look.color} glyph={encodeBotGlyph(p.look)} size={58} animate={false} />
                <Text
                  class={`text-xs font-medium line-clamp-1 ${
                    active ? "text-foreground" : "text-muted-foreground"
                  }`}
                >
                  {isZh() ? p.zh : p.en}
                </Text>
              </View>
            );
          })}
        </View>
      </View>

      {/* Collapsible Custom Builder ("自己搭一个") */}
      <View
        style={{ borderCurve: "continuous" }}
        class="rounded-2xl border border-border/80 bg-muted/35 overflow-hidden"
      >
        <View
          role="button"
          onPress={() => customOpen.update((v) => !v)}
          class="px-3.5 h-9 flex-row items-center justify-between active:bg-muted/70"
        >
          <Text class="text-xs font-medium text-foreground">
            {isZh()
              ? "自己搭一个（形态 · 眼神 · 材质 · 配色）"
              : "Custom Builder (Shape · Eyes · Finish · Color)"}
          </Text>
          <Icon name={customOpen() ? "chevron-down" : "chevron-right"} size={13} tone="muted" />
        </View>

        {customOpen() ? (
          <View class="px-3.5 pb-3.5 pt-1 gap-3 border-t border-border/60">
            {/* 3D / 2D Finish */}
            <View class="flex-row gap-1.5 pt-1">
              {(["3d", "2d"] as const).map((fin) => {
                const on = !currentLook().presetId && currentLook().finish === fin;
                return (
                  <View
                    role="button"
                    onPress={() => applyPartial({ finish: fin })}
                    class={`flex-1 h-7 rounded-lg border items-center justify-center ${
                      on ? "bg-primary border-primary" : "bg-background border-border/80"
                    }`}
                  >
                    <Text class={`text-xs font-medium ${on ? "text-primary-foreground" : "text-foreground"}`}>
                      {fin === "3d"
                        ? isZh()
                          ? "3D 陶瓷光感"
                          : "3D Ceramic"
                        : isZh()
                          ? "2D 极简平面"
                          : "2D Flat"}
                    </Text>
                  </View>
                );
              })}
            </View>

            {/* 8 Original Shapes */}
            <View class="gap-1">
              <Text class="text-xs text-muted-foreground">{isZh() ? "形态" : "Shape"}</Text>
              <View class="flex-row flex-wrap gap-1.5">
                {BOT_SHAPES.map((sh) => {
                  const on = !currentLook().presetId && currentLook().shape === sh.id;
                  return (
                    <View
                      role="button"
                      accessibilityLabel={isZh() ? sh.zh : sh.en}
                      onPress={() => applyPartial({ shape: sh.id })}
                      class={`w-12 h-12 rounded-xl border items-center justify-center ${
                        on ? "bg-accent border-primary" : "bg-background border-border/70 active:bg-muted"
                      }`}
                    >
                      <BotAvatar
                        color={currentLook().color}
                        glyph={encodeBotGlyph({ ...currentLook(), shape: sh.id, presetId: undefined })}
                        size={34}
                        animate={false}
                      />
                    </View>
                  );
                })}
              </View>
            </View>

            {/* 5 Eye Archetypes */}
            <View class="gap-1">
              <Text class="text-xs text-muted-foreground">{isZh() ? "眼神" : "Eyes"}</Text>
              <View class="flex-row flex-wrap gap-1.5">
                {BOT_EYES.map((ey) => {
                  const on = !currentLook().presetId && currentLook().eyes === ey.id;
                  return (
                    <View
                      role="button"
                      onPress={() => applyPartial({ eyes: ey.id })}
                      class={`px-2.5 h-7 rounded-lg border items-center justify-center ${
                        on ? "bg-primary border-primary" : "bg-background border-border/80"
                      }`}
                    >
                      <Text class={`text-xs font-medium ${on ? "text-primary-foreground" : "text-foreground"}`}>
                        {isZh() ? ey.zh : ey.en}
                      </Text>
                    </View>
                  );
                })}
              </View>
            </View>

            {/* 10 Studio Colors */}
            <View class="gap-1">
              <Text class="text-xs text-muted-foreground">{isZh() ? "配色" : "Palette"}</Text>
              <View class="flex-row flex-wrap gap-2">
                {BOT_COLORS.map((c) => {
                  const on =
                    !currentLook().presetId && currentLook().color.toLowerCase() === c.hex.toLowerCase();
                  return (
                    <View
                      role="button"
                      accessibilityLabel={isZh() ? c.zh : c.en}
                      onPress={() => applyPartial({ color: c.hex })}
                      class={`w-7 h-7 rounded-full items-center justify-center border-2 ${
                        on ? "border-foreground" : "border-transparent"
                      }`}
                    >
                      <View class="w-5 h-5 rounded-full" style={{ backgroundColor: c.hex }} />
                    </View>
                  );
                })}
              </View>
            </View>
          </View>
        ) : null}
      </View>
    </View>
  );
}
