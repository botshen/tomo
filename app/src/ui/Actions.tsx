import { Text, View } from "nsh";
import { Menu, MenuItem, MenuSeparator, Tooltip } from "nsh/base";
import { Icon, type IconName } from "./Icon";
import { continuousSurface, floatingGlass, isDarkAppearance } from "./glass";

// A getter keeps a live tooltip mounted as its contents change.
export function hint(label: string | (() => string)) {
  return (
    <Tooltip delay={480} offset={6} class="px-2.5 py-1.5 bg-foreground rounded-lg shadow-sm max-w-[360px]">
      <Text class="text-xs text-background">{typeof label === "function" ? label() : label}</Text>
    </Tooltip>
  );
}

interface Action {
  label: string;
  icon: IconName;
  run: () => void;
  destructive?: boolean;
}

export function ActionMenu(props: { label: string; items: Action[]; active?: boolean }) {
  return (
    <Menu
      align="end"
      offset={5}
      popupStyle={floatingGlass(14, isDarkAppearance(), "menu")}
      popupClass="min-w-[166px] p-1.5"
      trigger={
        <View
          role="button"
          tooltip={hint(props.label)}
          accessibilityLabel={props.label}
          style={continuousSurface(8)}
          class={`shrink-0 w-8 h-8 items-center justify-center hover:bg-foreground/5 active:bg-foreground/10 ${props.active ? "bg-accent" : ""}`}
        >
          <Icon name="more" size={17} tone={props.active ? "foreground" : "muted"} />
        </View>
      }
    >
      {props.items.map((item) => (
        <>
          {item.destructive ? <MenuSeparator class="h-px bg-foreground/10 mx-1 my-1" /> : null}
          <MenuItem
            accessibilityLabel={item.label}
            destructive={item.destructive}
            onSelect={item.run}
            style={continuousSurface(9)}
            class="h-8 px-2.5 flex-row items-center gap-2.5 hover:bg-foreground/5 focus:bg-foreground/10 active:bg-foreground/10"
          >
            <Icon name={item.icon} size={15} tone={item.destructive ? "destructive" : "muted"} />
            <Text class={`text-[13px] ${item.destructive ? "text-destructive" : "text-foreground"}`}>
              {item.label}
            </Text>
          </MenuItem>
        </>
      ))}
    </Menu>
  );
}

// Keep single, labelled controls accessible when only the icon fits.
export function ToolbarAction(props: {
  label: string;
  icon: IconName;
  text?: string;
  onPress: () => void;
  active?: boolean;
  busy?: boolean;
}) {
  return (
    <View
      role="button"
      tooltip={props.text ? undefined : hint(props.label)}
      accessibilityLabel={props.label}
      onPress={props.onPress}
      style={continuousSurface(9)}
      class={`shrink-0 h-8 flex-row items-center justify-center gap-1.5 ${props.text ? "px-2.5" : "w-8"} ${
        props.active ? "bg-accent" : "hover:bg-muted active:bg-accent"
      }`}
    >
      <Icon name={props.icon} size={16} tone={() => (props.active ? "foreground" : "muted")} />
      {props.text ? <Text class="text-[13px] font-medium text-foreground">{props.text}</Text> : null}
      {props.busy ? <View class="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full bg-sky-500" /> : null}
    </View>
  );
}
