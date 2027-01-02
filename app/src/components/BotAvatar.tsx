import { Canvas, colorScheme, computed, createAnimatedValue, effect, signal, untracked, View, type MouseEvent } from "nsh";
import { resolveBotLook, type BotLook, type BotMood } from "../botAppearance";
import { drawBot } from "../ui/botArt";
import { botPose, clips } from "../ui/botMotion";
import { motionInWindow } from "../ui/motion";

type Value<T> = T | (() => T);
function read<T>(v: Value<T>): T {
  return typeof v === "function" ? (v as () => T)() : v;
}

export interface BotAvatarProps {
  color?: Value<string | undefined>;
  glyph?: Value<string | undefined>;
  seedHint?: Value<string | undefined>;
  size?: number;
  mood?: Value<BotMood>;
  /** By default play live state transitions. A preview also plays on mount. */
  animate?: boolean;
  /** Follow a pointer in the picker and when addressing a member. */
  interactive?: boolean;
  /** The editor can replay a state without changing the saved appearance. */
  replay?: () => number;
  statusDot?: Value<"online" | "busy" | "error" | "none">;
}

function LiveBot(props: {
  look: () => BotLook;
  mood: () => BotMood;
  replay?: () => number;
  interactive?: boolean;
  size: number;
}) {
  const motion = motionInWindow();
  const clock = createAnimatedValue(0);
  const pointer = props.replay || props.interactive ? createAnimatedValue(0) : undefined;
  let last = 0;
  function follow(x: number) {
    if (!pointer || x === last) return;
    last = x;
    void pointer.timing(x, { duration: 105, easing: "easeOut" });
  }
  const track = (e: MouseEvent) => {
    if (!motion.active()) return;
    const x = Math.round(8 * e.position.x / props.size - 4);
    follow(Math.max(-4, Math.min(4, x)));
  };

  effect(() => {
    const { duration } = clips[props.mood()];
    const { shape } = props.look();
    props.replay?.();
    // A window losing focus interrupts the native animation. No timer or
    // requestAnimationFrame survives a transition or keeps a long wait hot.
    last = 0;
    pointer?.set(0);
    if (!motion.active()) {
      clock.set(duration);
      return;
    }
    clock.set(0);
    const pace = props.replay ? 1 : .9 + (shape.charCodeAt(0) % 7) * .025;
    void clock.timing(duration, { duration: Math.round(duration * pace), easing: "linear", frameRate: props.size < 48 ? 30 : 60 });
    return () => clock.set(duration);
  });
  return (
    <Canvas
      style={{ width: props.size, height: props.size }}
      onMouseMove={pointer ? track : undefined}
      onMouseLeave={pointer ? () => follow(0) : undefined}
      draw={(c, dim) => {
        const pose = botPose(props.mood(), clock);
        if (pointer && props.mood() === "idle") pose.gaze = pointer.add(pose.gaze);
        drawBot(c, Math.min(dim.width, dim.height), props.look(), props.mood(), pose, colorScheme() === "dark");
      }}
    />
  );
}

export function BotAvatar(props: BotAvatarProps) {
  const size = () => props.size ?? 34;
  const mood = computed(() => read(props.mood) ?? "idle");
  const glyph = computed(() => read(props.glyph));
  const color = computed(() => read(props.color));
  const seed = computed(() => read(props.seedHint));
  const look = computed(() => resolveBotLook(glyph(), color(), seed()));
  const dot = computed(() => read(props.statusDot) ?? "none");
  const hovered = signal(false);
  // An already-running conversation may open with eight pending replies.
  // Restore their poses without replaying eight entrances on every mount.
  const initial = untracked(mood);
  const changed = signal(false);
  if (props.mood !== undefined) effect(() => {
    if (mood() !== initial) changed.set(true);
  });
  const live = computed(() => props.animate ?? (mood() === "idle" ? hovered() : changed()));
  return (
    <View style={{ width: size(), height: size() }} class="relative shrink-0"
      onMouseEnter={props.interactive ? () => hovered.set(true) : undefined}
      onMouseLeave={props.interactive ? () => hovered.set(false) : undefined}>
      {live() ? (
        <LiveBot size={size()} mood={mood} look={look} replay={props.replay} interactive={props.interactive} />
      ) : (
        <Canvas style={{ width: size(), height: size() }}
          draw={(c, dim) => drawBot(c, Math.min(dim.width, dim.height), look(), mood(), botPose(mood()), colorScheme() === "dark")} />
      )}
      {dot() !== "none" ? (
        <View class={`absolute -right-0.5 -bottom-0.5 w-2.5 h-2.5 rounded-full border-2 border-background ${
          dot() === "busy" ? "bg-sky-500" : dot() === "online" ? "bg-emerald-500" : "bg-rose-500"
        }`} />
      ) : null}
    </View>
  );
}
