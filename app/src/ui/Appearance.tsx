import { setColorScheme, signal, Storage, Text, View } from "nsh";
import { Menu, MenuItem } from "nsh/base";
import { development } from "../api";
import { local } from "../i18n";
import { hint } from "./Actions";
import { continuousSurface, floatingGlass, isDarkAppearance } from "./glass";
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

export function AppearanceMenu() {
  return (
    <Menu align="end" offset={6} popupClass="w-[156px] p-1.5"
      popupStyle={floatingGlass(14, isDarkAppearance())}
      trigger={
        <View role="button" accessibilityLabel={local("外观", "Appearance")}
          tooltip={hint(local("外观", "Appearance") + " · " + name(selected()))}
          class="w-8 h-8 rounded-lg items-center justify-center hover:bg-sidebar-accent active:bg-foreground/10">
          <Icon name="appearance" size={16} />
        </View>
      }>
      {options.map(option => (
        <MenuItem accessibilityLabel={name(option)} onSelect={() => apply(option)} style={continuousSurface(8)}
          class="flex-row items-center h-8 px-2.5 hover:bg-muted focus:bg-muted active:bg-accent">
          <Text class="flex-1 text-[13px] text-foreground">{name(option)}</Text>
          {selected() === option ? <Icon name="check" size={14} tone="foreground" /> : null}
        </MenuItem>
      ))}
    </Menu>
  );
}
