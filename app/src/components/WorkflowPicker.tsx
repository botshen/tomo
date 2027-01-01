import { computed, effect, Scroll, signal, Text, View } from "nsh";
import { Dialog, Input } from "nsh/base";
import { fetchRoomWorkflows, type WorkflowTemplate } from "../api";
import { local, locale } from "../i18n";
import { ToolbarAction, hint } from "../ui/Actions";
import { Icon } from "../ui/Icon";
import { continuousSurface } from "../ui/glass";
import { filterWorkflows, OFFLINE_WORKFLOWS } from "../workflows";

function modeLabel(mode?: string): string {
  switch (mode) {
    case "review":
      return local("审查", "Review");
    case "fix":
      return local("修复", "Fix");
    case "design":
      return local("评审", "Design");
    case "delivery":
      return local("交付", "Delivery");
    default:
      return local("自定义", "Custom");
  }
}

export function WorkflowPicker(props: {
  roomId: () => string;
  workDir: () => string | undefined;
  connected: () => boolean;
  compact: () => boolean;
  onApply: (tpl: WorkflowTemplate) => void;
}) {
  const open = signal(false);
  const query = signal("");
  const loading = signal(false);
  const items = signal<WorkflowTemplate[]>(OFFLINE_WORKFLOWS);
  const previewId = signal("");

  effect(() => {
    if (!open()) return;
    const rid = props.roomId();
    if (!rid || !props.connected()) {
      items.set(OFFLINE_WORKFLOWS);
      return;
    }
    const ctrl = new AbortController();
    loading.set(true);
    void fetchRoomWorkflows(rid, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted && list.length > 0) items.set(list);
      })
      .catch(() => {
        if (!ctrl.signal.aborted) items.set(OFFLINE_WORKFLOWS);
      })
      .finally(() => {
        if (!ctrl.signal.aborted) loading.set(false);
      });
    return () => ctrl.abort();
  });

  const filtered = computed(() => filterWorkflows(items(), query()));
  const projectItems = computed(() => filtered().filter((w) => w.source === "project"));
  const builtinItems = computed(() => filtered().filter((w) => w.source !== "project"));
  const selected = computed(
    () => filtered().find((w) => w.id === previewId()) ?? filtered()[0],
  );

  const label = () => local("协作剧本", "Playbooks");
  const titleOf = (w: WorkflowTemplate) => (locale() === "en" && w.title_en ? w.title_en : w.title);
  const descOf = (w: WorkflowTemplate) =>
    locale() === "en" && w.description_en ? w.description_en : w.description;

  const choose = (w: WorkflowTemplate) => {
    open.set(false);
    query.set("");
    props.onApply(w);
  };

  return (
    <View>
      <View
        role="button"
        accessibilityLabel={label()}
        tooltip={hint(local("一键套用内置或项目 .tomo/workflows 剧本", "Apply built-in or .tomo/workflows playbooks"))}
        onPress={() => open.set(true)}
        style={continuousSurface(8)}
        class="h-7 px-2 flex-row items-center gap-1 hover:bg-muted active:bg-foreground/10"
      >
        <Icon name="layers" size={13} tone="muted" />
        {!props.compact() ? (
          <Text class="text-xs font-medium text-muted-foreground">{local("剧本", "Playbooks")}</Text>
        ) : null}
      </View>

      {open() ? (
        <Dialog
          open
          onCancel={() => open.set(false)}
          backdropTestID="dialog-backdrop"
          backdropClass="bg-black/25"
          style={{ pointerEvents: "box-none" }}
          class="flex-1 w-full h-full items-center justify-center p-4"
        >
          <View
            style={continuousSurface(20)}
            class="w-[540px] max-w-full max-h-[85%] border border-border bg-card overflow-hidden shadow-xl"
          >
            <View class="shrink-0 h-[52px] pl-5 pr-3 flex-row items-center justify-between border-b border-border/70">
              <View class="flex-row items-center gap-2">
                <Icon name="layers" size={15} tone="foreground" />
                <Text class="text-[15px] font-semibold text-foreground">{label()}</Text>
              </View>
              <ToolbarAction label={local("关闭", "Close")} icon="close" onPress={() => open.set(false)} />
            </View>

            <View class="shrink-0 px-4 pt-3 pb-2 gap-1.5">
              <View
                style={continuousSurface(10)}
                class="h-9 bg-muted/80 px-3 flex-row items-center gap-2 border border-border/70"
              >
                <Icon name="search" size={14} tone="muted" />
                <Input
                  value={query()}
                  placeholder={local("搜索剧本名称或标签…", "Filter playbooks…")}
                  onChange={({ value }) => query.set(value)}
                  class="flex-1 text-[13px] text-foreground"
                />
              </View>
              <Text class="text-[11px] text-muted-foreground px-1">
                {props.workDir()
                  ? local(
                      "支持在项目根目录 .tomo/workflows/*.md 自定义专属团队剧本",
                      "Add project playbooks in .tomo/workflows/*.md",
                    )
                  : local(
                      "选择工作目录后可自动加载项目内 .tomo/workflows/*.md 剧本",
                      "Bind a workspace folder to load project .tomo/workflows/*.md playbooks",
                    )}
              </Text>
            </View>

            <Scroll class="shrink overflow-hidden px-4" contentClass="gap-3 pb-4 pt-1">
              {loading() ? (
                <Text class="text-xs text-muted-foreground px-1">{local("正在读取项目剧本…", "Loading playbooks…")}</Text>
              ) : null}

              {projectItems().length > 0 ? (
                <View class="gap-1.5">
                  <Text class="text-[11px] font-medium text-muted-foreground px-1">
                    {local("项目剧本 (.tomo/workflows)", "Project Playbooks (.tomo/workflows)")}
                  </Text>
                  <Each of={projectItems()} key={(w) => w.id}>
                    {(w) => (
                      <View
                        role="button"
                        accessibilityLabel={titleOf(w())}
                        onPress={() => choose(w())}
                        style={continuousSurface(12)}
                        class="p-3 border border-border/75 bg-background hover:bg-muted/60 active:bg-accent gap-1"
                      >
                        <View class="flex-row items-center gap-2">
                          <Text class="flex-1 text-[13px] font-semibold text-foreground line-clamp-1">
                            {titleOf(w())}
                          </Text>
                          <View style={continuousSurface(6)} class="px-1.5 py-0.5 bg-emerald-500/12">
                            <Text class="text-[10px] font-medium text-emerald-600">{modeLabel(w().mode)}</Text>
                          </View>
                        </View>
                        <Text class="text-xs text-muted-foreground line-clamp-2">{descOf(w())}</Text>
                      </View>
                    )}
                  </Each>
                </View>
              ) : null}

              <View class="gap-1.5">
                <Text class="text-[11px] font-medium text-muted-foreground px-1">
                  {local("内置协作剧本", "Built-in Playbooks")}
                </Text>
                <Each of={builtinItems()} key={(w) => w.id}>
                  {(w) => (
                    <View
                      role="button"
                      accessibilityLabel={titleOf(w())}
                      onPress={() => choose(w())}
                      style={continuousSurface(12)}
                      class="p-3 border border-border/75 bg-background hover:bg-muted/60 active:bg-accent gap-1"
                    >
                      <View class="flex-row items-center gap-2">
                        <Text class="flex-1 text-[13px] font-semibold text-foreground line-clamp-1">
                          {titleOf(w())}
                        </Text>
                        <View style={continuousSurface(6)} class="px-1.5 py-0.5 bg-foreground/6">
                          <Text class="text-[10px] font-medium text-muted-foreground">{modeLabel(w().mode)}</Text>
                        </View>
                      </View>
                      <Text class="text-xs text-muted-foreground line-clamp-2">{descOf(w())}</Text>
                    </View>
                  )}
                </Each>
              </View>

              {filtered().length === 0 ? (
                <View class="items-center justify-center py-8 gap-2">
                  <Icon name="search" size={18} tone="muted" />
                  <Text class="text-xs text-muted-foreground">
                    {local("没有匹配的协作剧本", "No matching playbooks")}
                  </Text>
                </View>
              ) : selected() ? (
                <View style={continuousSurface(10)} class="p-2.5 bg-muted/50 border border-border/60 gap-1">
                  <Text class="text-[11px] font-medium text-muted-foreground">
                    {local("点击任意卡片即可填入输入框（已输入的文字会自动保留）", "Click any playbook to insert into the composer (existing draft is preserved)")}
                  </Text>
                </View>
              ) : null}
            </Scroll>
          </View>
        </Dialog>
      ) : null}
    </View>
  );
}
