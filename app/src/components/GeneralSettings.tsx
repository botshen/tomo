import { keymap, Scroll, Text, View } from "nsh";
import { word } from "../collabText";
import { local, locale, tr, type Locale } from "../i18n";
import { AppearanceChoices } from "../ui/Appearance";
import { continuousSurface } from "../ui/glass";

export const settingsShortcut = "mod+,";

export function GeneralSettings(props: {
  compact: () => boolean;
  onLanguage: (language: Locale) => void;
  saving: () => boolean;
  error: () => string;
}) {
  const shortcuts = [
    ["mod+k", () => word("quick")],
    ["mod+shift+i", () => word("inbox")],
    ["mod+shift+h", () => local("返回首页", "Go home")],
    [settingsShortcut, () => tr().settingsTitle],
  ] as const;
  return (
    <Scroll class="flex-1 overflow-hidden" contentClass={props.compact() ? "px-4 py-4" : "px-6 py-5"}>
      <View class="gap-3 pb-6 border-b border-border/75">
        <Text class="text-[14px] font-semibold text-foreground">{tr().appearance}</Text>
        <AppearanceChoices compact={props.compact} />
      </View>
      <View class="py-5 gap-2 border-b border-border/75">
        <View class="flex-row items-center gap-2">
          <Text class="flex-1 text-[14px] font-medium text-foreground">{tr().language}</Text>
          <View class="flex-row gap-0.5 p-0.5 bg-muted border border-border/50" style={continuousSurface(11)}>
            {(["zh", "en"] as const).map(language => (
              <View role="button" accessibilityState={{ selected: locale() === language, disabled: props.saving() }}
                style={continuousSurface(9)} onPress={() => props.onLanguage(language)}
                class={`h-[28px] px-3 items-center justify-center ${
                  locale() === language ? "bg-card shadow-sm" : "hover:bg-accent active:bg-foreground/10"
                }`}>
                <Text class={`text-[13px] ${locale() === language ? "text-foreground font-medium" : "text-muted-foreground"}`}>
                  {language === "zh" ? "简体中文" : "English"}
                </Text>
              </View>
            ))}
          </View>
        </View>
        {props.error() ? <Text class="text-xs text-destructive">{props.error()}</Text> : null}
      </View>
      <View class="pt-5 gap-2">
        <View class="flex-row gap-2 items-center">
          <Text class="text-[14px] font-semibold text-foreground">{tr().shortcuts}</Text>
        </View>
        {shortcuts.map(([binding, label]) => (
          <View class="flex-row items-center h-[31px]">
            <Text class="flex-1 text-[13px] text-muted-foreground">{label()}</Text>
            <View class="bg-muted border border-border/60 items-center justify-center px-2 h-6" style={continuousSurface(7)}>
              <Text class="text-xs font-mono text-foreground">{keymap.label(binding)}</Text>
            </View>
          </View>
        ))}
      </View>
    </Scroll>
  );
}
