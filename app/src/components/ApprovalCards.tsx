import { computed, effect, signal, Text, View } from "nsh";
import { decideApproval, getApprovals, type Approval } from "../api";
import { word } from "../collabText";
import type { RunSummary } from "../types";

// The raw command is requested only while the user is reviewing the run.
// Never parse it as Markdown or truncate it to a preview.
export function ApprovalCards(props: { run: () => RunSummary }) {
  const items = signal<Approval[]>([]);
  const submitting = signal("");
  const issue = signal("");
  const revision = signal(0);
  const key = computed(() => props.run().id + "/" + props.run().approval_count);
  effect(() => {
    const id = key().split("/")[0];
    revision();
    const controller = new AbortController();
    issue.set("");
    void getApprovals(controller.signal)
      .then((all) => {
        if (!controller.signal.aborted) items.set(all.filter((a) => a.run_id === id));
      })
      .catch((err) => {
        if (!controller.signal.aborted) issue.set(String(err));
      });
    return () => controller.abort();
  });
  const decide = async (a: Approval, allow: boolean) => {
    if (submitting()) return;
    submitting.set(a.id);
    issue.set("");
    try {
      await decideApproval(a.id, allow);
      items.update((list) => list.filter((item) => item.id !== a.id));
    } catch (err) {
      issue.set(String(err));
    } finally {
      submitting.set("");
    }
  };
  return (
    <View class="gap-2.5">
      {issue() ? (
        <View class="flex-row gap-2 items-center">
          <Text class="flex-1 text-xs text-destructive">{issue()}</Text>
          <View
            role="button"
            onPress={() => revision.update((n) => n + 1)}
            class="px-2 py-1 rounded-md bg-muted"
          >
            <Text class="text-xs text-foreground">{word("retry")}</Text>
          </View>
        </View>
      ) : null}
      <Each of={items()} key={(a) => a.id}>
        {(a) => (
          <View class="gap-2.5 rounded-xl bg-background border border-border p-3">
            <View class="flex-row items-center gap-2">
              <Text class="text-xs font-semibold text-foreground flex-1">{a().title}</Text>
              <Text class="text-xs text-muted-foreground font-mono">/bin/sh</Text>
            </View>
            <Text class="text-xs text-muted-foreground">{a().directory}</Text>
            <View class="rounded-lg p-3 bg-[#171A20]">
              <Text class="text-sm font-mono text-zinc-100">{a().command}</Text>
            </View>
            <Text class="text-xs text-muted-foreground">{word("approvalHint")}</Text>
            <View class="flex-row items-center justify-end gap-2">
              <View
                role="button"
                accessibilityLabel={word("reject") + " " + a().title}
                onPress={() => void decide(a(), false)}
                accessibilityState={{ disabled: !!submitting() }}
                class="rounded-lg px-3 h-8 justify-center border border-border active:bg-muted"
              >
                <Text class="text-xs font-medium text-foreground">{word("reject")}</Text>
              </View>
              <View
                role="button"
                accessibilityLabel={word("approve") + " " + a().title}
                onPress={() => void decide(a(), true)}
                accessibilityState={{ disabled: !!submitting() }}
                class="rounded-lg px-3 h-8 justify-center bg-primary active:bg-primary/80"
              >
                <Text class="text-xs font-medium text-primary-foreground">
                  {submitting() === a().id ? "…" : word("approve")}
                </Text>
              </View>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}
