import { dangerMode } from "../api";
import { keymap, signal, Scroll, Text, View } from "nsh";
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
  const enabled = signal<boolean | undefined>(undefined);
  const saving = signal(false);
  const failure = signal("");
  const changeAccess = async (next?: boolean) => {
    if (saving()) return;
    saving.set(true);
    failure.set("");
    try {
      enabled.set(await dangerMode(next));
    } catch (err) {
      failure.set(String(err).includes("currently processing")
        ? local("请在所有任务结束后切换。", "Wait for all tasks to finish before switching.")
        : local("无法读取或保存权限设置，请重试。", "Could not load or save access settings. Try again."));
    } finally {
      saving.set(false);
    }
  };
  void changeAccess();
  const action = () => enabled() === undefined ? word("retry")
    : enabled() ? local("关闭危险模式", "Disable danger mode") : local("开启危险模式", "Enable danger mode");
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
      <View class="py-5 gap-2 border-b border-border/75">
        <View class="flex-row items-center gap-2">
          <Text class="flex-1 text-[14px] font-semibold text-foreground">
            {local("危险模式", "Danger mode")}{enabled() === undefined ? "" : enabled() ? local(" · 已开启", " · On") : local(" · 已关闭", " · Off")}
          </Text>
          <View role="button" accessibilityLabel={action()} accessibilityState={{ disabled: saving() }}
            onPress={() => void changeAccess(enabled() === undefined ? undefined : !enabled())}
            style={continuousSurface(9)} class="px-3 h-8 justify-center bg-muted hover:bg-accent">
            <Text class="text-[13px] font-medium text-foreground">{saving() ? "…" : action()}</Text>
          </View>
        </View>
        <Text class="text-xs text-destructive">
          {local("所有项目的 AI 和受邀协作者都能以你的账号执行命令、联网、读写项目外的文件。开启后覆盖项目权限和 Codex 沙箱，关闭后恢复原设置。",
            "All agents and delegates can run commands, use the network and edit files outside projects as you. Overrides project permissions and Codex sandboxes until turned off.")}
        </Text>
        {failure() ? <Text class="text-xs text-destructive">{failure()}</Text> : null}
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
