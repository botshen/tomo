import { computed, Scroll, signal, Text, View, windowSize } from "nsh";
import { AlertDialog, Dialog } from "nsh/base";
import { development } from "../api";
import { local, locale, tr, type Locale } from "../i18n";
import type { AgentProfile, CatalogItem, CLIStatus, LocalConfig } from "../types";
import { ToolbarAction, hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { Icon, type IconName } from "../ui/Icon";
import { AgentDirectory } from "./AgentDirectory";
import { createAgentEditor, type AgentFormDialogProps } from "./AgentFormDialog";
import { Avatar } from "./Avatar";
import { GeneralSettings } from "./GeneralSettings";
import { createProviderSettings } from "./ProviderSettings";

type Page = "general" | "agents" | "providers" | "runtimes";
type Edit = { profile: AgentProfile | null; tab: "basic" | "look" };

interface SettingsDialogProps {
  creating: boolean;
  connected: () => boolean;
  agents: () => AgentProfile[];
  catalog: () => CatalogItem[];
  clis: () => CLIStatus[];
  config: () => LocalConfig;
  saving: () => boolean;
  onClose: () => void;
  onSaveConfig: (next: LocalConfig) => Promise<void>;
  onSaveLocale: (language: Locale) => Promise<void>;
  onSaveAgent: AgentFormDialogProps["onSubmit"];
  onDeleteAgent: (id: string) => Promise<void>;
  onDirect: (agent: AgentProfile) => Promise<void>;
  onRefreshCatalog: () => Promise<void>;
  onRefreshRuntimes: () => Promise<void>;
}

const sections: { id: Page; label: () => string; icon: IconName }[] = [
  { id: "general", label: () => tr().general, icon: "appearance" },
  { id: "agents", label: () => tr().agentsNav, icon: "agents" },
  { id: "providers", label: () => tr().providersNav, icon: "globe" },
  { id: "runtimes", label: () => tr().localClisTitle, icon: "terminal" },
];

function Runtimes(props: { clis: () => CLIStatus[]; error: () => boolean }) {
  return (
    <Scroll class="flex-1 px-5 overflow-hidden" contentClass="py-5 gap-2">
      <Text class="text-[13px] text-muted-foreground pb-2">
        {props.clis().length ? tr().cliHint : tr().noCli}
      </Text>
      {props.error() ? <Text class="text-[13px] text-destructive">{tr().refreshError}</Text> : null}
      {props.clis().map(c => (
        <View class="flex-row items-center gap-3 py-3 border-b border-border/60">
          <View class="items-center justify-center w-9 h-9 bg-muted" style={continuousSurface(11)}>
            <Icon name="terminal" size={18} tone="muted" />
          </View>
          <View class="flex-1 min-w-0 gap-1" tooltip={hint(c.path || c.binary)}>
            <Text class="text-[14px] font-medium text-foreground line-clamp-1">{c.label}</Text>
            <Text class="text-xs text-muted-foreground line-clamp-1">{c.path || c.binary}</Text>
          </View>
          <View class="flex-row items-center gap-1.5">
            <View class={`h-1.5 w-1.5 rounded-full ${c.available ? "bg-sky-500" : "bg-muted-foreground/40"}`} />
            <Text class="text-xs text-muted-foreground">{c.available ? tr().cliReady : tr().cliMissing}</Text>
          </View>
        </View>
      ))}
    </Scroll>
  );
}

// Only the selected page renders. Form state belongs to this dialog, so moving
// between pages or resizing it cannot reset edits or remount the conversation.
export function SettingsDialog(props: SettingsDialogProps) {
  const compact = computed(() => windowSize().width < 720);
  const page = signal<Page>(props.creating ? "agents" : "general");
  const edit = signal<Edit | null>(props.creating ? {profile: null, tab: "basic"} : null);
  const query = signal("");
  const languageFailure = signal("");
  const refreshing = signal(false);
  const refreshError = signal(false);
  const directing = signal(false);
  const confirming = signal(false);
  const providers = createProviderSettings({ config: props.config, saving: props.saving, onSave: props.onSaveConfig });
  const agent = createAgentEditor({
    open: () => !!edit(),
    editing: () => edit()?.profile ?? null,
    initialTab: () => edit()?.tab ?? "basic",
    catalog: props.catalog,
    onRefreshCatalog: props.onRefreshCatalog,
    onSubmit: props.onSaveAgent,
    onClose: () => {
      if (!edit()?.profile) query.set("");
      edit.set(null);
      if (props.creating) void dismiss();
    },
  });
  const busy = () => props.saving() || agent.pending() || directing() || confirming();
  const editingAgent = () => page() === "agents" && !!edit();
  const editingProvider = () => page() === "providers" && providers.editing();
  const discard = async () => {
    if (confirming()) return false;
    confirming.set(true);
    try {
      const answer = await AlertDialog.show({
        title: local("放弃未保存的更改？", "Discard unsaved changes?"),
        description: local("已保存的设置会保留。", "Settings already saved will be kept."),
        closeOnEscape: true,
        actions: [
          {id: "keep", label: local("继续编辑", "Keep editing"), role: "cancel"},
          {id: "discard", label: local("放弃更改", "Discard"), role: "destructive"},
        ],
      });
      return answer.action === "discard";
    } finally {
      confirming.set(false);
    }
  };
  const dismiss = async () => {
    if (busy() || ((providers.dirty() || agent.dirty()) && !(await discard()))) return;
    props.onClose();
  };
  const back = async () => {
    if (busy()) return;
    if (editingAgent()) {
      if (!agent.dirty() || await discard()) agent.close();
    } else if (editingProvider()) {
      if (!providers.dirty() || await discard()) providers.cancel();
    } else void dismiss();
  };
  const changeLanguage = async (next: Locale) => {
    if (busy() || (next === locale() && !languageFailure())) return;
    locale.set(next);
    languageFailure.set("");
    try {
      await props.onSaveLocale(next);
    } catch {
      languageFailure.set(tr().localeNotSaved);
    }
  };
  const refresh = async () => {
    if (refreshing()) return;
    refreshing.set(true);
    refreshError.set(false);
    try {
      await props.onRefreshRuntimes();
    } catch {
      refreshError.set(true);
    } finally {
      refreshing.set(false);
    }
  };
  const direct = async (profile: AgentProfile) => {
    if (busy() || (providers.dirty() && !(await discard()))) return;
    directing.set(true);
    try {
      await props.onDirect(profile);
      props.onClose();
    } finally {
      directing.set(false);
    }
  };
  const sectionTitle = () => {
    if (editingAgent()) return agent.title();
    if (editingProvider()) return providers.isEdit() ? tr().editEndpoint : tr().newEndpoint;
    return sections.find(section => section.id === page())!.label();
  };
  const navigation = () => sections.map(section => {
    const active = () => section.id === page();
    const label = () => compact() && section.id === "runtimes" ? local("运行时","Local") : section.label();
    const draft = () => section.id === "providers" ? providers.dirty() : section.id === "agents" && agent.dirty();
    return (
      <View role="button" accessibilityLabel={section.label()} accessibilityState={{ selected: active() }}
        onPress={() => { if (!directing() && !confirming() && !agent.pending()) page.set(section.id); }} style={continuousSurface(10)}
        class={`flex-row items-center h-9 ${compact() ? "flex-1 justify-center gap-1" : "px-3 gap-2.5"} ${
          active() ? "bg-sidebar-accent" : "hover:bg-sidebar-accent/65 active:bg-foreground/10"
        }`}>
        {!compact() ? <Icon name={section.icon} size={16} tone={active() ? "foreground" : "muted"} /> : null}
        <Text class={`text-[13px] line-clamp-1 ${active() ? "font-semibold text-foreground" : "text-foreground/85"}`}>
          {label()}
        </Text>
        {!compact() ? <View class="flex-1" /> : null}
        {draft() ? <View class="w-1.5 h-1.5 rounded-full bg-sky-500" /> : null}
      </View>
    );
  });

  return (
    <Dialog open onCancel={() => void back()} closeOnEscape={!busy()} closeOnBackdropPress={!busy()}
      backdropTestID="dialog-backdrop" backdropClass="bg-black/30" style={{ pointerEvents: "box-none" }}
      class={`flex-1 w-full h-full items-center justify-center ${compact() ? "px-2 pb-3 pt-10" : "p-6"}`}>
      <View testID="global-settings" style={continuousSurface(22)}
        class={`w-[886px] max-w-full h-[628px] max-h-full bg-card border border-border overflow-hidden shadow-xl ${
          compact() ? "" : "flex-row"
        }`}>
        <View class={compact() ? "shrink-0 bg-sidebar border-b border-border px-2 py-2" :
          "shrink-0 w-[190px] bg-sidebar border-r border-border/80 px-3 pb-4"}>
          {!compact() ? (
            <View class="h-[62px] flex-row items-center px-3">
              <Text class="text-[16px] font-semibold text-foreground">{tr().settingsTitle}</Text>
            </View>
          ) : null}
          <View class={compact() ? "flex-row gap-1" : "gap-1"}>{navigation()}</View>
          {!compact() ? (
            <>
              <View class="flex-1" />
              <View class="px-3 gap-1">
                <Text class="text-[13px] font-medium text-foreground">{development ? "Tomo Dev" : "Tomo"}</Text>
                <Text class="text-xs text-muted-foreground">
                  {development ? local("独立开发环境", "Development profile") : local("本机设置", "Local preferences")}
                </Text>
              </View>
            </>
          ) : null}
        </View>

        <View class="flex-1 min-w-0 min-h-0">
          <View class="shrink-0 h-[60px] pl-4 pr-3 gap-2 flex-row items-center border-b border-border/70">
            {editingAgent() || editingProvider() ? (
              <ToolbarAction label={local("返回", "Back")} icon="chevron-left" onPress={() => void back()} />
            ) : null}
            {editingAgent() && !compact() ? (
              <Avatar color={agent.avatarColor} glyph={agent.avatarGlyph} seedHint={agent.name} size={34} animate={false} />
            ) : null}
            <Text class="flex-1 min-w-0 px-1 text-[16px] font-semibold text-foreground line-clamp-1">{sectionTitle()}</Text>
            {editingAgent() ? agent.tabs() : null}
            {page() === "providers" && !editingProvider() ? (
              <View role="button" accessibilityLabel={tr().newEndpoint} onPress={() => { if (!busy()) providers.add(); }}
                style={continuousSurface(10)} class="px-3 h-8 flex-row gap-1.5 items-center bg-primary hover:bg-primary/90 active:bg-primary/80">
                <Icon name="plus" size={14} tone="primary-foreground" strokeWidth={2} />
                <Text class="text-[13px] font-medium text-primary-foreground">{tr().newEndpoint}</Text>
              </View>
            ) : null}
            {page() === "runtimes" && props.connected() ? (
              <ToolbarAction label={tr().refresh} icon="refresh" onPress={() => void refresh()}
                text={refreshing() ? local("检查中…", "Checking…") : tr().refresh} />
            ) : null}
            <ToolbarAction label={local("关闭设置", "Close settings")} icon="close" onPress={() => void dismiss()} />
          </View>
          {page() === "general" ? (
            <GeneralSettings compact={compact} saving={props.saving} onLanguage={changeLanguage} error={languageFailure} />
          ) : page() === "agents" ? (
            editingAgent() ? agent.fields() : (
              <AgentDirectory agents={props.agents} query={query} setQuery={query.set}
                onCreate={() => edit.set({profile: null, tab: "basic"})}
                onEdit={(profile, tab) => edit.set({profile, tab})} onDirect={direct} onDelete={props.onDeleteAgent} />
            )
          ) : page() === "providers" ? (
            editingProvider() ? providers.fields() : providers.list()
          ) : <Runtimes clis={props.clis} error={refreshError} />}
        </View>
      </View>
    </Dialog>
  );
}
