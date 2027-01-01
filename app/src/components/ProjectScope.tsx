import { computed, Text, View } from "nsh";
import { Menu, MenuItem } from "nsh/base";
import { local, tr } from "../i18n";
import type { Room } from "../types";
import { hint } from "../ui/Actions";
import { floatingGlass, isDarkAppearance } from "../ui/glass";
import { Icon } from "../ui/Icon";

export function shortWorkDir(path = "") {
  return path.split(/[/\\]/).filter(Boolean).pop() || path;
}

// Filtering the sidebar never changes a working directory or grants access.
// Keep complete paths as keys so two projects named "app" remain independent.
export function ProjectScope(props: {
  rooms: () => Room[];
  project: () => string | undefined;
  onChoose: (dir?: string) => void;
}) {
  const choices = computed(() => {
    const counts = new Map<string, number>();
    for (const room of props.rooms()) {
      const dir = room.work_dir || "";
      counts.set(dir, 1 + (counts.get(dir) ?? 0));
    }
    return [...counts].map(([dir, count]) => ({dir, count}));
  });
  const name = () => props.project() === undefined ? tr().roomsSection : shortWorkDir(props.project()) || tr().blankWorkspace;
  const label = () => local("按项目筛选会话", "Filter chats by project");
  return (
    <View class="flex-1 min-w-0">
      {choices().length > 1 || props.project() !== undefined ? (
        <Menu align="start" offset={5} popupClass="w-[302px] p-1.5"
          popupStyle={floatingGlass(14, isDarkAppearance())}
          trigger={<View role="button" accessibilityLabel={label()} tooltip={hint(props.project() || label())}
            class="self-start max-w-full h-7 flex-row gap-1 px-1 items-center rounded-md hover:bg-sidebar-accent">
            <Text class={`shrink text-xs font-medium line-clamp-1 ${props.project()===undefined?"text-muted-foreground":"text-primary"}`}>{name()}</Text>
            <Icon name="chevron-down" size={11} />
          </View>}>
          <MenuItem accessibilityLabel={local("全部项目", "All projects")} onSelect={()=>props.onChoose()} class="flex-row items-center px-2.5 h-9 gap-2 rounded-lg hover:bg-muted focus:bg-muted">
            <Icon name="layers" size={14} />
            <Text class="flex-1 text-[13px] text-foreground">{local("全部项目", "All projects")}</Text>
            {props.project()===undefined ? <Icon name="check" size={14}/> : null}
          </MenuItem>
          {choices().map(({dir,count})=>(
            <MenuItem onSelect={()=>props.onChoose(dir)} accessibilityLabel={dir || tr().blankWorkspace}
              class="flex-row items-center px-2.5 py-2 gap-2 rounded-lg hover:bg-muted focus:bg-muted">
              <Icon name={dir ? "folder":"chat"} size={14} />
              <View class="flex-1 min-w-0 gap-0.5">
                <Text class="text-[13px] text-foreground line-clamp-1">{shortWorkDir(dir) || tr().blankWorkspace}</Text>
                {dir ? <Text class="text-[11px] text-muted-foreground line-clamp-1">{dir}</Text> : null}
              </View>
              {props.project()===dir ? <Icon name="check" size={14}/> : <Text class="text-xs text-muted-foreground">{count}</Text>}
            </MenuItem>
          ))}
        </Menu>
      ) : <Text class="pl-1 text-xs font-medium text-muted-foreground line-clamp-1">{tr().roomsSection}</Text>}
    </View>
  );
}
