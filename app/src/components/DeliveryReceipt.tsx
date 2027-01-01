import { computed, signal, Text, View } from "nsh";
import { deliveryLabel, word } from "../collabText";
import type { Message } from "../types";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";

// Use the actual targets from submission. An old message without a roster
// still has a useful total, but cannot reliably be attributed after handoffs.
export function DeliveryReceipt(props: { message: () => Message }) {
  const rows = computed(() => {
    const m = props.message();
    return (m.delivery_targets ?? []).flatMap(({ run_id, alias }) => {
      const state = m.deliveries?.[run_id];
      return state ? [{ id: run_id, alias, state }] : [];
    });
  });
  const open = signal(false);
  const label = () => deliveryLabel(props.message());
  return (
    <>
      {rows().length > 1 ? (
        <View class="items-end gap-1">
          <View
            role="button"
            accessibilityLabel={word("deliveryDetails") + " · " + label()}
            accessibilityState={{ expanded: open() }}
            onPress={() => open.update((v) => !v)}
            class="flex-row items-center gap-1 px-1.5 h-6 rounded-lg hover:bg-muted active:bg-accent"
          >
            {props.message().delivery === "partial" ? (
              <View class="w-1.5 h-1.5 rounded-full bg-amber-500" />
            ) : null}
            <Text class="text-xs text-muted-foreground">{label()}</Text>
            <Icon name={open() ? "chevron-up" : "chevron-down"} size={12} tone="muted" />
          </View>
          {open() ? (
            <View style={continuousSurface(12)} class="min-w-[210px] max-w-full bg-muted/65 px-3 py-1.5">
              <Each of={rows()} key={(r) => r.id}>
                {(r) => (
                  <View class="min-w-0 flex-row gap-3 h-7 items-center">
                    <Text class="flex-1 text-xs font-medium text-foreground line-clamp-1">{r().alias}</Text>
                    <View class="flex-row items-center gap-1">
                      {r().state === "cancelled" || r().state === "queued" ? (
                        <View class="w-1.5 h-1.5 rounded-full bg-amber-500" />
                      ) : (
                        <Icon name="check" size={13} tone="emerald" />
                      )}
                      <Text class="text-xs text-muted-foreground">
                        {word(
                          r().state === "cancelled"
                            ? "deliveryStopped"
                            : r().state === "queued"
                              ? "queuedNote"
                              : r().state,
                        )}
                      </Text>
                    </View>
                  </View>
                )}
              </Each>
            </View>
          ) : null}
        </View>
      ) : label() ? (
        <Text class="text-xs text-muted-foreground pr-1">{label()}</Text>
      ) : null}
    </>
  );
}
