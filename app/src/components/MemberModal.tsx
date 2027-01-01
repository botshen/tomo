import { computed, effect, signal, Text, View } from "nsh";
import { word } from "../collabText";
import { tr } from "../i18n";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import type { CatalogItem, Member, MemberPatch } from "../types";
import { AgentFormDialog } from "./AgentFormDialog";

interface MemberModalProps {
  member: () => Member | null;
  canMakeSteward: () => boolean;
  catalog: () => CatalogItem[];
  onRefreshCatalog: () => Promise<void>;
  onClose: () => void;
  onSave: (memberId: string, patch: MemberPatch) => void | Promise<void>;
}

export function MemberModal(props: MemberModalProps) {
  const profile = computed(() => {
    const member = props.member();
    return member ? { ...member, name: member.alias } : null;
  });
  const isDefault = signal(false);
  effect(() => isDefault.set(!!props.member()?.is_steward));

  return (
    <AgentFormDialog
      member
      open={() => !!props.member()}
      editing={profile}
      catalog={props.catalog}
      onRefreshCatalog={props.onRefreshCatalog}
      onClose={props.onClose}
      onSubmit={({ name, ...fields }) => {
        const m = props.member();
        if (!m) return;
        return props.onSave(m.id, {
          ...fields,
          alias: name,
          is_steward: isDefault() !== m.is_steward ? isDefault() : undefined,
        });
      }}
      footer={() =>
        props.canMakeSteward() ? (
          <View
            role="button"
            accessibilityLabel={isDefault() ? word("unsetDefault") : tr().makeSteward}
            accessibilityState={{ selected: isDefault() }}
            onPress={() => isDefault.update((v) => !v)}
            style={continuousSurface(9)}
            class="flex-row items-center self-start gap-1.5 px-2 h-8 hover:bg-muted active:bg-accent"
          >
            <View
              class={`w-4 h-4 rounded-md items-center justify-center border ${isDefault() ? "bg-primary border-primary" : "border-foreground/30"}`}
            >
              {isDefault() ? <Icon name="check" size={12} tone="primary-foreground" strokeWidth={2.2} /> : null}
            </View>
            <Text class="text-[13px] text-foreground">{tr().steward}</Text>
          </View>
        ) : null
      }
    />
  );
}
