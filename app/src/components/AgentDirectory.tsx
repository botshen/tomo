import { computed, Scroll, signal, Text, View } from "nsh";
import { AlertDialog } from "nsh/base";
import { BOT_PRESETS, encodeBotGlyph } from "../botAppearance";
import { tr } from "../i18n";
import type { AgentProfile } from "../types";
import { ActionMenu } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { AgentEmptySearch, AgentFace, AgentSearch, agentSubtitle, searchAgents } from "./AgentIdentity";
import { BotAvatar } from "./BotAvatar";

interface AgentDirectoryProps {
  agents: () => AgentProfile[];
  onCreate: () => void;
  onEdit: (agent: AgentProfile, tab: "basic" | "look") => void;
  onDirect: (agent: AgentProfile) => Promise<void>;
  onDelete: (id: string) => Promise<void>;
}

export function AgentDirectory(props: AgentDirectoryProps) {
  const query = signal("");
  const matches = computed(() => searchAgents(props.agents(), query()));
  const pending = signal("");
  const error = signal("");
  const submit = async (id: string, action: () => Promise<void>) => {
    if (pending()) return;
    pending.set(id);
    error.set("");
    try {
      await action();
    } catch (err) {
      error.set(err instanceof Error ? err.message : String(err));
    } finally {
      pending.set("");
    }
  };
  const remove = (agent: AgentProfile) =>
    void submit(agent.id, async () => {
      const answer = await AlertDialog.show({
        title: tr().removeAgentTitle(agent.name),
        description: tr().removeAgentHint,
        closeOnEscape: true,
        actions: [
          { id: "cancel", label: tr().cancel, role: "cancel" },
          { id: "delete", label: tr().deleteBtn, role: "destructive" },
        ],
      });
      if (answer.action === "delete") await props.onDelete(agent.id);
    });
  const createButton = () => (
    <View
      role="button"
      accessibilityLabel={tr().createAgentBtn}
      onPress={props.onCreate}
      style={continuousSurface(10)}
      class="px-3 h-8 flex-row gap-1.5 items-center bg-primary hover:bg-primary/90 active:bg-primary/80"
    >
      <Icon name="plus" size={14} tone="primary-foreground" strokeWidth={2} />
      <Text class="text-[13px] font-medium text-primary-foreground">{tr().createAgentTitle}</Text>
    </View>
  );

  return (
    <View class="flex-1 min-w-0 h-full py-2 pr-2">
      <View style={continuousSurface(18)} class="flex-1 overflow-hidden bg-background border border-border/75">
        <View class="h-[58px] shrink-0 bg-card px-5 flex-row items-center justify-between border-b border-border/60">
          <Text class="text-[15px] font-semibold text-foreground">{tr().agentsPageTitle}</Text>
          {props.agents().length ? createButton() : null}
        </View>
        {props.agents().length ? (
          <View class="flex-1 pt-6 px-5 items-center">
            <View class="flex-1 w-full max-w-[740px] gap-3">
              <AgentSearch value={query} change={query.set} />
              {error() ? (
                <View
                  role="button"
                  onPress={() => error.set("")}
                  style={continuousSurface(10)}
                  class="shrink-0 flex-row items-center gap-2 py-2 px-3 bg-destructive/10"
                >
                  <Text class="flex-1 text-xs text-destructive line-clamp-3">{error()}</Text>
                  <Icon name="close" size={14} tone="destructive" />
                </View>
              ) : null}
              <Text class="shrink-0 px-1 pt-2 text-xs font-medium text-muted-foreground">
                {tr().agentsRosterHeader(matches().length)}
              </Text>
              <Scroll class="flex-1 overflow-hidden" contentClass="pb-5">
                {!matches().length ? <AgentEmptySearch /> : null}
                <Each of={matches()} key={(a) => a.id}>
                  {(agent) => (
                    <View class="flex-row items-center gap-2 py-4 px-1 border-b border-border/65">
                      <View
                        role="button"
                        accessibilityLabel={tr().agentLook + " " + agent().name}
                        onPress={() => props.onEdit(agent(), "look")}
                        class="mr-1.5 active:opacity-70"
                      >
                        <AgentFace agent={agent} size={54} />
                      </View>
                      <View
                        role="button"
                        accessibilityLabel={tr().editAgentTitle(agent().name)}
                        onPress={() => props.onEdit(agent(), "basic")}
                        class="flex-1 min-w-0 gap-1 active:opacity-60"
                      >
                        <Text class="text-[15px] font-semibold text-foreground line-clamp-1">
                          {agent().name}
                        </Text>
                        <Text class="text-xs text-muted-foreground line-clamp-1">{agentSubtitle(agent())}</Text>
                        {agent().soul?.trim() ? (
                          <Text class="text-[13px] text-foreground/80 line-clamp-2">
                            {agent().soul?.trim()}
                          </Text>
                        ) : null}
                      </View>
                      <View
                        role="button"
                        accessibilityLabel={tr().directChatWith(agent().name)}
                        onPress={() => void submit(agent().id, () => props.onDirect(agent()))}
                        accessibilityState={{ disabled: !!pending() }}
                        style={continuousSurface(10)}
                        class="shrink-0 flex-row items-center h-8 px-3 gap-1.5 bg-muted hover:bg-accent active:bg-foreground/10"
                      >
                        <Icon name="chat" size={15} />
                        <Text class="text-[13px] font-medium text-foreground">{tr().startDirectChat}</Text>
                      </View>
                      <ActionMenu
                        label={tr().agentActions(agent().name)}
                        items={[
                          { label: tr().editBtn, icon: "edit", run: () => props.onEdit(agent(), "basic") },
                          { label: tr().agentLook, icon: "agents", run: () => props.onEdit(agent(), "look") },
                          {
                            label: tr().deleteBtn,
                            icon: "trash",
                            destructive: true,
                            run: () => remove(agent()),
                          },
                        ]}
                      />
                    </View>
                  )}
                </Each>
              </Scroll>
            </View>
          </View>
        ) : (
          <View class="flex-1 px-6 pb-12 items-center justify-center gap-4">
            <View class="flex-row items-end gap-3">
              {[1, 0, 3].map((n) => (
                <BotAvatar
                  animate={false}
                  color={BOT_PRESETS[n].look.color}
                  glyph={encodeBotGlyph(BOT_PRESETS[n].look)}
                  mood={n ? "idle" : "happy"}
                  size={n ? 54 : 72}
                />
              ))}
            </View>
            <View class="items-center gap-2">
              <Text class="text-base font-semibold text-foreground">{tr().noAgentsTitle}</Text>
              <Text class="text-[13px] text-muted-foreground text-center max-w-[340px]">
                {tr().noAgentsDesc}
              </Text>
            </View>
            {createButton()}
          </View>
        )}
      </View>
    </View>
  );
}
