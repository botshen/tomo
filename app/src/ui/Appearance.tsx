import { setColorScheme, signal, Storage, Text, View } from "nsh";
import { development } from "../api";
import { local } from "../i18n";
import { AppearancePreview } from "./Horizon";
import { continuousSurface } from "./glass";
import { Icon } from "./Icon";

const options = ["system", "light", "dark"] as const;
type Scheme = (typeof options)[number];
const key = development ? "dev.tomo.appearance" : "tomo.appearance";
const selected = signal<Scheme>("system");
let changed = false;

export function restoreAppearance() {
  void Storage.getItem(key).then(value => {
    if (changed || (value !== "light" && value !== "dark")) return;
    selected.set(value);
    setColorScheme(value);
  }).catch(() => {});
}

function apply(scheme: Scheme) {
  changed = true;
  selected.set(scheme);
  setColorScheme(scheme);
  void Storage.setItem(key, scheme).catch(() => {});
}

const name = (scheme: Scheme) => scheme === "system" ? local("跟随系统", "System")
  : scheme === "light" ? local("浅色", "Light") : local("深色", "Dark");

export function AppearanceChoices(props: { compact: () => boolean }) {
  return (
    <View class="flex-row gap-3">
      {options.map(option => (
        <View role="button" accessibilityLabel={name(option)}
          accessibilityState={{ selected: selected() === option }}
          onPress={() => apply(option)} class="flex-1 min-w-0 gap-2 active:opacity-80">
          <View style={{ ...continuousSurface(14), height: props.compact() ? 70 : 106, borderWidth: 2 }}
            class={`overflow-hidden p-0.5 ${selected() === option ? "border-primary" : "border-transparent hover:border-border"}`}>
            <View style={continuousSurface(10)} class="flex-1 overflow-hidden border border-border/80">
              <AppearancePreview scheme={option} />
            </View>
          </View>
          <View class="flex-row gap-1 items-center justify-center">
            {selected() === option ? <Icon name="check" size={14} tone="foreground" strokeWidth={2} /> : null}
            <Text class={`text-[13px] ${selected() === option ? "font-medium text-foreground" : "text-muted-foreground"}`}>
              {name(option)}
            </Text>
          </View>
        </View>
      ))}
    </View>
  );
}
