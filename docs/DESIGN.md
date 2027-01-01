# Tomo 设计规范

更新：2026-12-31

## 方向

**Quiet Studio × Selective Liquid Glass**：以 Apple macOS 26 原生桌面应用与 Linear / Claude Desktop 的静谧阅读工作台为参照；85% 面积保持克制的实色中性灰阶（高帧率、高可读性），仅将 Liquid Glass 用于真正悬浮在滚动内容之上的 4 类小操控层，让 `BotAvatar` 活体形象与对话协作进度成为全屏唯一的色彩与情绪焦点。（用户确认）

## 品牌资产（不动）

- 应用名称与图标：`Tomo` 与 `app/assets/icon.png`（深曜石底 + 暖白陶瓷机身与拉丝钛旋钮，全出血大构图）。（用户确认）
- 活体机器人形象：`app/assets/bots` 的 8 款 3D 陶瓷工作室内置伴侣（Grok-Bot 极简胶囊眼 × 精工硬件质感）与 `app/src/components/BotAvatar.tsx` / `app/src/components/Avatar.tsx` 的 60fps 动态状态反馈；保留为界面主视觉锚点。（用户确认）
- 中英双语文案体系：`app/src/i18n.ts` 与 `app/src/collabText.ts`。（用户确认）
- 核心产品交互模型：`docs/SPEC.md` 约定的成员、会话、任务、终端与并排/分栏能力。（用户确认）

## 语义角色与色板

主题令牌定义在 `app/theme.json`（已完成三层中性灰阶与 `sidebar-*` 令牌落地），可用令牌名见 `app/.nsh/types/nsh/tokens.d.ts`。（Agent 推断）

| 令牌 | 用途与限制 | Light | Dark |
| --- | --- | --- | --- |
| `sidebar` | 左侧导航与会话栏底色，比主画布低半阶，靠底色差而非粗边框分区 | `#F6F6F7` | `#0D0D10` |
| `sidebar-accent` | 侧栏当前选中项与悬停项底色，不再叠 `border` 与 `shadow-sm` | `#EAEAEF` | `#1C1C22` |
| `sidebar-border` | 侧栏与主画布之间的 1px 分隔线 | `#E7E7EC` | `#1E1E24` |
| `background` | 主聊天画布、阅读区、终端承载区底色（始终不透明） | `#FFFFFF` | `#0A0A0D` |
| `card` / `popover` | 卡片、弹窗、非玻璃弹层底色，深色比 `background` 高一阶 | `#FFFFFF` | `#131318` |
| `muted` / `accent` | 次级输入槽、代码块背景 / 工具栏激活态与轻量按钮悬停底色 | `#F4F4F6` / `#EFEFF3` | `#16161C` / `#202028` |
| `primary` / `primary-foreground` | 仅用于主操作按钮、用户消息气泡与焦点确认，不泛用于装饰 | `#111114` / `#FFFFFF` | `#F5F5F7` / `#0A0A0D` |
| `foreground` / `muted-foreground` | 主正文与次要元信息；元信息对比度不低于 WCAG AA 4.5:1 | `#111114` / `#6E6E77` | `#F4F4F6` / `#9A9AA6` |
| `border` / `input` | 安静发丝线，仅用于真正需要结构分隔的边界 | `#E6E6EC` | `#23232B` |
| `destructive` | 仅用于错误、停止或删除确认与失败态 | `#D92D4B` | `#F4637B` |

- **语义色克制**：绿（运行中/新结果）、琥珀（等待输入/需注意）、红（报错/中断）仅用于 6px 状态圆点、短标签或 10%–12% 淡底，不铺满大卡片与主按钮。（Agent 推断）
- **边框与投影**：深色模式靠表面明度台阶和发丝线表达层次，非浮层容器不加外投影；浅色模式普通卡片不叠 `shadow-sm`，仅浮层与弹窗使用中性柔和投影。（Agent 推断）

## 字阶与中英文排版

- **字族与字重**：界面跟随系统原生字体（macOS SF Pro + PingFang SC），路径、命令、快捷键与耗时使用等宽字体或等宽数字；全应用仅用 400（正文）、500（控件与列表项）、600（页面与弹窗标题）三档字重，禁用 `font-bold`（700+）用于常规标题与正文。（Agent 推断）
- **5 档字号**：页面/弹窗主标题 15–16px（600）；区块小标题/会话名 14px（500–600）；正文与消息内容 14px（400）；控件与表单标签 13px（400–500）；元信息与状态徽标 11–12px（400–500）。（Agent 推断）
- **文案纪律**：标题、按钮、标签与短提示不以句号或感叹号结尾；不出现夸张营销词；英文统一 Sentence case，不用全大写加宽字距。（Agent 推断）

