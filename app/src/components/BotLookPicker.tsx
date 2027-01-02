import { batch, Canvas, colorScheme, computed, signal, Text, View } from "nsh";
import {
  BOT_COLORS, BOT_EYES, BOT_PRESETS, BOT_SHAPES, encodeBotGlyph,
  randomBotLook, resolveBotLook, type BotLook, type BotMood,
} from "../botAppearance";
import { local } from "../i18n";
import { hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";
import { BotAvatar } from "./BotAvatar";

interface BotLookPickerProps {
  color: () => string;
  glyph: () => string;
  seedHint: () => string;
  onChange: (nextColor: string, nextGlyph: string) => void;
}

const states: ReadonlyArray<[BotMood, string, string]> = [
  ["idle", "待机", "Idle"],
  ["thinking", "思考", "Think"],
  ["working", "执行", "Work"],
  ["speaking", "发言", "Talk"],
  ["waiting", "待答", "Wait"],
  ["happy", "完成", "Done"],
  ["error", "异常", "Error"],
];

function Option(props: { label: string; selected: boolean; press: () => void }) {
  return (
    <View role="button" accessibilityLabel={props.label} accessibilityState={{ selected: props.selected }}
      onPress={props.press} style={continuousSurface(8)}
      class={`px-2.5 h-7 items-center justify-center ${
        props.selected ? "bg-primary" : "hover:bg-foreground/5 active:bg-foreground/10"
      }`}>
      <Text class={`text-xs font-medium ${props.selected ? "text-primary-foreground" : "text-foreground/80"}`}>
        {props.label}
      </Text>
    </View>
  );
}

export function BotLookPicker(props: BotLookPickerProps) {
  const look = computed(() => resolveBotLook(props.glyph(), props.color(), props.seedHint()));
  const selected = computed(() => BOT_PRESETS.find(p => p.id === look().presetId));
  const custom = signal(!selected());
  const mood = signal<BotMood>("idle");
  const replay = signal(0);
  const compact = signal(false);
  const name = () => {
    const p = selected() ?? BOT_SHAPES.find(s => s.id === look().shape)!;
    return local(p.zh, p.en);
  };
  const play = (state = mood()) => batch(() => {
    mood.set(state);
    replay.update(value => value + 1);
  });
  const apply = (next: BotLook) => batch(() => {
    props.onChange(next.color, encodeBotGlyph(next));
    play();
  });
  const change = (patch: Partial<BotLook>) => {
    // Let the user see the actual eye style, even after testing a fixed expression.
    if (patch.eyes) mood.set("idle");
    apply({ ...look(), ...patch, presetId: undefined });
  };

  return (
    <View class="gap-4" onLayout={({bounds}) => compact.set(bounds.size.width < 440)}>
      <View style={continuousSurface(16)} class="bg-muted/70 overflow-hidden">
        <Canvas class="absolute inset-0" style={{ pointerEvents: "none" }} draw={(c, {width, height}) => {
          if (!width || !height) return;
          const glow = c.createRadialGradient(61, height * .5, 0, 61, height * .5, width * .67);
          glow.addColorStop(0, look().color + (colorScheme() === "dark" ? "55" : "34"));
          glow.addColorStop(1, look().color + "00");
          c.fillStyle = glow;
          c.fillRect(0, 0, width, height);
        }} />
        <View class={`flex-row items-center py-3 ${compact() ? "px-3 gap-3" : "px-5 gap-5"}`}>
          <View role="button" accessibilityLabel={local("重播动作", "Replay animation")}
            tooltip={hint(local("重播动作", "Replay animation"))} onPress={() => play()}
            style={continuousSurface(18)} class="shrink-0 active:opacity-75">
            <BotAvatar glyph={props.glyph} color={props.color} seedHint={props.seedHint}
              size={compact() ? 68 : 96} mood={mood} replay={replay} animate />
          </View>
          <View class="flex-1 min-w-0 gap-3">
            <View class="flex-row items-center gap-2">
              <Text class="text-[17px] font-semibold text-foreground flex-1 line-clamp-1">{name()}</Text>
              <View role="button" onPress={() => { apply(randomBotLook(look())); custom.set(true); }}
                style={continuousSurface(9)} class="flex-row items-center gap-1.5 px-2.5 h-7 bg-card hover:bg-background active:bg-muted">
                <Icon name="refresh" size={13} />
                <Text class="text-xs font-medium text-foreground">{local("随机生成", "Shuffle")}</Text>
              </View>
            </View>
            <View class="flex-row flex-wrap gap-1">
              {states.map(([id, zh, en]) => (
                <Option label={local(zh, en)} selected={mood() === id} press={() => play(id)} />
              ))}
            </View>
          </View>
        </View>
      </View>

      <View class="flex-row items-center gap-5 border-b border-border/70">
        {[false, true].map(mode => (
          <View role="button" accessibilityState={{ selected: custom() === mode }} onPress={() => custom.set(mode)}
            class={`h-9 justify-center border-b-2 ${custom() === mode ? "border-foreground" : "border-transparent"}`}>
            <Text class={`text-[13px] ${custom() === mode ? "font-semibold text-foreground" : "text-muted-foreground"}`}>
              {mode ? local("自定义", "Customize") : local("预设形象", "Presets")}
            </Text>
          </View>
        ))}
      </View>

      {custom() ? (
        <View class="gap-3">
          <Text class="text-xs font-medium text-muted-foreground">{local("造型", "Shape")}</Text>
          <View class="flex-row flex-wrap gap-2">
            {BOT_SHAPES.map(shape => {
              const on = look().shape === shape.id;
              const label = local(shape.zh, shape.en);
              return (
                <View role="button" accessibilityLabel={label} tooltip={hint(label)}
                  accessibilityState={{ selected: on }} onPress={() => change({ shape: shape.id })}
                  style={continuousSurface(12)}
                  class={`h-12 w-12 items-center justify-center border ${
                    on ? "border-foreground/80 bg-accent" : "border-transparent bg-muted/55 hover:bg-muted"
                  }`}>
                  <BotAvatar color={() => look().color} size={36} animate={false}
                    glyph={() => encodeBotGlyph({ ...look(), shape: shape.id, presetId: undefined })}
                  />
                </View>
              );
            })}
          </View>
          <Text class="text-xs font-medium text-muted-foreground">{local("眼神", "Eyes")}</Text>
          <View class="flex-row flex-wrap gap-1">
            {BOT_EYES.map(eye => (
              <Option label={local(eye.zh, eye.en)} selected={look().eyes === eye.id} press={() => change({eyes: eye.id})} />
            ))}
          </View>
          <Text class="text-xs font-medium text-muted-foreground">{local("配色", "Color")}</Text>
          <View class="flex-row flex-wrap gap-2">
            {BOT_COLORS.map(color => {
              const on = look().color.toLowerCase() === color.hex.toLowerCase();
              const label = local(color.zh, color.en);
              return (
                <View role="button" accessibilityLabel={label} tooltip={hint(label)}
                  accessibilityState={{ selected: on }} onPress={() => change({color: color.hex})}
                  class={`w-8 h-8 items-center justify-center rounded-full border-2 ${
                    on ? "border-foreground" : "border-transparent hover:border-border"
                  }`}>
                  <View class="w-6 h-6 rounded-full" style={{ backgroundColor: color.hex }} />
                </View>
              );
            })}
          </View>
          <View class="flex-row gap-2 items-center pt-1">
            <Text class="text-xs font-medium text-muted-foreground">{local("材质", "Finish")}</Text>
            <Option label={local("缎光", "Satin")} selected={look().finish === "3d"} press={() => change({ finish: "3d" })} />
            <Option label={local("平面", "Flat")} selected={look().finish === "2d"} press={() => change({ finish: "2d" })} />
          </View>
        </View>
      ) : (
        <View class="gap-2.5">
          {[0, 4].map(start => (
            <View class="flex-row gap-2.5">
              {BOT_PRESETS.slice(start, start + 4).map(p => {
                const active = selected()?.id === p.id;
                return (
                  <View role="button" accessibilityLabel={local(p.zh, p.en)} accessibilityState={{ selected: active }}
                    onPress={() => apply(p.look)} style={continuousSurface(14)}
                    class={`flex-1 min-w-0 py-2.5 gap-1.5 items-center border ${
                      active ? "border-foreground/70 bg-accent" : "border-transparent bg-muted/55 hover:bg-muted active:bg-accent"
                    }`}>
                    <BotAvatar glyph={encodeBotGlyph(p.look)} color={p.look.color} size={compact() ? 46 : 64} interactive />
                    <Text class={`text-xs line-clamp-1 ${active ? "text-foreground font-semibold" : "text-foreground/80"}`}>
                      {local(p.zh, p.en)}
                    </Text>
                    {active ? (
                      <View class="absolute right-2 top-2 w-4 h-4 rounded-full bg-primary items-center justify-center">
                        <Icon name="check" size={11} strokeWidth={2} tone="primary-foreground" />
                      </View>
                    ) : null}
                  </View>
                );
              })}
            </View>
          ))}
        </View>
      )}
    </View>
  );
}
