import { computed, effect, Scroll, signal, Text, untracked, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { Icon } from "../ui/Icon";
import { ToolbarAction } from "../ui/Actions";
import { continuousSurface } from "../ui/glass";
import { dialogSubmit } from "../dialogSubmit";
import { tr } from "../i18n";
import { AgentEmptySearch, AgentFace, AgentSearch, agentSubtitle, searchAgents } from "./AgentIdentity";
import type { AgentProfile } from "../types";

interface PickerDialogProps {
  open: () => boolean;
  mode: () => "create" | "invite" | "home";
  initialSelection: () => string[];
  agents: () => AgentProfile[];
  existingAgentIds: () => string[];
  onClose: () => void;
  onCreateAgent: (pick: (id: string) => void) => void;
  onConfirm: (title: string, picked: AgentProfile[]) => void | Promise<void>;
}

export function PickerDialog(props: PickerDialogProps) {
  const groupName = signal("");
  const query = signal("");
  const selectedIds = signal<string[]>([]);
  const creating = () => props.mode() === "create";
  const filteredAgents = computed(() => searchAgents(props.agents(), query()));
  const existing = computed(() => new Set(props.mode() === "invite" ? props.existingAgentIds() : []));
  effect(() => {
    if (props.mode() === "home") selectedIds.set(untracked(props.initialSelection));
  });

  const pickedAgents = computed(() => {
    const byId = new Map(props.agents().map((a) => [a.id, a]));
    return selectedIds()
      .map((id) => byId.get(id))
      .filter((x): x is AgentProfile => x !== undefined && !existing().has(x.id));
  });

  const submission = dialogSubmit(() => {
    groupName.set("");
    query.set("");
    selectedIds.set([]);
    props.onClose();
  });
  const toggle = (id: string) => {
    if (existing().has(id) || submission.pending()) return;
    selectedIds.update((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };
  const create = () => {
    if (submission.pending()) return;
    props.onCreateAgent((id) => {
      query.set("");
      if (!selectedIds().includes(id)) toggle(id);
    });
  };
  const submit = () => {
    const picked = pickedAgents();
    if (!picked.length) return;
    void submission.run(() => props.onConfirm(groupName().trim(), picked));
  };

  // Use the full roster size so filtering and selecting don't move the dialog under the pointer.
  const height = () => (creating() ? 240 : 190) + Math.max(2, Math.min(6, props.agents().length)) * 60;

  return (
    <Dialog
      open={props.open()}
      onCancel={submission.close}
      closeOnBackdropPress={!submission.pending()}
      closeOnEscape={!submission.pending()}
      backdropTestID="dialog-backdrop"
      backdropClass="bg-black/30"
      style={{ pointerEvents: "box-none" }}
      class="flex-1 w-full h-full items-center justify-center p-6"
    >
      <View
        style={{ ...continuousSurface(20), height: height() }}
        class="w-[510px] max-w-full max-h-full bg-card border border-border overflow-hidden shadow-xl"
      >
        <View class="shrink-0 flex-row items-center justify-between h-[52px] pl-5 pr-3.5">
          <Text class="text-[15px] font-semibold text-foreground">
            {creating() ? tr().newGroupTitle : props.mode() === "home" ? tr().pickMembers : tr().inviteTitle}
          </Text>
          <View class="flex-row items-center gap-1.5">
            {props.agents().length ? (
              <View
                role="button"
                accessibilityLabel={tr().createAgentBtn}
                onPress={create}
                style={continuousSurface(9)}
                class="h-8 px-2 flex-row gap-1 items-center hover:bg-muted active:bg-accent"
              >
                <Icon name="plus" size={14} tone="muted" />
                <Text class="text-[13px] font-medium text-foreground">{tr().createAgentTitle}</Text>
              </View>
            ) : null}
            <ToolbarAction label={tr().close} icon="close" onPress={submission.close} />
          </View>
        </View>

        {props.agents().length ? (
          <View class="shrink-0 px-5 pb-2">
            <AgentSearch value={query} change={query.set} />
          </View>
        ) : null}
        <Scroll class="flex-1 overflow-hidden px-3" contentClass="gap-1 py-1">
          {!props.agents().length ? (
            <View class="py-6 items-center gap-3">
              <Text class="text-[13px] text-muted-foreground">{tr().goCreateAgentFirst}</Text>
              <View
                role="button"
                onPress={create}
                style={continuousSurface(10)}
                class="px-4 h-8 bg-primary items-center justify-center"
              >
                <Text class="text-[13px] font-medium text-primary-foreground">{tr().createAgentBtn}</Text>
              </View>
            </View>
          ) : !filteredAgents().length ? (
            <AgentEmptySearch />
          ) : null}
          <Each of={filteredAgents()} key={(a) => a.id}>
            {(agent) => {
              const alreadyIn = () => existing().has(agent().id);
              const checked = () => selectedIds().includes(agent().id);
              return (
                <View
                  role="button"
                  accessibilityLabel={agent().name}
                  accessibilityState={{ disabled: alreadyIn() || submission.pending(), selected: checked() }}
                  onPress={() => toggle(agent().id)}
                  style={continuousSurface(12)}
                  class={`h-[56px] flex-row items-center gap-3 pl-2 pr-3 ${
                    alreadyIn() ? "opacity-65" : checked() ? "bg-accent" : "hover:bg-muted active:bg-accent"
                  }`}
                >
                  <AgentFace agent={agent} size={38} />
                  <View class="flex-1 min-w-0 gap-0.5">
                    <Text class="text-sm font-medium text-foreground line-clamp-1">{agent().name}</Text>
                    <Text class="text-xs text-muted-foreground line-clamp-1">{agentSubtitle(agent())}</Text>
                  </View>
                  {alreadyIn() ? (
                    <Text class="text-xs text-muted-foreground">{tr().inRoom}</Text>
                  ) : (
                    <View
                      class={`w-5 h-5 rounded-full items-center justify-center border ${
                        checked() ? "bg-primary border-primary" : "border-foreground/25"
                      }`}
                    >
                      {checked() ? (
                        <Icon name="check" size={13} tone="primary-foreground" strokeWidth={2.3} />
                      ) : null}
                    </View>
                  )}
                </View>
              );
            }}
          </Each>
        </Scroll>

        {creating() ? (
          <View class="shrink-0 px-5 pt-3 pb-1">
            <View
              style={continuousSurface(11)}
              class="h-9 px-3 flex-row gap-2 items-center border border-border"
            >
              <Icon name="edit" size={15} tone="muted" />
              <Input
                value={groupName()}
                placeholder={tr().groupNamePlaceholder}
                onChange={({ value }) => groupName.set(value)}
                class="flex-1 text-[13px] text-foreground"
              />
            </View>
          </View>
        ) : null}
        {submission.error() ? (
          <Text class="shrink-0 px-5 pt-2 text-xs text-destructive line-clamp-3">{submission.error()}</Text>
        ) : null}
        <View class="shrink-0 px-5 py-4 flex-row items-center gap-2">
          <View class="flex-1 flex-row items-center gap-2">
            {pickedAgents().length ? (
              <View class="flex-row items-center gap-0.5">
                <Each of={pickedAgents().slice(0, 3)} key={(a) => a.id}>
                  {(agent) => <AgentFace agent={agent} size={22} />}
                </Each>
              </View>
            ) : null}
            <Text class="text-xs text-muted-foreground">{tr().selectedCount(pickedAgents().length)}</Text>
            {pickedAgents().length > 2 ? (
              <View
                role="button"
                onPress={() => !submission.pending() && selectedIds.set([])}
                class="h-7 px-1 items-center justify-center active:opacity-60"
              >
                <Text class="text-xs font-medium text-foreground">{tr().clear}</Text>
              </View>
            ) : null}
          </View>
          <View
            role="button"
            onPress={submission.close}
            accessibilityState={{ disabled: submission.pending() }}
            style={continuousSurface(10)}
            class="h-[34px] px-3 justify-center hover:bg-muted active:bg-accent"
          >
            <Text class="text-[13px] font-medium text-foreground">{tr().cancel}</Text>
          </View>
          <View
            role="button"
            onPress={submit}
            style={continuousSurface(10)}
            accessibilityState={{ disabled: submission.pending() || !pickedAgents().length }}
            class={`px-4 h-[34px] items-center justify-center ${
              pickedAgents().length ? "bg-primary hover:bg-primary/90 active:bg-primary/80" : "bg-muted"
            }`}
          >
            <Text
              class={`text-[13px] font-medium ${pickedAgents().length ? "text-primary-foreground" : "text-muted-foreground"}`}
            >
              {submission.pending() ? "…" : creating() ? tr().createGroup : props.mode() === "home" ? tr().done : tr().inviteJoin}
            </Text>
          </View>
        </View>
      </View>
    </Dialog>
  );
}
