import { Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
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

export function SettingsDialog(props: SettingsDialogProps) {
  const name = signal("");
  const baseUrl = signal("https://api.openai.com/v1");
  const apiKey = signal("");
  const modelsText = signal("");
  const probing = signal(false);
  const notice = signal("");

  const handleProbe = async () => {
    const url = baseUrl().trim();
    if (!url || probing()) return;
    probing.set(true);
    notice.set("");
    try {
      const list = await probeProviderModels(url, apiKey().trim());
      if (list.length > 0) {
        modelsText.set(list.slice(0, 12).join(", "));
        notice.set(`已探测到 ${list.length} 个模型`);
      } else {
        notice.set("连接成功，但未返回模型列表，请手动填写");
      }
    } catch (err) {
      notice.set(`探测失败: ${String(err)}`);
    } finally {
      probing.set(false);
    }
  };

  const addEndpoint = async () => {
    const url = baseUrl().trim();
    const key = apiKey().trim();
    if (!url || !key) return;
    const models = modelsText()
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    const ep: OpenAIEndpoint = {
      id: `ep_${Date.now()}`,
      name: name().trim() || "OpenAI API",
      base_url: url,
      api_key: key,
      models: models.length > 0 ? models : ["gpt-4o-mini"],
    };
    const next: LocalConfig = {
      ...props.config(),
      openai_endpoints: [...(props.config().openai_endpoints ?? []), ep],
    };
    await props.onSaveConfig(next);
    name.set("");
    apiKey.set("");
    modelsText.set("");
    notice.set(tr().savedHint);
  };

  const removeEndpoint = async (id: string) => {
    const next: LocalConfig = {
      ...props.config(),
      openai_endpoints: (props.config().openai_endpoints ?? []).filter((e) => e.id !== id),
    };
    await props.onSaveConfig(next);
    notice.set(tr().savedHint);
  };

  return (
    <Dialog
      open={props.open()}
      onCancel={props.onClose}
      backdropClass="bg-black/35"
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View class="w-[620px] max-w-full h-[580px] max-h-full bg-background rounded-2xl border border-border overflow-hidden flex-col shadow-xl">
        <View class="shrink-0 flex-row items-center justify-between px-5 pt-4 pb-3 border-b border-border/70">
          <Text class="text-base font-semibold text-foreground">{tr().settingsTitle}</Text>
          <View
            role="button"
            onPress={props.onClose}
            class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">✕</Text>
          </View>
        </View>

        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-5 py-4">
          {/* Detected local CLIs */}
          <View class="gap-2">
            <Text class="text-xs font-semibold text-foreground">{tr().localClisTitle}</Text>
            <View class="gap-2">
              {props.clis().map((c) => (
                <View class="flex-row items-center justify-between px-3 py-2.5 rounded-xl bg-muted/55 border border-border/70">
                  <View class="flex-1 gap-0.5">
                    <Text class="text-sm font-medium text-foreground">{c.label}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">
                      {c.path || c.binary}
                    </Text>
                  </View>
                  <View
                    class={`px-2 py-0.5 rounded-full ${
                      c.available ? "bg-emerald-500/15" : "bg-muted"
                    }`}
                  >
                    <Text
                      class={`text-xs font-medium ${
                        c.available ? "text-emerald-600" : "text-muted-foreground"
                      }`}
                    >
                      {c.available ? tr().cliReady : tr().cliMissing}
                    </Text>
                  </View>
                </View>
              ))}
            </View>
          </View>

          {/* Custom OpenAI-compatible APIs */}
          <View class="gap-2.5">
            <Text class="text-xs font-semibold text-foreground">{tr().openaiTitle}</Text>

            {(props.config().openai_endpoints ?? []).length === 0 ? (
              <Text class="text-xs text-muted-foreground">{tr().noEndpoints}</Text>
            ) : (
              <View class="gap-2">
                {(props.config().openai_endpoints ?? []).map((ep) => (
                  <View class="flex-row items-center justify-between px-3 py-2.5 rounded-xl bg-accent/60 border border-primary/25">
                    <View class="flex-1 gap-0.5">
                      <Text class="text-sm font-medium text-foreground">{ep.name}</Text>
                      <Text class="text-xs text-muted-foreground line-clamp-1">
                        {ep.base_url} · {ep.models.join(", ")}
                      </Text>
                    </View>
                    <View
                      role="button"
                      onPress={() => void removeEndpoint(ep.id)}
                      class="px-2.5 h-6 rounded-md bg-background border border-border items-center justify-center"
                    >
                      <Text class="text-xs text-destructive">{tr().deleteBtn}</Text>
                    </View>
                  </View>
                ))}
              </View>
            )}

            <View class="p-3.5 rounded-xl bg-muted/45 border border-border/70 gap-2.5">
              <View class="bg-background rounded-lg px-3 h-9 justify-center border border-border">
                <Input
                  value={name()}
                  placeholder={tr().endpointName}
                  onChange={({ value }) => name.set(value)}
                  class="text-sm text-foreground"
                />
              </View>
              <View class="bg-background rounded-lg px-3 h-9 justify-center border border-border">
                <Input
                  value={baseUrl()}
                  placeholder={tr().endpointUrl}
                  onChange={({ value }) => baseUrl.set(value)}
                  class="text-sm text-foreground"
                />
              </View>
              <View class="bg-background rounded-lg px-3 h-9 justify-center border border-border">
                <Input
                  value={apiKey()}
                  masked
                  placeholder={tr().endpointKey}
                  onChange={({ value }) => apiKey.set(value)}
                  class="text-sm text-foreground"
                />
              </View>
              <View class="flex-row items-center gap-2">
                <View class="flex-1 bg-background rounded-lg px-3 h-9 justify-center border border-border">
                  <Input
                    value={modelsText()}
                    placeholder={tr().endpointModels}
                    onChange={({ value }) => modelsText.set(value)}
                    class="text-sm text-foreground"
                  />
                </View>
                <View
                  role="button"
                  onPress={() => void handleProbe()}
                  class="px-3 h-9 rounded-lg bg-accent border border-primary/30 items-center justify-center"
                >
                  <Text class="text-xs font-medium text-primary">
                    {probing() ? tr().probing : tr().probeModels}
                  </Text>
                </View>
              </View>
              <View class="flex-row items-center justify-between pt-1">
                <Text class="flex-1 text-xs text-emerald-600 line-clamp-1">{notice()}</Text>
                <View
                  role="button"
                  onPress={() => void addEndpoint()}
                  class={`px-3.5 h-8 rounded-lg items-center justify-center ${
                    baseUrl().trim() && apiKey().trim()
                      ? "bg-primary active:bg-primary/90"
                      : "bg-muted opacity-60"
                  }`}
                >
                  <Text
                    class={`text-xs font-medium ${
                      baseUrl().trim() && apiKey().trim()
                        ? "text-primary-foreground"
                        : "text-muted-foreground"
                    }`}
                  >
                    {tr().addEndpoint}
                  </Text>
                </View>
              </View>
            </View>
          </View>
        </Scroll>

        <View class="shrink-0 px-5 py-3 border-t border-border/70 flex-row justify-end">
          <View
            role="button"
            onPress={props.onClose}
            class="px-4 h-8 rounded-lg bg-primary items-center justify-center active:bg-primary/90"
          >
            <Text class="text-sm font-medium text-primary-foreground">{tr().done}</Text>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
