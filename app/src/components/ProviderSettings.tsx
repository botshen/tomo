import { Scroll, signal, Text, View } from "nsh";
import { AlertDialog, Input } from "nsh/base";
import { probeProviderModels } from "../api";
import { local, tr } from "../i18n";
import type { LocalConfig, OpenAIEndpoint } from "../types";
import { hint, ToolbarAction } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";

const defaultBase = "https://api.openai.com/v1";
const address = (value: string) => value.trim().replace(/\/+$/, "");
const empty = (): OpenAIEndpoint => ({ id: "", name: "", base_url: defaultBase, api_key: "", models: [] });
type Harness = NonNullable<OpenAIEndpoint["harness"]>;
const harnessOptions: { id: Harness; zh: string; en: string }[] = [
  { id: "", zh: "自动 · 工作区用 Pi", en: "Auto · Pi in workspaces" },
  { id: "pi", zh: "始终用 Pi", en: "Always Pi" },
  { id: "chat", zh: "仅内置", en: "Built-in only" },
];

interface ProviderProps {
  config: () => LocalConfig;
  saving: () => boolean;
  onSave: (config: LocalConfig) => Promise<void>;
}

// Keep the draft outside the selected pane. Switching to another category
// should not discard a partially configured provider or re-run its probe.
export function createProviderSettings(props: ProviderProps) {
  const source = signal<OpenAIEndpoint | null>(null);
  const name = signal("");
  const baseUrl = signal(defaultBase);
  const apiKey = signal("");
  const modelsText = signal("");
  const harness = signal<Harness>("");
  const probing = signal(false);
  const notice = signal("");
  const failure = signal("");
  const providers = () => props.config().openai_endpoints ?? [];
  const isEdit = () => !!source()?.id;
  const sameAddress = () => isEdit() && address(source()!.base_url) === address(baseUrl());
  // The saved key never becomes the value of a text field or follows a URL edit.
  const key = () => apiKey().trim() || (sameAddress() ? source()?.api_key || "" : "");
  const ready = () => !!address(baseUrl()) && !!key() && !props.saving() && !probing();
  const dirty = () => {
    const ep = source();
    return !!ep && (name() !== ep.name || baseUrl() !== ep.base_url || !!apiKey() ||
      modelsText() !== (ep.models ?? []).join(", ") || harness() !== (ep.harness ?? ""));
  };
  let probe = 0;
  const clear = () => {
    ++probe;
    probing.set(false);
    notice.set("");
    failure.set("");
  };
  const reset = (ep: OpenAIEndpoint | null = null) => {
    clear();
    source.set(ep);
    name.set(ep?.name ?? "");
    baseUrl.set(ep?.base_url ?? defaultBase);
    apiKey.set("");
    modelsText.set((ep?.models ?? []).join(", "));
    harness.set(ep?.harness ?? "");
  };

  const handleProbe = async () => {
    const url = address(baseUrl());
    if (!url || probing() || props.saving()) return;
    clear();
    const id = probe;
    probing.set(true);
    try {
      const list = await probeProviderModels(url, key());
      if (probe !== id) return;
      const models = [...new Set(list.map(s => s.trim()).filter(Boolean))];
      if (models.length) modelsText.set(models.join(", "));
      notice.set(tr().modelsFound(models.length));
    } catch {
      if (probe === id) failure.set(tr().probeFailed);
    } finally {
      if (probe === id) probing.set(false);
    }
  };

  const save = async (endpoints: OpenAIEndpoint[]) => {
    if (props.saving()) return;
    clear();
    try {
      await props.onSave({ ...props.config(), openai_endpoints: endpoints });
      reset();
      notice.set(tr().savedHint);
    } catch {
      failure.set(tr().configFailed);
    }
  };

  const submit = () => {
    if (!ready()) return;
    const models = [...new Set(modelsText().split(/[,，\n]/).map(s => s.trim()).filter(Boolean))];
    const ep: OpenAIEndpoint = {
      id: source()?.id || `ep_${Date.now()}`,
      name: name().trim() || "OpenAI API",
      base_url: address(baseUrl()),
      api_key: key(),
      models: models.length ? models : ["gpt-4o-mini"],
      ...(harness() ? { harness: harness() } : {}),
    };
    void save(isEdit() ? providers().map(p => p.id === ep.id ? ep : p) : [...providers(), ep]);
  };

  const remove = async (ep: OpenAIEndpoint) => {
    if (props.saving()) return;
    const result = await AlertDialog.show({
      title: tr().removeEndpoint(ep.name),
      description: tr().removeEndpointHint,
      closeOnEscape: true,
      actions: [
        { id: "cancel", label: tr().cancel, role: "cancel" },
        { id: "remove", label: tr().deleteBtn, role: "destructive" },
      ],
    });
    if (result.action === "remove") await save(providers().filter(item => item.id !== ep.id));
  };

  const feedback = () => failure() || notice() ? (
    <Text class={`text-[13px] line-clamp-3 ${failure() ? "text-destructive" : "text-muted-foreground"}`}>
      {failure() || notice()}
    </Text>
  ) : null;
  const list = () => (
    <Scroll class="flex-1 overflow-hidden px-5" contentClass="py-5 gap-4">
      <Text class="text-[13px] text-muted-foreground">{tr().providerEmpty}</Text>
      {feedback()}
      {!providers().length ? (
        <View class="items-center justify-center gap-3 py-14">
          <View style={continuousSurface(16)} class="w-12 h-12 bg-muted items-center justify-center">
            <Icon name="globe" size={24} tone="muted" />
          </View>
          <Text class="text-sm font-medium text-foreground">{local("尚未添加模型来源", "No providers yet")}</Text>
          <Text class="text-[13px] text-muted-foreground text-center">
            {local("添加后，所有智能体都可以选择这里的模型。", "Every agent can use the models you add here.")}
          </Text>
        </View>
      ) : null}
      <Each of={providers()} key={ep => ep.id}>
        {ep => (
          <View class="flex-row gap-2 items-center pb-4 border-b border-border/60">
            <View role="button" accessibilityLabel={tr().editBtn + " " + ep().name}
              onPress={() => { if (!props.saving()) reset(ep()); }}
              class="flex-1 min-w-0 flex-row items-center gap-3 active:opacity-60">
              <View style={continuousSurface(12)} class="w-10 h-10 items-center justify-center bg-muted">
                <Icon name="globe" size={20} tone="muted" />
              </View>
              <View class="flex-1 min-w-0 gap-1">
                <Text class="text-[14px] font-semibold text-foreground line-clamp-1">{ep().name}</Text>
                <Text class="text-xs text-muted-foreground line-clamp-1">{ep().base_url}</Text>
                <Text class="text-xs text-foreground/85 line-clamp-1">{(ep().models ?? []).join("  ·  ")}</Text>
              </View>
              <Icon name="chevron-right" size={14} tone="muted" />
            </View>
            <View role="button" accessibilityLabel={tr().deleteBtn + " " + ep().name}
              tooltip={hint(tr().deleteBtn + " " + ep().name)} onPress={() => void remove(ep())}
              style={continuousSurface(9)} class="w-8 h-8 items-center justify-center hover:bg-destructive/10 active:bg-destructive/15">
              <Icon name="trash" size={15} tone="muted" />
            </View>
          </View>
        )}
      </Each>
    </Scroll>
  );

  const fields = () => (
    <View class="flex-1 min-h-0">
      <Scroll class="flex-1 overflow-hidden px-5" contentClass="py-5 gap-4">
        <View class="gap-1.5">
          <Text class="text-[13px] font-medium text-foreground">{tr().endpointCaption}</Text>
          <View style={continuousSurface(10)} class="bg-background px-3 h-9 justify-center border border-border">
            <Input value={name()} accessibilityLabel={tr().endpointName} autoFocus placeholder={tr().endpointName}
              onChange={({value}) => name.set(value)} class="text-[13px] text-foreground" />
          </View>
        </View>
        <View class="gap-1.5">
          <Text class="text-[13px] font-medium text-foreground">Base URL</Text>
          <View style={continuousSurface(10)} class="bg-background px-3 h-9 justify-center border border-border">
            <Input value={baseUrl()} accessibilityLabel={tr().endpointUrl} placeholder={tr().endpointUrl}
              onChange={({value}) => { baseUrl.set(value); clear(); }} class="text-[13px] text-foreground" />
          </View>
        </View>
        <View class="gap-1.5">
          <Text class="text-[13px] font-medium text-foreground">{tr().endpointKey}</Text>
          <View style={continuousSurface(10)} class="bg-background px-3 h-9 justify-center border border-border">
            <Input value={apiKey()} masked accessibilityLabel={tr().endpointKey}
              placeholder={sameAddress() ? tr().keepKey : isEdit() ? tr().replaceKey : tr().endpointKey}
              onChange={({value}) => { apiKey.set(value); clear(); }} class="text-[13px] text-foreground" />
          </View>
        </View>
        <View class="gap-1.5">
          <View class="flex-row items-center justify-between">
            <Text class="text-[13px] font-medium text-foreground">{tr().modelsCaption}</Text>
            <ToolbarAction icon="refresh" label={tr().probeModels} text={probing() ? tr().probing : tr().probeModels}
              onPress={() => void handleProbe()} />
          </View>
          <View style={continuousSurface(10)} class="bg-background px-3 py-2 border border-border">
            <Input value={modelsText()} accessibilityLabel={tr().endpointModels} placeholder={tr().endpointModels}
              multiline onChange={({value}) => { modelsText.set(value); clear(); }}
              class="text-[13px] text-foreground min-h-[68px] max-h-[118px]" />
          </View>
        </View>
        <View class="gap-1.5">
          <Text class="text-[13px] font-medium text-foreground">{local("编码引擎", "Coding harness")}</Text>
          <View class="flex-row flex-wrap gap-1.5">
            <Each of={harnessOptions} key={opt => opt.id || "auto"}>
              {opt => (
                <View role="button" accessibilityLabel={local(opt().zh, opt().en)}
                  accessibilityState={{ selected: harness() === opt().id }}
                  onPress={() => harness.set(opt().id)} style={continuousSurface(9)}
                  class={`px-3 h-8 justify-center border ${harness() === opt().id
                    ? "bg-foreground/8 border-foreground/25" : "border-border hover:bg-muted active:bg-accent"}`}>
                  <Text class={`text-[13px] ${harness() === opt().id ? "font-medium text-foreground" : "text-muted-foreground"}`}>
                    {local(opt().zh, opt().en)}
                  </Text>
                </View>
              )}
            </Each>
          </View>
          <Text class="text-xs text-muted-foreground leading-5">
            {harness() === "chat"
              ? local("始终走 Tomo 内置对话循环，适合纯聊天或受限环境。", "Always use Tomo's built-in chat loop, for plain chat or locked-down machines.")
              : local("绑定工作区时交给本机 Pi 编码引擎（改文件、跑命令、上下文压缩与缓存）。真实密钥只留在 Tomo，Pi 只拿到单轮临时令牌；未安装 Pi 时自动使用内置引擎。",
                "Workspace turns run in the local Pi coding harness (edits, commands, compaction, caching). The real key stays in Tomo; Pi only gets a single-turn token. Falls back to built-in when Pi is not installed.")}
          </Text>
        </View>
        {feedback()}
      </Scroll>
      <View class="shrink-0 px-5 py-3.5 flex-row items-center justify-end gap-2 border-t border-border/70">
        <View role="button" onPress={() => { if (!props.saving()) reset(); }} style={continuousSurface(9)}
          class="px-3.5 h-8 justify-center hover:bg-muted active:bg-accent">
          <Text class="text-[13px] font-medium text-foreground">{tr().cancel}</Text>
        </View>
        <View role="button" accessibilityState={{ disabled: !ready() }} onPress={submit} style={continuousSurface(9)}
          class={`px-3.5 h-8 justify-center ${ready() ? "bg-primary active:bg-primary/85" : "bg-muted"}`}>
          <Text class={`text-[13px] font-medium ${ready() ? "text-primary-foreground" : "text-muted-foreground"}`}>
            {props.saving() ? "…" : tr().addEndpoint}
          </Text>
        </View>
      </View>
    </View>
  );
  return { list, fields, dirty, editing: () => !!source(), isEdit, add: () => reset(empty()), cancel: () => reset() };
}