## 间距、圆角与布局

- **基准网格**：所有内外边距与间隙以 4px 为基准（4 / 8 / 12 / 16 / 20 / 24px），仅紧凑微调允许 2px / 6px / 10px。（Agent 推断）
- **连续曲率圆角**：所有卡片、面板、输入框、弹窗设置 `borderCurve: "continuous"`，胶囊与圆形按钮设置 `borderCurve: "circular"`；内层圆角遵循 `内圆角 = 外圆角 - 内边距`（下限 6px）：弹窗与悬浮输入栏 20px、弹层菜单与卡片 14px、列表项与按钮 10px、胶囊 9999px。（Agent 推断）
- **主工作台与阅读列宽**：侧边栏默认 248px（可拖 220–360px），顶栏统一 52px（预留 `app/nsh.json` 的交通灯区）；主画布与右侧面板采用 6px 内缩独立圆角容器（14px `continuous` 圆角 + 0.5px 细边）浮于 `bg-sidebar` 底板上，分隔条常态透明；消息流居中且最大阅读宽度收敛到 740px，配合上下线性 `maskImage` 柔和渐隐；底部悬浮 Liquid Glass 输入胶囊（22px 圆角）下方轻贴无框元数据行（收件人 / 工作目录）。（用户确认）
- **左侧群聊树形分组**：由同一主群派生的子会话（沿 `parent_id` 追溯至可见根群）归组嵌套在根群下方（最多 2 层视觉深度，1px 左侧引导线 + 30px 紧凑单行）；子会话不超过 2 条或含活跃/待答复项时默认展开，3 条以上安静子群自动收起，折叠态下活跃/当前打开/带草稿的子群依然透出显示；聚焦视图保持扁平并附带父群名称提示；逻辑定义在 `app/src/sidebar.ts` 与 `app/src/sidebar.test.ts`。（用户确认）
- **聊天流与导航减噪**：AI 回复去掉外层灰底与实线边框，直接做干净 Markdown 排版，用户消息保留 `bg-primary` 轻量气泡（最大宽 76%）；顶栏只保留会话标题、最多 2 个高频按钮和收纳次要动作的原生菜单；侧栏选中项只用 `bg-sidebar-accent`，去掉边框与投影。（Agent 推断）
- **弹窗统一结构**：所有 `Dialog` 统一 52px 顶栏（左标题、右关闭）+ 可滚动内容区（水平 20px、垂直 16px）+ 底栏（取消在左、主操作在右）；居中承载层必须设置 `style={{ pointerEvents: "box-none" }}` 使点击遮罩空白处直达原生 backdrop 关闭弹窗，表单提交中临时关闭 `closeOnBackdropPress` 与 `closeOnEscape`。（用户确认）

## Liquid Glass 材质规范

严格遵循 NSH 官方设计指南（PR longbridge/nsh#9376），兼顾 macOS 26+ / iOS 26+ / Android 13+ 与旧系统回退。（用户确认）

- **允许使用玻璃的 4 类小浮动表面**：主聊天区（`app/App.tsx`）与子区（`app/src/components/ThreadPanel.tsx`）底部绝对定位悬浮输入栏（消息列表底部加留白以展示滚动穿透）；回到底部悬浮胶囊与短时浮层提示；`@` 提及列表（`app/src/components/Recipients.tsx`）与 `⌘K` 命令面板（`app/src/components/Switcher.tsx`）；单层玻璃表面上唯一的主操作发送按钮。（用户确认）
- **禁止使用玻璃或窗口透明材质的区域**：主窗口底板（`app/nsh.json` 不开 `transparent`）、左侧边栏、主聊天列表、右侧任务/设置抽屉、终端（`app/src/components/TerminalPanel.tsx`）、Diff 审查窗（`app/src/components/Changes.tsx`）及表单类 `Dialog`，保住 120Hz 滚动帧率与文字锐度。（用户确认）
- **透明底与 `glassTintColor` 标定**：`liquid` 模式下固定 `backgroundColor: "transparent"` 与 `borderWidth: 0`，颜色只放 `glassTintColor`。（用户确认）

