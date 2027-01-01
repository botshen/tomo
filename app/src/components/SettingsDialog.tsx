import { Scroll, signal, Text, View } from "nsh";
import { AlertDialog, Dialog, Input } from "nsh/base";
import { Icon } from "../ui/Icon";
import { ToolbarAction, hint } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { probeProviderModels } from "../api";
import { tr } from "../i18n";
import type { CLIStatus, LocalConfig, OpenAIEndpoint } from "../types";

interface SettingsDialogProps {
  open: () => boolean;
  clis: () => CLIStatus[];
  config: () => LocalConfig;
  onClose: () => void;
  onSaveConfig: (next: LocalConfig) => Promise<void>;
}

const defaultBase = "https://api.openai.com/v1";

export function SettingsDialog(props: SettingsDialogProps) {
  const adding = signal(false);
  const name = signal("");
  const baseUrl = signal(defaultBase);
  const apiKey = signal("");
  const modelsText = signal("");
  const probing = signal(false);
  const saving = signal(false);
  const notice = signal("");
  const failure = signal("");
  const ready = () => !!baseUrl().trim() && !!apiKey().trim() && !saving() && !probing();
  let probe = 0;

  const reset = () => {
    ++probe;
    probing.set(false);
    adding.set(false);
    name.set("");
    baseUrl.set(defaultBase);
    apiKey.set("");
    modelsText.set("");
    notice.set("");
    failure.set("");
  };
  const close = () => {
    if (saving()) return;
    reset();
    props.onClose();
  };
  const handleProbe = async () => {
    const url = baseUrl().trim();
    if (!url || probing() || saving()) return;
    const id = ++probe;
    const key = apiKey().trim();
    const original = modelsText();
    probing.set(true);
    notice.set("");
    failure.set("");
    try {
      const list = await probeProviderModels(url, key);
      if (probe !== id || url !== baseUrl().trim() || key !== apiKey().trim() || modelsText() !== original)
        return;
      const models = [...new Set(list.map((s) => s.trim()).filter(Boolean))];
      if (models.length) modelsText.set(models.join(", "));
      notice.set(tr().modelsFound(models.length));
    } catch {
      if (probe === id && url === baseUrl().trim() && key === apiKey().trim()) failure.set(tr().probeFailed);
    } finally {
      if (probe === id) probing.set(false);
    }
  };

  const save = async (endpoints: OpenAIEndpoint[]) => {
    if (saving()) return;
    saving.set(true);
    failure.set("");
    notice.set("");
    try {
      await props.onSaveConfig({ ...props.config(), openai_endpoints: endpoints });
      reset();
      notice.set(tr().savedHint);
    } catch {
      failure.set(tr().configFailed);
    } finally {
      saving.set(false);
    }
  };

  const addEndpoint = () => {
    if (!ready()) return;
    const models = [
      ...new Set(
        modelsText()
          .split(/[,，\n]/)
          .map((s) => s.trim())
          .filter(Boolean),
      ),
    ];
    const ep: OpenAIEndpoint = {
      id: `ep_${Date.now()}`,
      name: name().trim() || "OpenAI API",
      base_url: baseUrl().trim(),
      api_key: apiKey().trim(),
      models: models.length ? models : ["gpt-4o-mini"],
    };
    void save([...(props.config().openai_endpoints ?? []), ep]);
  };

  const removeEndpoint = async (ep: OpenAIEndpoint) => {
    if (saving()) return;
    const result = await AlertDialog.show({
      title: tr().removeEndpoint(ep.name),
      description: tr().removeEndpointHint,
      closeOnEscape: true,
      actions: [
        { id: "cancel", label: tr().cancel, role: "cancel" },
        { id: "remove", label: tr().deleteBtn, role: "destructive" },
      ],
    });
    if (result.action === "remove") {
      await save((props.config().openai_endpoints ?? []).filter((item) => item.id !== ep.id));
    }
  };

  return (
    <Dialog
      open={props.open()}
      onCancel={close}
      closeOnBackdropPress={!saving()}
      closeOnEscape={!saving()}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View
        style={{
          ...continuousSurface(20),
          height: adding()
            ? 498
            : Math.min(
                600,
                220 +
                  Math.max(1, props.clis().length) * 53 +
                  Math.max(1, props.config().openai_endpoints?.length || 0) * 56,
              ),
        }}
        class="w-[580px] max-w-full max-h-full bg-card border border-border overflow-hidden shadow-xl"
      >
        <View class="shrink-0 flex-row items-center justify-between h-[52px] pl-5 pr-3 border-b border-border/70">
          <Text class="flex-1 text-[15px] font-semibold text-foreground line-clamp-1">
            {adding() ? tr().newEndpoint : tr().settingsTitle}
          </Text>
          <ToolbarAction label={tr().done} icon="close" onPress={close} />
        </View>
        {adding() ? (
          <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-3.5 py-4">
            <Text class="text-xs text-muted-foreground">{tr().providerEmpty}</Text>
            <View class="gap-1.5">
              <Text class="text-[13px] font-medium text-foreground">{tr().endpointCaption}</Text>
              <View
                style={continuousSurface(10)}
                class="bg-background px-3 h-9 justify-center border border-border"
              >
                <Input
                  value={name()}
                  accessibilityLabel={tr().endpointName}
                  autoFocus
                  placeholder={tr().endpointName}
                  onChange={({ value }) => name.set(value)}
                  class="text-[13px] text-foreground"
                />
              </View>
            </View>
            <View class="gap-1.5">
              <Text class="text-[13px] font-medium text-foreground">Base URL</Text>
              <View
                style={continuousSurface(10)}
                class="bg-background px-3 h-9 justify-center border border-border"
              >
                <Input
                  value={baseUrl()}
                  placeholder={tr().endpointUrl}
                  onChange={({ value }) => {
                    baseUrl.set(value);
                    notice.set("");
                  }}
                  class="text-[13px] text-foreground"
                />
              </View>
            </View>
            <View class="gap-1.5">
              <Text class="text-[13px] font-medium text-foreground">{tr().endpointKey}</Text>
              <View
                style={continuousSurface(10)}
                class="bg-background px-3 h-9 justify-center border border-border"
              >
                <Input
                  value={apiKey()}
                  accessibilityLabel={tr().endpointKey}
                  masked
                  placeholder={tr().endpointKey}
                  onChange={({ value }) => {
                    apiKey.set(value);
                    notice.set("");
                  }}
                  class="text-[13px] text-foreground"
                />
              </View>
            </View>
            <View class="gap-1.5">
              <Text class="text-[13px] font-medium text-foreground">{tr().modelsCaption}</Text>
              <View class="flex-row items-center gap-2">
                <View
                  style={continuousSurface(10)}
                  class="flex-1 bg-background px-3 h-9 justify-center border border-border"
                >
                  <Input
                    value={modelsText()}
                    placeholder={tr().endpointModels}
                    onChange={({ value }) => {
                      modelsText.set(value);
                      notice.set("");
                    }}
                    class="text-[13px] text-foreground"
                  />
                </View>
                <ToolbarAction
                  icon="refresh"
                  label={tr().probeModels}
                  text={probing() ? tr().probing : tr().probeModels}
                  onPress={() => void handleProbe()}
                />
              </View>
            </View>
          </Scroll>
        ) : (
          <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-5 py-4">
            <View class="gap-2">
              <View class="flex-row items-center gap-2">
                <Icon name="terminal" size={16} tone="muted" />
                <Text class="text-sm font-semibold text-foreground">{tr().localClisTitle}</Text>
              </View>
              <Text class="text-xs text-muted-foreground">
                {props.clis().length ? tr().cliHint : tr().noCli}
              </Text>
              {props.clis().map((c) => (
                <View class="flex-row items-center gap-2 h-[46px] border-b border-border/60">
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-[13px] font-medium text-foreground">{c.label}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">{c.path || c.binary}</Text>
                  </View>
                  <View
                    class={`h-1.5 w-1.5 rounded-full ${c.available ? "bg-emerald-500" : "bg-muted-foreground/45"}`}
                  />
                  <Text class="text-xs text-muted-foreground">
                    {c.available ? tr().cliReady : tr().cliMissing}
                  </Text>
                </View>
              ))}
            </View>
            <View class="gap-2">
              <View class="flex-row items-center gap-2">
                <Icon name="globe" size={16} tone="muted" />
                <Text class="flex-1 text-sm font-semibold text-foreground">{tr().openaiTitle}</Text>
                <View
                  role="button"
                  accessibilityLabel={tr().newEndpoint}
                  style={continuousSurface(9)}
                  class="h-8 px-2.5 flex-row gap-1.5 items-center bg-primary active:bg-primary/80"
                  onPress={() => {
                    if (!saving()) {
                      reset();
                      adding.set(true);
                    }
                  }}
                >
                  <Icon name="plus" size={14} tone="primary-foreground" />
                  <Text class="text-[13px] font-medium text-primary-foreground">{tr().newEndpoint}</Text>
                </View>
              </View>
              <Text class="text-xs text-muted-foreground">{tr().providerEmpty}</Text>
              {(props.config().openai_endpoints ?? []).map((ep) => (
                <View class="flex-row items-center gap-2 h-[50px] border-b border-border/60">
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-[13px] font-medium text-foreground line-clamp-1">{ep.name}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {ep.base_url} · {(ep.models || []).join(", ")}
                    </Text>
                  </View>
                  <View
                    role="button"
                    accessibilityLabel={tr().deleteBtn + " " + ep.name}
                    tooltip={hint(tr().deleteBtn + " " + ep.name)}
                    style={continuousSurface(9)}
                    class="w-8 h-8 items-center justify-center hover:bg-destructive/10 active:bg-destructive/15"
                    onPress={() => void removeEndpoint(ep)}
                  >
                    <Icon name="trash" size={15} tone="muted" />
                  </View>
                </View>
              ))}
            </View>
          </Scroll>
        )}
        {adding() || failure() || notice() ? (
          <View class="shrink-0 px-5 py-3.5 flex-row items-center gap-2 border-t border-border/70">
            <Text
              class={`flex-1 text-xs line-clamp-3 ${failure() ? "text-destructive" : "text-muted-foreground"}`}
            >
              {failure() || notice()}
            </Text>
            {adding() ? (
              <>
                <View
                  role="button"
                  onPress={() => {
                    if (!saving()) reset();
                  }}
                  style={continuousSurface(9)}
                  class="px-3.5 h-8 justify-center hover:bg-muted active:bg-accent"
                >
                  <Text class="text-[13px] font-medium text-foreground">{tr().cancel}</Text>
                </View>
                <View
                  role="button"
                  accessibilityState={{ disabled: !ready() }}
                  onPress={addEndpoint}
                  style={continuousSurface(9)}
                  class={`px-3.5 h-8 justify-center ${ready() ? "bg-primary active:bg-primary/85" : "bg-muted"}`}
                >
                  <Text
                    class={`text-[13px] font-medium ${ready() ? "text-primary-foreground" : "text-muted-foreground"}`}
                  >
                    {saving() ? "…" : tr().addEndpoint}
                  </Text>
                </View>
              </>
            ) : null}
          </View>
        ) : null}
      </View>
    </Dialog>
  );
}
