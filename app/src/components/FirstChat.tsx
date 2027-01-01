import { Text, View } from "nsh";
import { BOT_PRESETS, encodeBotGlyph } from "../botAppearance";
import { tr } from "../i18n";
import type { AgentProfile } from "../types";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";
import { AgentFace } from "./AgentIdentity";
import { Avatar } from "./Avatar";

export function FirstChat(props: { agents: () => AgentProfile[]; onCreate: () => void; onPick: () => void }) {
  const ready = () => props.agents().length > 0;
  const featured = () => props.agents().slice(0, 3);
  return (
    <View class="flex-1 h-full py-1.5 pr-1.5">
      <View
        style={continuousSurface(14)}
        class="flex-1 bg-background border border-border/75 items-center justify-center p-5"
      >
        <View class="w-[400px] max-w-full items-center gap-5">
          <View class="flex-row items-center gap-3">
            {ready() ? (
              <Each of={featured()} key={(agent) => agent.id}>
                {(agent) => <AgentFace agent={agent} size={featured().length === 1 ? 76 : 60} />}
              </Each>
            ) : (
              [6, 0, 1].map((index) => (
                <Avatar
                  color={BOT_PRESETS[index].look.color}
                  glyph={encodeBotGlyph(BOT_PRESETS[index].look)}
                  size={index === 0 ? 72 : 54}
                  animate={false}
                />
              ))
            )}
          </View>
          <View class="items-center gap-2">
            <Text class="text-[18px] font-semibold text-foreground">{tr().noRoomsTitle}</Text>
            <Text class="text-[13px] text-muted-foreground text-center">
              {ready() ? tr().noRoomsDesc : tr().noAgentsDesc}
            </Text>
          </View>
          <View
            role="button"
            onPress={() => (ready() ? props.onPick() : props.onCreate())}
            style={continuousSurface(10)}
            class="flex-row items-center gap-2 px-4 h-9 bg-primary hover:bg-primary/90 active:bg-primary/80"
          >
            <Icon name={ready() ? "chat" : "plus"} size={15} tone="primary-foreground" />
            <Text class="text-[13px] font-medium text-primary-foreground">
              {ready() ? tr().pickMembers : tr().firstAgent}
            </Text>
          </View>
        </View>
      </View>
    </View>
  );
}