| 玻璃表面 | Light `glassTintColor` | Dark `glassTintColor` |
| --- | --- | --- |
| 菜单 / `@` 提及 / 命令面板 | `rgba(255, 255, 255, 0.34)` | `rgba(14, 18, 24, 0.42)` |
| 悬浮输入栏（静止 → 打字中） | `rgba(255, 255, 255, 0.32)` → 0.50 | `rgba(14, 18, 24, 0.58)` → 0.64 |
| 次要悬浮按钮 / 回到底部胶囊 | `rgba(255, 255, 255, 0.56)` | `rgba(255, 255, 255, 0.08)` |
| 主操作按钮（发送） | `rgba(0, 0, 0, 0.88)` | `rgba(255, 255, 255, 0.88)` |

- **边缘、材质与交互态**：Light 边缘用 `0 0 0 0.5px rgba(0,0,0,0.16), 0 6px 20px rgba(0,0,0,0.10)`，Dark 边缘用 `0 0 0 0.5px rgba(0,0,0,0.48), 0 6px 20px rgba(0,0,0,0.42), inset 0 0 0 0.5px rgba(255,255,255,0.14)`（浅边必须在 `inset` 防折射亮斑）；文字下方只用 `"regular"` 禁用 `"clear"`；交互按钮将 `"regular interactive"` 放可点击视图本身，禁用态退回 `"regular"`。（用户确认）
- **三档回退与验收守门**：材质函数接收 `material: "liquid" | "blur" | "opaque"` 参数，blur 档用 `backdropFilter: "blur(24px) saturate(1.6)"` 配 0.78（Windows 0.96）背景，opaque 档给纯色；配套单测断言 liquid 透明底且 tint 不超过 0.8（主操作 0.9）、blur 带 `backdropFilter`、菜单有细边与阴影；视觉验收须在运行中的 macOS 窗口下检查滚动穿透、浅深色与「降低透明度」。（用户确认）

## 可用组件与图标体系

- **底层组件库**：直接使用 NSH 0.12.0 内置的 `nsh` 与 nsh/base 原生组件（`Button`、`Menu`、`ContextMenu`、`Popover`、`Tooltip`、`Tabs`、`ToggleGroup`、`Toolbar`、`Switch`、`Command`、`Dialog`、`ResizablePanelGroup`、`TextView`、`DiffView`、`Terminal`），不引入版本锁定在 0.11.1 的外部 ELY Rust crate。（用户确认）
- **图标与共享层**：禁止用 Unicode 杂字符或 Emoji（`⌕ ◎ ◈ ⚙ ▱ ▥ ⊞ 📂 ①`）充当 UI 图标；统一复用 `app/src/ui/Icon.tsx`（16px 框、1.5px 描边线性矢量图标）与 `app/src/ui/glass.ts`（三档回退材质函数，契约测试在 `app/src/ui/glass.test.ts`）。（Agent 推断）

## 样板页面

- 全量界面已完成按本规范迁移：`app/App.tsx`（主工作台与悬浮 Liquid Glass 输入栏）、`app/src/components/ThreadPanel.tsx`（子区悬浮玻璃输入栏）、`app/src/components/Recipients.tsx`、`app/src/components/Switcher.tsx`、`app/src/components` 下的全部协作侧栏、终端与弹窗。后续新增页面直接以 `app/App.tsx` 及 `app/src/ui/Icon.tsx`、`app/src/ui/glass.ts` 为准。（Agent 推断）

## 用户取舍

- 2026-12-31：采用「Quiet Studio × Selective Liquid Glass」方向；重绘 `app/assets/icon.png` 去除蓝青渐变并放大主体占比；升级 8 款内置 Bot 为 Grok-Bot 风格 3D 陶瓷精工套装（`app/assets/bots`），自定义模式保留高占比程序化绘制。（用户确认）

## 不要做

- 不要把 `glassEffect` 或窗口 `transparent` 铺在整窗、侧边栏、主消息列表或终端面板上。（用户确认）
- 不要在任何玻璃表面叠非透明 `backgroundColor` 或实线 `border`，不要在深色玻璃外侧画浅色边线，不要在文字下用 `"clear"`，不要嵌套两层玻璃（主操作按钮除外）。（用户确认）
- 不要给 AI 长回复套实线灰框，不要给侧栏列表项和普通卡片堆叠 `border` + `shadow-sm`。（Agent 推断）
- 不要用 Unicode 符号或 Emoji 替代界面图标，不要在常规标题和正文使用 `font-bold`（700+）。（Agent 推断）
