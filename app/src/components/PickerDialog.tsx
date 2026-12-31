import { computed, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { tr } from "../i18n";
import { Avatar } from "./Avatar";
import type { AgentProfile } from "../types";

interface PickerDialogProps {
  open: () => boolean;
  mode: () => "create" | "invite";
  agents: () => AgentProfile[];
  existingAgentIds: () => string[];
  onClose: () => void;
  onCreateAgent: () => void;
  onConfirm: (title: string, picked: AgentProfile[]) => void;
}

export function PickerDialog(props: PickerDialogProps) {
  const groupName = signal("");
  const query = signal("");
  const selectedIds = signal<string[]>([]);

  const filteredAgents = computed<AgentProfile[]>(() => {
    const q = query().trim().toLowerCase();
    return props.agents().filter((a) => {
      if (!q) return true;
      return `${a.name} ${a.engine} ${a.model} ${a.soul ?? ""}`.toLowerCase().includes(q);
    });
  });

  const pickedAgents = computed<AgentProfile[]>(() => {
    const byId = new Map(props.agents().map((a) => [a.id, a]));
    return selectedIds()
      .map((id) => byId.get(id))
      .filter((x): x is AgentProfile => Boolean(x));
  });

  const toggle = (id: string) => {
    selectedIds.update((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  };

  const resetAndClose = () => {
    groupName.set("");
    query.set("");
    selectedIds.set([]);
    props.onClose();
  };

  const submit = () => {
    const picked = pickedAgents();
    if (picked.length === 0) return;
    props.onConfirm(groupName().trim(), picked);
    resetAndClose();
  };

  const rows = computed<AgentProfile[][]>(() => {
    const list = filteredAgents();
    const out: AgentProfile[][] = [];
    for (let i = 0; i < list.length; i += 2) {
      out.push(list.slice(i, i + 2));
    }
    return out;
  });

  return (
    <Dialog
      open={props.open()}
      onCancel={resetAndClose}
      backdropClass="bg-black/35"
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View class="w-[620px] max-w-full h-[540px] max-h-full bg-background rounded-2xl border border-border overflow-hidden flex-col shadow-xl">
        {/* Header */}
        <View class="shrink-0 flex-row items-center justify-between px-5 pt-4 pb-3 border-b border-border/70">
          <View class="flex-row items-center gap-2.5">
            <Text class="text-base font-semibold text-foreground">
              {props.mode() === "create" ? tr().newGroupTitle : tr().inviteTitle}
            </Text>
            <View
              role="button"
              onPress={() => {
                resetAndClose();
                props.onCreateAgent();
              }}
              class="px-2.5 h-6 rounded-md bg-accent border border-primary/25 items-center justify-center"
            >
              <Text class="text-xs font-medium text-primary">{tr().createAgentBtn}</Text>
            </View>
          </View>
          <View
            role="button"
            accessibilityLabel={tr().cancel}
            onPress={resetAndClose}
            class="w-7 h-7 rounded-lg items-center justify-center active:bg-muted"
          >
            <Text class="text-sm text-muted-foreground">✕</Text>
          </View>
        </View>

        {/* Top search & optional group name */}
        <View class="shrink-0 px-5 pt-3 pb-2.5 gap-2.5 border-b border-border/40">
          <View class="flex-row gap-2.5">
            {props.mode() === "create" ? (
              <View class="flex-1 bg-muted/70 rounded-xl px-3 h-9 justify-center border border-border/80">
                <Input
                  value={groupName()}
                  placeholder={tr().groupNamePlaceholder}
                  onChange={({ value }) => groupName.set(value)}
                  class="text-sm text-foreground"
                />
              </View>
            ) : null}
            <View class="flex-1 bg-muted/70 rounded-xl px-3 h-9 justify-center border border-border/80">
              <Input
                value={query()}
                placeholder={tr().searchAgentsPlaceholder}
                onChange={({ value }) => query.set(value)}
                class="text-sm text-foreground"
              />
            </View>
          </View>
        </View>

        {/* 2-column grid of USER-CREATED agents */}
        <Scroll class="flex-1 overflow-hidden px-5" contentClass="gap-2.5 pt-3 pb-4">
          {props.agents().length === 0 ? (
            <View class="py-16 items-center justify-center gap-3">
              <Text class="text-sm font-medium text-foreground">{tr().noAgentsTitle}</Text>
              <Text class="text-xs text-muted-foreground">{tr().goCreateAgentFirst}</Text>
              <View
                role="button"
                onPress={() => {
                  resetAndClose();
                  props.onCreateAgent();
                }}
                class="px-4 h-8 rounded-lg bg-primary items-center justify-center"
              >
                <Text class="text-xs font-medium text-primary-foreground">
                  {tr().createAgentBtn}
                </Text>
              </View>
            </View>
          ) : (
            rows().map((pair) => (
              <View class="flex-row gap-2.5">
                {pair.map((agent) => {
                  const alreadyIn =
                    props.mode() === "invite" && props.existingAgentIds().includes(agent.id);
                  const checked = selectedIds().includes(agent.id);
                  return (
                    <View
                      role="button"
                      accessibilityLabel={agent.name}
                      onPress={() => {
                        if (!alreadyIn) toggle(agent.id);
                      }}
                      class={`flex-1 flex-row items-center gap-2.5 px-3 py-2.5 rounded-xl border ${
                        alreadyIn
                          ? "bg-muted/45 border-border/50 opacity-55"
                          : checked
                            ? "bg-accent border-primary"
                            : "bg-background border-border"
                      }`}
                    >
                      <Avatar color={agent.avatar_color} glyph={agent.avatar_glyph} size={32} />
                      <View class="flex-1 gap-0.5">
                        <Text class="text-sm font-medium text-foreground line-clamp-1">
                          {agent.name}
                        </Text>
                        <Text class="text-xs text-muted-foreground line-clamp-1">
                          {agent.engine} · {agent.model || "default"}
                        </Text>
                      </View>
                      {alreadyIn ? (
                        <View class="px-1.5 py-0.5 rounded bg-muted">
                          <Text class="text-xs text-muted-foreground">{tr().inRoom}</Text>
                        </View>
                      ) : (
                        <View
                          class={`w-5 h-5 rounded-full items-center justify-center border ${
                            checked ? "bg-primary border-primary" : "bg-background border-border"
                          }`}
                        >
                          {checked ? <Text class="text-xs text-white font-bold">✓</Text> : null}
                        </View>
                      )}
                    </View>
                  );
                })}
                {pair.length === 1 ? <View class="flex-1" /> : null}
              </View>
            ))
          )}
        </Scroll>

        {/* Selected chips preview */}
        {pickedAgents().length > 0 ? (
          <View class="shrink-0 px-5 py-2 border-t border-border/60 flex-row flex-wrap gap-1.5">
            {pickedAgents().map((agent) => (
              <View
                role="button"
                onPress={() => toggle(agent.id)}
                class="flex-row items-center gap-1.5 pl-1.5 pr-2.5 h-6 rounded-full bg-accent border border-primary/35"
              >
                <Avatar color={agent.avatar_color} glyph={agent.avatar_glyph} size={16} />
                <Text class="text-xs font-medium text-foreground">{agent.name}</Text>
                <Text class="text-xs text-muted-foreground">×</Text>
              </View>
            ))}
          </View>
        ) : null}

        {/* Footer */}
        <View class="shrink-0 px-5 py-3 border-t border-border/70 flex-row items-center justify-between">
          <View class="flex-row items-center gap-3">
            <Text class="text-xs text-muted-foreground">
              {tr().selectedCount(selectedIds().length)}
            </Text>
            {selectedIds().length > 0 ? (
              <View role="button" onPress={() => selectedIds.set([])}>
                <Text class="text-xs font-medium text-primary">{tr().clear}</Text>
              </View>
            ) : null}
          </View>
          <View class="flex-row items-center gap-2">
            <View
              role="button"
              onPress={resetAndClose}
              class="px-4 h-8 rounded-lg border border-border items-center justify-center active:bg-muted"
            >
              <Text class="text-sm text-foreground">{tr().cancel}</Text>
            </View>
            <View
              role="button"
              onPress={submit}
              class={`px-4 h-8 rounded-lg items-center justify-center ${
                selectedIds().length > 0
                  ? "bg-primary active:bg-primary/90"
                  : "bg-muted opacity-50"
              }`}
            >
              <Text
                class={`text-sm font-medium ${
                  selectedIds().length > 0 ? "text-primary-foreground" : "text-muted-foreground"
                }`}
              >
                {props.mode() === "create" ? tr().createGroup : tr().inviteJoin}
              </Text>
            </View>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
