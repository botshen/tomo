import { signal } from "nsh";

export type Locale = "zh" | "en";

export const locale = signal<Locale>("zh");

const DICT = {
  zh: {
    newGroup: "+ 新建",
    newGroupTitle: "发起 AI 群聊",
    inviteTitle: "邀请成员",
    inviteMoreAI: "+ 邀请更多 AI 加入群聊",
    groupNamePlaceholder: "群名称（可选）",
    searchPlaceholder: "搜索 AI 成员或模型…",
    searchModelPlaceholder: "搜索模型关键词…",
    all: "全部",
    availableSuffix: "个可选",
    inRoom: "已在群中",
    notDetected: "未检测到",
    selectedCount: (n: number) => `已选 ${n} 人`,
    clear: "清空",
    cancel: "取消",
    save: "保存",
    refresh: "刷新",
    createGroup: "创建群聊",
    inviteJoin: "邀请加入",
    roomInfo: "会话设置",
    roomTitleLabel: "会话名称",
    workDirLabel: "工作目录",
    blankWorkspace: "空白会话",
    membersCount: (n: number) => `${n} 位 AI 成员`,
    membersHeader: (n: number) => `群成员 (${n})`,
    inviteShort: "邀请成员",
    steward: "总管",
    botBadge: "BOT",
    subthreadBadge: "子区",
    backToParent: "← 返回主群",
    openSubthread: "进入单聊 ›",
    spawnSubthread: "⚡ 唤起子区",
    spawnSubthreadShort: "⚡ 子区",
    subthreadsHeader: (n: number) => `已唤起子区 (${n})`,
    statusWorking: "进行中…",
    statusDone: "已完成",
    statusError: "异常",
    statusIdle: "待命",
    memberProfileTitle: (name: string) => `成员资料 · ${name}`,
    memberAliasLabel: "成员名称（@ 提及与显示名称）",
    soulLabel: "灵魂（可选，默认为空）",
    soulPlaceholder: "描述这个成员的风格、专长或协作原则；留空则使用通用默认模式",
    avatarLookLabel: "头像外观",
    effortLabel: "思考档位（可选，低档位响应更快）",
    effortDefault: "跟随默认",
    effortLow: "低（快速）",
    effortMedium: "中",
    effortHigh: "高",
    effortXHigh: "极高",
    engineModelLabel: "引擎与模型",
    thinkingShort: (eff: string) => {
      switch (eff) {
        case "low":
          return "思考·低";
        case "medium":
          return "思考·中";
        case "high":
          return "思考·高";
        case "xhigh":
        case "max":
          return "思考·极高";
        case "none":
          return "思考·关闭";
        default:
          return "思考·默认";
      }
    },
    makeSteward: "设为总管",
    sendTo: "发给",
    everyone: "@所有人",
    composerPlaceholder: (title: string) => `发消息给 ${title}…`,
    thinking: "思考过程",
    waitingDefault: "正在思考…",
    settingsBtn: "引擎与 API",
    settingsTitle: "本地 CLI 与 OpenAI 兼容 API",
    localClisTitle: "本机已探测 CLI（自动复用现有订阅登录）",
    cliReady: "已就绪",
    cliMissing: "未安装",
    openaiTitle: "OpenAI 兼容接口（仅存于本机 ~/.tomo/config.json）",
    endpointName: "名称（如 DeepSeek / OpenRouter）",
    endpointUrl: "Base URL（如 https://api.openai.com/v1）",
    endpointKey: "API Key",
    endpointModels: "模型列表（逗号分隔，如 gpt-4o-mini, deepseek-chat）",
    addEndpoint: "添加接口",
    deleteBtn: "删除",
    noEndpoints: "尚未添加自定义 OpenAI 接口；你也可以直接选用已探测到的本机 CLI 模型。",
    savedHint: "已保存并刷新模型列表",
    done: "完成",
    emptyCatalogHint: "未检测到本机 CLI 或 API，请在左下角「引擎与 API」中配置 OpenAI 兼容接口。",
  },
  en: {
    newGroup: "+ New",
    newGroupTitle: "New AI Group",
    inviteTitle: "Invite Members",
    inviteMoreAI: "+ Invite more AI members",
    groupNamePlaceholder: "Group name (optional)",
    searchPlaceholder: "Search bots or models…",
    searchModelPlaceholder: "Filter models…",
    all: "All",
    availableSuffix: "available",
    inRoom: "In room",
    notDetected: "Not found",
    selectedCount: (n: number) => `Selected ${n}`,
    clear: "Clear",
    cancel: "Cancel",
    save: "Save",
    refresh: "Refresh",
    createGroup: "Create Group",
    inviteJoin: "Invite",
    roomInfo: "Room Settings",
    roomTitleLabel: "Room Name",
    workDirLabel: "Workspace",
    blankWorkspace: "Scratch Chat",
    membersCount: (n: number) => `${n} AI member(s)`,
    membersHeader: (n: number) => `Members (${n})`,
    inviteShort: "Invite",
    steward: "Steward",
    botBadge: "BOT",
    subthreadBadge: "Thread",
    backToParent: "← Back to Group",
    openSubthread: "Open Thread ›",
    spawnSubthread: "⚡ Spawn Thread",
    spawnSubthreadShort: "⚡ Thread",
    subthreadsHeader: (n: number) => `Sub-threads (${n})`,
    statusWorking: "Working…",
    statusDone: "Done",
    statusError: "Error",
    statusIdle: "Idle",
    memberProfileTitle: (name: string) => `Member Profile · ${name}`,
    memberAliasLabel: "Member Alias (@mention & display name)",
    soulLabel: "Soul (optional, blank for default)",
    soulPlaceholder: "Describe style, specialty, or collaboration principles…",
    avatarLookLabel: "Avatar Appearance",
    effortLabel: "Thinking Effort",
    effortDefault: "Default",
    effortLow: "Low (Fast)",
    effortMedium: "Medium",
    effortHigh: "High",
    effortXHigh: "XHigh",
    engineModelLabel: "Engine & Model",
    thinkingShort: (eff: string) => {
      switch (eff) {
        case "low":
          return "Think · Low";
        case "medium":
          return "Think · Med";
        case "high":
          return "Think · High";
        case "xhigh":
        case "max":
          return "Think · Max";
        case "none":
          return "Think · Off";
        default:
          return "Think · Auto";
      }
    },
    makeSteward: "Make Steward",
    sendTo: "To",
    everyone: "@all",
    composerPlaceholder: (title: string) => `Message ${title}…`,
    thinking: "Thinking",
    waitingDefault: "Thinking…",
    settingsBtn: "Engines & API",
    settingsTitle: "Local CLIs & OpenAI-Compatible APIs",
    localClisTitle: "Detected Local CLIs (reuses your existing CLI logins)",
    cliReady: "Ready",
    cliMissing: "Not found",
    openaiTitle: "OpenAI-Compatible Endpoints (saved locally in ~/.tomo/config.json)",
    endpointName: "Name (e.g. OpenAI / DeepSeek / OpenRouter)",
    endpointUrl: "Base URL (e.g. https://api.openai.com/v1)",
    endpointKey: "API Key",
    endpointModels: "Models (comma-separated, e.g. gpt-4o-mini)",
    addEndpoint: "Add Endpoint",
    deleteBtn: "Remove",
    noEndpoints: "No custom OpenAI endpoints yet. You can use any Ready local CLI above.",
    savedHint: "Saved and refreshed catalog",
    done: "Done",
    emptyCatalogHint: "No local CLIs detected. Add an OpenAI-compatible API in Engines & API.",
  },
} as const;

export function tr() {
  return DICT[locale()];
}
