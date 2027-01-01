import { Text, View } from "nsh";
import { BOT_PRESETS, encodeBotGlyph } from "../botAppearance";
import { tr } from "../i18n";
import { continuousSurface } from "../ui/glass";
import { Icon } from "../ui/Icon";
import { Avatar } from "./Avatar";

export function FirstChat(props: { onCreate: () => void }) {
  return (
    <View style={continuousSurface(24)} class="w-full max-w-[470px] bg-card border border-border items-center px-6 py-8 gap-5">
      <View class="flex-row items-center gap-3">
        {[6, 0, 1].map(index => (
          <Avatar color={BOT_PRESETS[index].look.color} glyph={encodeBotGlyph(BOT_PRESETS[index].look)}
            size={60} animate={false} />
        ))}
      </View>
      <View class="items-center gap-2">
        <Text class="text-[19px] font-semibold text-foreground">{tr().noRoomsTitle}</Text>
        <Text class="text-[13px] text-muted-foreground text-center">{tr().noAgentsDesc}</Text>
      </View>
      <View role="button" onPress={props.onCreate} style={continuousSurface(12)}
        class="flex-row items-center gap-2 px-4 h-10 bg-primary hover:bg-primary/90 active:bg-primary/80">
        <Icon name="plus" size={15} tone="primary-foreground" />
        <Text class="text-[13px] font-medium text-primary-foreground">{tr().firstAgent}</Text>
      </View>
    </View>
  );
}
