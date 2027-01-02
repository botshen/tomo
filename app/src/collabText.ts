import { locale, tr } from "./i18n";
import type { Room } from "./types";

const labels = {
  projectTools: ["本机工具", "Local tools"],
  projectEnable: ["让所有 AI 共用", "Share with all AI"],
  projectConfirm: ["确认完全访问", "Allow full access"],
  projectRevoke: ["取消共享", "Stop sharing"],
  projectIsolated: ["协作任务默认只读。可为本项目的所有会话统一授权。", "Assignments are read-only by default. You can grant all chats in this project the same access."],
  projectWarning: ["此目录下新旧会话中的所有 AI 都能以你的账号执行命令、联网和读写项目外的文件。授权会保留到你关闭为止。", "All AI in existing and future chats for this directory can run commands, use the network and access files outside the project as you. This persists until revoked."],
  projectShared: ["已为本项目所有 AI 开启完全访问，包括受邀协作的成员。", "All AI in this project have full access, including invited collaborators."],
  projectLimited: ["本项目已授权。此会话仍受原有沙箱或来源目录限制。", "The project is trusted. The original sandbox or workspace still limits this chat."],
  waitProject: ["项目内的任务结束后可修改。", "Available when all tasks in this project finish."],
  projectTerm: ["项目终端权限", "Project terminals"],
  disableProjectTerm: ["关闭项目终端权限", "Disable project terminal access"],
  disableChatTerm: ["关闭本会话的 AI 终端权限", "Disable AI terminal access in this chat"],
  enableProjectTerm: ["设置项目终端权限", "Set project terminal access"],
  enableChatTerm: ["设置本会话的 AI 终端权限", "Set AI terminal access in this chat"],
  termLoadingFailed: ["无法读取终端列表和权限", "Could not load terminals and permissions"],
  confirmProjectTerm: ["本项目允许", "Allow in project"],
  projectTermNotice: ["适用于本项目所有会话，重启后保留。仅控制 Tomo 终端，模型内置工具另行管理。", "Applies to all project chats across restarts. Controls only Tomo terminals, separately from built-in tools."],
  oldDenied: ["旧版协作任务只允许读取和搜索。一次工具请求被拒绝，模型没有给出答复。", "A tool was denied under the old read-only assignment policy. The model sent no answer."],
  oldTimeout: ["上次执行超时，未收到完整答复。", "The previous attempt timed out before returning a complete answer."],
  codexAuth: ["上次请求未通过 Codex 登录验证（401）。请确认本机已登录后重试。", "The last Codex request failed authentication (401). Check your local sign-in and try again."],
  resizeSidebar: ["调整侧栏宽度", "Resize sidebar"],
  resizePanel: ["调整右侧面板宽度", "Resize side panel"],
  resizeColumn: ["调整会话分栏", "Resize conversation columns"],
  resizeRow: ["调整上下分栏", "Resize conversation rows"],
  addressAvatar: ["点名", "Address"],
  chatWith: ["跟这位成员聊", "Chat with"],
  mentionHint: ["输入 @ 选择成员，或直接说出目标…", "Type @ to mention teammates or describe your goal…"],
  unknownMention: ["未找到这位成员，请检查 @ 名称或选择收件人。", "No matching teammate. Check the @name or choose a recipient."],
  needRecipient: ["请 @ 成员或选择接话人", "Mention or choose a teammate"],
  once: ["指定成员", "Selected recipient"],
  mentionWins: ["按正文中的 @ 发送", "Using @mentions"],
  pickCaller: ["选择本次发起人", "Choose who continues"],
  callerHint: ["协作结果将回到这位成员，由它继续完成任务。", "Results return to this teammate to finish the task."],
  unsetDefault: ["取消默认接话人", "Remove default"],
  noDefault: ["无默认成员", "Nobody"],
  pickDefault: ["选择默认接话人", "Choose a default recipient"],
  noDefaultHint: ["请点名或选人开始聊天。只有一位成员在工作时，可以直接插话。", "Mention or select someone to start. If one person is working, you can interject directly."],
  defaultHint: ["没有点名时由它接话，所有成员都可以发起协作。", "Handles unaddressed messages. Any member can coordinate."],
  linkedChats: ["关联会话", "Linked conversations"],
  linkNote: ["关联后，双方 AI 可以向对方的空闲会话派发任务并接收结果。只发送任务说明，不同步聊天记录。", "Link to allow assignments in either direction when idle. Only the prompt and result travel between conversations."],
  linkLimit: ["只显示相同工作目录且允许协作的会话。更换工作目录会解除关联。", "Only chats in the same workspace with collaboration on. Changing workspace removes links."],
  connectChat: ["关联", "Link"],
  removeLink: ["解除关联", "Unlink"],
  searchChats: ["搜索会话或成员", "Find a chat or teammate"],
  noLinkMatch: ["暂无可关联的会话", "No eligible conversations"],
  sourceOfWork: ["来自", "From"],
  returnTo: ["结果回给", "Return to"],
  conversation: ["会话", "Conversation"],
  seeProgress: ["查看并插话", "View & steer"],
  viewConversation: ["查看会话", "Open chat"],
  newBranch: ["已带入上下文，继续聊天", "Context included, ready to chat"],
  historical: ["历史任务", "Past task"],
  assignment: ["发起协作", "Assignment"],
  goToCaller: ["回到发起会话", "Go to caller"],
  groupReplies: ["分别回复", "Separate replies"],
  workspaceTasks: ["任务", "Tasks"],
  tileAny: ["添加并排会话", "Add conversation"],
  repliesHere: ["在这里继续聊天", "Continue here"],
  codexTools: ["Codex 内置工具", "Codex built-in tools"],
  codexRead: ["只读", "Read only"],
  codexWork: ["工作区", "Workspace"],
  codexFull: ["完全访问", "Full access"],
  codexReadNote: [
    "内置命令只读，额外权限请求会被拒绝。",
    "Built-in commands run read-only. Requests for more access are denied.",
  ],
  codexWorkNote: [
    "允许在下方工作区写入，禁用沙箱网络。更换目录会切回只读。",
    "Allow writes in this workspace with sandbox networking off. Changing folders resets to read only.",
  ],
  codexFullNote: [
    "可在项目外读写文件、联网及执行命令，无需逐次确认。",
    "Can access files outside the project, use the network and run commands without asking.",
  ],
  codexOther: [
    "收紧权限也会限制本会话发出的协作任务。编程副本单独授权。",
    "Tighter access also restricts assignments from this chat. Git copies require separate approval.",
  ],
  codexMissing: [
    "请先保存工作目录，再开启工作区写入。",
    "Save a working directory before granting workspace access.",
  ],
  codexAllow: ["确认修改权限", "Confirm access"],
  copies: ["独立编程副本", "Isolated Git copies"],
  copyMode: ["独立副本", "Isolated copy"],
  copyNotice: [
    "允许本会话为 Codex 委派创建独立可写副本。只包含 Git 当前提交，每轮最多 4 份。不会自动合并，服务重启后授权关闭。",
    "Allow Codex assignments in separate writable copies of the current commit. Up to four per task, no automatic merge. Resets on restart.",
  ],
  copySetup: ["先将工作目录设为 Git 项目根目录。", "Choose a Git project root as the workspace first."],
  copyCreating: ["正在准备副本", "Preparing copy"],
  copyFailed: ["副本不可用", "Copy unavailable"],
  copyHead: ["基于提交", "Base commit"],
  copyChoose: ["在独立副本中编程", "Edit in an isolated copy"],
  changes: ["查看改动", "View changes"],
  changedFiles: ["改动文件", "Changed files"],
  quoteLines: ["引用选中行", "Quote lines"],
  lineHint: ["点按或拖动行号，把所选代码带到对话草稿。", "Select lines by their numbers to quote them in a chat draft."],
  lineSelect: ["请在同一文件中选择连续行。", "Select consecutive lines within a single file."],
  oldVersion: ["改动前", "Before"],
  newVersion: ["改动后", "After"],
  quoteToParent: ["加入来源会话草稿", "Add to parent draft"],
  quoteToChild: ["加入会话草稿", "Add to thread draft"],
  prevDiff: ["上一处改动", "Previous change"],
  nextDiff: ["下一处改动", "Next change"],
  patch: ["复制补丁", "Copy patch"],
  path: ["复制路径", "Copy path"],
  copied: ["已复制", "Copied"],
  copyError: ["复制失败", "Copy failed"],
  diffRefresh: ["刷新改动", "Refresh"],
  sideBySide: ["左右对比", "Side by side"],
  unified: ["统一视图", "Unified"],
  noChanges: ["还没有文件改动", "No changes yet"],
  allChanges: ["全部改动", "All changes"],
  diffTruncatedHint: [
    "改动较多，已按单文件加载 · 点击左侧切换文件",
    "Large diff — loading one file at a time. Select a file on the left.",
  ],
  binaryNoPreview: ["二进制文件，无法预览补丁", "Binary file — patch preview unavailable"],
  workspaceDiffHint: [
    "当前工作区实时 Git 改动（相对 HEAD）。",
    "Live workspace git changes (vs HEAD).",
  ],
  stagedHint: [
    "改动只保留在副本，尚未应用到原项目。",
    "Changes remain in the copy, separate from the original project.",
  ],
  terminals: ["终端", "Terminal"],
  excerpt: ["引用输出", "Quote output"],
  excerptHint: [
    "勾选最近 160 行中的内容，确认前可以编辑。",
    "Select from the last 160 lines. You can edit the excerpt before adding it.",
  ],
  excerptReview: [
    "检查并移除密码、密钥等私密信息。仅加入输入框，不会自动发送。",
    "Remove any passwords or secrets. This adds to your draft without sending.",
  ],
  excerptEdit: ["编辑引用", "Edit excerpt"],
  excerptLast: ["末尾 10 行", "Last 10 lines"],
  excerptAdd: ["加入草稿", "Add to draft"],
  excerptBack: ["重新选择", "Reselect"],
  excerptNone: ["终端还没有输出", "No terminal output yet"],
  excerptLong: [
    "引用和草稿合计超过 24,000 字，请缩短后再试。",
    "Excerpt and draft exceed 24,000 characters. Shorten the text and retry.",
  ],
  newTerminal: ["新建终端", "New terminal"],
  loginShell: ["加载登录配置", "Use login profile"],
  anotherWindow: ["在新窗口中新建终端", "New terminal in a separate window"],
  interruptTerminal: ["中断命令", "Interrupt"],
  endTerminal: ["关闭终端", "Close terminal"],
  confirmClose: ["确认结束", "End session?"],
  terminalStopped: ["已退出", "Exited"],
  terminalSplit: ["上下分屏", "Split vertically"],
  unsplit: ["取消分屏", "Single pane"],
  job: ["命令任务", "Shell job"],
  newJob: ["运行命令", "Run command"],
  jobCommand: ["在新终端用 /bin/sh 运行…", "Run with /bin/sh in a new terminal…"],
  startJob: ["运行", "Run"],
  waitingJobs: ["等待命令", "Waiting for jobs"],
  openJob: ["查看终端", "View terminal"],
  exitLabel: ["退出码", "Exit"],
  runningShell: ["运行中", "Running"],
  hideTerminal: ["收起终端", "Hide terminals"],
  homeDir: ["个人主目录", "Home directory"],
  terminalIntro: ["在会话旁打开本地 Shell", "Open a shell alongside this chat"],
  terminalHelp: [
    "关闭面板后终端会继续运行。输出只保留在本机内存中，不自动加入对话。",
    "Shells keep running when hidden. Output remains in local memory and stays out of chat.",
  ],
  terminalUnavailable: ["终端已关闭或服务已重启", "Terminal closed or server restarted"],
  shareTerm: ["AI 终端权限", "AI terminal access"],
  enable: ["开启", "Enable"],
  confirmEnable: ["本会话允许", "Allow in chat"],
  askTerm: ["逐条确认", "Ask each time"],
  askTermNotice: [
    "只允许申请单次命令。在协作中心逐条确认后才会执行，关闭授权会拒绝待确认的命令。",
    "Only single commands are available. Confirm each one in Activity. Disabling access declines outstanding requests.",
  ],
  approve: ["允许一次", "Allow once"],
  reject: ["拒绝", "Decline"],
  reviewCommand: ["核对命令", "Review command"],
  approvalHint: [
    "允许后将以你的本机账号运行，AI 可以读取执行结果。",
    "Runs as your local user. The AI will be able to read the result.",
  ],
  waiting_approval: ["待确认命令", "Needs approval"],
  declined: ["已拒绝", "Declined"],
  enabled: ["已开启", "Enabled"],
  humanOnly: ["仅你可操作", "You only"],
  terminalNotice: [
    "逐条确认每个命令，或允许 AI 自主操作它创建的终端。下次任务生效，重启服务后关闭。此开关只管 Tomo 终端。",
    "Approve individual commands or let the AI use its own Tomo terminals. Applies from the next task until restart. Other tools have their own permissions.",
  ],
  terminalAllowed: [
    "AI 只可控制本次任务自己创建的终端。关闭权限不会停止已运行的程序。",
    "AI controls shells created in its current task. Disabling leaves existing processes running.",
  ],
  terminalAuthor: ["由 AI 创建", "Started by AI"],
  focusChats: ["聚焦", "Focus"],
  filedTasks: ["已收纳的协作", "Past assignments"],
  focusOn: ["聚焦正在工作、打开和有草稿的会话", "Show active and open chats and drafts"],
  focusOff: ["显示全部会话", "Show all chats and threads"],
  draftBadge: ["草稿", "Draft"],
  focusWindow: ["切换到独立窗口", "Show window"],
  unsaved: [
    "会话还未保存到磁盘。请检查可用空间与写入权限，暂时不要退出 Tomo。",
    "History has not been saved. Check free space and permissions before quitting Tomo.",
  ],
  readFailure: [
    "无法读取本地会话，已停止写入。请检查 state.json 或从备份恢复后重启服务。",
    "Cannot read local history. Writes are paused. Check state.json or restore a backup and restart the service.",
  ],
  retrySave: ["重新保存", "Retry save"],
  saveFailed: ["仍未保存，请检查磁盘后重试。", "Still unsaved. Check the disk and try again."],
  offline: ["离线预览 · 不保存", "Preview · not saved"],
  reconnect: ["正在重新连接…", "Reconnecting…"],
  mainChat: ["会话", "Conversation"],
  mainChatHint: ["在会话继续讨论", "Continue in the chat"],
  recipients: ["选择收件人", "Choose recipient"],
  automatic: ["自动选择", "Automatic"],
  automaticHint: [
    "优先发给 @ 的成员。只有一位正在工作时直接向它补充。其余情况接着上次的对话，群发后回到默认接话人。",
    "Mentions come first, then the only active member. Otherwise follow your last conversation. A broadcast clears that choice.",
  ],
  sendMessageTo: ["发送消息到", "Send message to"],
  sendChat: ["发送到", "Send to"],
  openChat: ["打开会话", "Open chat"],
  layout: ["打开方式", "Open as"],
  keepChat: ["留在会话", "Stay in chat"],
  tiles: ["并排", "Tile"],
  gridView: ["四格布局", "Grid"],
  columnView: ["分栏布局", "Columns"],
  pinLayout: ["固定布局", "Pin layout"],
  unpinLayout: ["已固定", "Unpin layout"],
  replaceLayout: ["更新布局", "Repin"],
  layoutFailed: ["未能保存布局", "Could not save layout"],
  taskTiles: ["并排查看此轮", "Tile this task"],
  tileView: ["并排查看", "Tile threads"],
  layoutView: ["分栏", "Layout"],
  roomActions: ["会话操作", "Chat actions"],
  detach: ["新窗口打开", "Open in window"],
  back: ["返回会话", "Back to chat"],
  hideChat: ["收起会话", "Hide chat"],
  paneCount: ["个会话并排", "chats side by side"],
  changePane: ["切换会话", "Switch conversation"],
  tileHelp: ["选择要并排的会话", "Select conversations"],
  windows: ["独立窗口", "New window"],
  windowFailed: ["此窗口暂时不可用，已在侧栏打开", "Window unavailable, opened in the side panel"],
  loadingMessages: ["正在加载消息…", "Loading messages…"],
  emptyTitle: ["从一句话开始协作", "Start with a message"],
  emptyBody: [
    "@ 一位或多位成员直接提问，也可以请任意一位组织协作。",
    "Mention one or more teammates, or ask any of them to coordinate the work.",
  ],
  emptySolo: [
    "你可以直接聊天，也可以让同一位 AI 分头完成几项工作。",
    "Chat here or run several assignments with this AI.",
  ],
  quick: ["搜索与切换", "Find & switch"],
  quickHint: ["搜索会话、成员、终端或消息", "Find conversations, teammates, terminals or messages"],
  quickRooms: ["全部会话", "All conversations"],
  quickGo: ["切换", "Switch"],
  quickMode: ["打开会话", "Open chat"],
  quickCommands: ["快捷操作", "Quick actions"],
  quickHits: ["消息 · 定位原文", "Messages · jump to source"],
  quickNoHits: ["没有匹配的会话或消息", "No matching chats or messages"],
  quickProblem: ["本地消息搜索暂不可用", "Local search unavailable"],
  quickKeys: ["↑ ↓ 选择      ↵ 打开      Esc 关闭", "↑ ↓ Navigate      ↵ Open      Esc Close"],
  quickBusy: ["正在搜索消息…", "Searching messages…"],
  currentRoom: ["当前会话", "Current chat"],
  sections: ["工作区", "Workspace"],
  tasks: ["任务", "Tasks"],
  inbox: ["协作中心", "Activity"],
  recent: ["最近结果", "Recent"],
  outcomesHint: [
    "最近 30 项结果。只看异常时，已恢复的分工会自动排除。",
    "Last 30 results. The issues filter excludes recovered work.",
  ],
  recentEmpty: ["还没有已结束的任务", "No finished tasks yet"],
  resultNew: ["新结果", "New"],
  resultDetail: ["查看任务", "Task details"],
  resultJump: ["定位结果", "Show result"],
  resultFailed: ["异常", "Issues"],
  issuesOnly: ["只看异常", "Issues only"],
  noIssues: ["没有待处理的异常", "No outstanding issues"],
  outcomesLoading: ["正在读取任务结果…", "Loading results…"],
  terminalList: ["所有终端", "All terminals"],
  terminalEmpty: ["还没有打开的终端", "No open terminals"],
  copiesEmpty: ["还没有独立编程副本", "No isolated copies"],
  terminalHint: [
    "同一个终端可在会话旁或独立窗口中查看。收起后程序会继续运行。",
    "Reopen a terminal beside its conversation or in a separate window. Hidden sessions keep running.",
  ],
  reviewHintList: [
    "独立副本保留在本机。选择一份查看它相对初始提交的改动。",
    "Choose a local copy to compare against its original revision.",
  ],
  attention: ["待处理", "Needs you"],
  attentionEmpty: ["没有待答复的问题或命令", "No questions or approvals waiting"],
  activityEmpty: ["所有任务都已结束", "No tasks are running"],
  activityHint: ["优先显示最早等待你答复的问题和命令。", "Questions and approvals, oldest first."],
  respond: ["回复并继续", "Reply & resume"],
  jump: ["去会话", "Go to chat"],
  firstQuestion: ["下个问题", "Next question"],
  active: ["进行中", "Active"],
  showingTask: ["仅显示当时的对话", "Viewing this task only"],
  latest: ["返回最新对话", "Show latest"],
  showAll: ["展开全文", "Show in full"],
  showLess: ["收起全文", "Show less"],
  history: ["任务记录", "Task history"],
  progress: ["协作进度", "Progress"],
  returnedCount: ["收到结果", "Results received"],
  updates: ["处理记录", "Progress notes"],
  running: ["执行中", "Working"],
  queued: ["排队中", "Queued"],
  queuedNote: ["已排队", "Queued"],
  delivered: ["已送达", "Delivered"],
  deliveryDetails: ["送达详情", "Delivery details"],
  deliveryStopped: ["停止前未送达", "Stopped before delivery"],
  partial: ["部分送达", "Partly delivered"],
  steered: ["已实时送达", "Added live"],
  restarted: ["已中断并接续", "Interrupted and resumed"],
  cancelled: ["已停止", "Stopped"],
  interrupted: ["已中断", "Interrupted"],
  waiting_children: ["等待任务", "Waiting for tasks"],
  waiting_input: ["等你答复", "Needs you"],
  waiting_dependencies: ["等待同伴", "Waiting on peer"],
  stopping: ["正在停止", "Stopping"],
  stop: ["停止", "Stop"],
  stopTree: ["全部停止", "Stop all"],
  stopRelated: ["停止这个任务和它发起的协作", "Stop this task and its related work"],
  stopConfirm: ["确认停止", "Confirm stop"],
  resume: ["继续任务", "Resume"],
  retry: ["重试", "Retry"],
  resumed: ["接续", "Resumed"],
  reply: ["回复问题", "Answer"],
  open: ["打开会话", "Open thread"],
  peek: ["侧边查看", "Preview"],
  closePane: ["收起侧栏", "Close panel"],
  source: ["来源", "Source"],
  viewQuestion: ["看提问", "Question"],
  viewAnswer: ["看答复", "Reply"],
  cite: ["引用", "Quote"],
  citeChat: ["引用到会话", "Quote in a chat"],
  citeDestination: ["加入哪个草稿", "Choose a draft"],
  citeHint: ["只添加摘录，保留原草稿。发送前仍可修改。", "Adds only this excerpt to the draft. Edit again before sending."],
  citeFind: ["搜索相关会话", "Find a conversation in this group"],
  citeHere: ["当前", "Here"],
  peerQuestion: ["同伴提问", "From teammate · question"],
  relayCancelled: ["未送达", "Not delivered"],
  noOpinion: ["无独立结论", "No separate result"],
  peerAnswer: ["同伴答复", "From teammate · reply"],
  peerWaiting: ["等候答复", "Awaiting reply"],
  relay: ["同伴消息", "From teammate"],
  delegation: ["任务委派", "Assignment"],
  refs: ["带入的消息", "Shared messages"],
  context: ["上下文", "Context"],
  snapshot: ["会话快照", "Snapshot"],
  empty: ["不带历史", "No history"],
  relevant: ["最近消息", "Recent messages"],
  selected: ["指定消息", "Selection"],
  branch: ["分支", "Branch"],
  continueWithNote: ["带着补充继续", "Resume with note"],
  fork: ["从这里另聊", "Continue in new chat"],
  branchHint: ["已截取到这条消息", "Snapshot through this message"],
  cancel: ["取消", "Cancel"],
  remove: ["移除", "Remove"],
  lead: ["发起者", "Caller"],
  rename: ["重命名会话", "Rename chat"],
  renameEmpty: ["请输入会话名称", "Enter a name"],
  budget: ["每次任务的协作上限", "Handoffs per task"],
  budgetHint: [
    "同一轮任务共享。每次委派或同伴传话占用一次，你的插话不占用协作上限。",
    "Shared by all threads. Each assignment and peer message counts once. Your messages do not count toward this limit.",
  ],
  teamTitle: ["AI 自主委派", "Autonomous delegation"],
  off: ["关闭", "Off"],
  invited: ["当前团队", "Current team"],
  roster: ["所有智能体", "All agents"],
  offHint: ["成员只在此会话内回复。", "Members reply in this chat only."],
  invitedHint: [
    "任意成员都能邀请当前团队协作。新会话可继续邀请来源团队的成员。",
    "Anyone can work with teammates from this conversation and its sources.",
  ],
  rosterHint: [
    "允许向个人列表中的其他 AI 分派任务并传递相关对话。",
    "Allow delegation and context sharing with other agents on your roster.",
  ],
  waitSettings: ["本轮结束后可调整", "Available after this run"],
  emptyTasks: ["还没有任务", "No tasks yet"],
  threadEmpty: ["在会话继续讨论", "Continue in this thread"],
  awaitingHint: ["输入答复，继续这项任务", "Reply to resume this task"],
  feedbackHint: ["补充要求或更正方向…", "Add instructions or change direction…"],
  sendThread: ["发送到会话", "Send to thread"],
  worker: ["会话", "Conversation"],
  readOnly: ["只读分析", "Analysis only"],
  noContent: ["暂无结果", "No result yet"],
  newTask: ["新任务", "New task"],
  ready: ["就绪", "Ready"],
  activeChildren: ["查看会话", "View tasks"],
  minimize: ["收起任务", "Collapse threads"],
  expand: ["展开任务", "Expand threads"],
  switching: ["切换中…", "Switching…"],
  more: ["更多", "More"],
  unavailable: ["请先连接本地服务", "Connect to the local service first"],
  nextStep: ["下一步", "Next step"],
  compact: ["侧边栏", "Sidebar"],
  failedDelivery: ["未确认送达，输入已保留", "Delivery unconfirmed. Draft restored."],
  failed: ["操作失败", "Action failed"],
  shown: ["查看结果", "View result"],
} as const;

export const word = (key: keyof typeof labels) => labels[key][locale() === "zh" ? 0 : 1];
// Older daemons did not include a public failure category. Only match
// their exact messages, never diagnose arbitrary words in a model reply.
export function legacyIssue(text = "") {
  if (text === "Codex 登录验证失败（401）。请确认本机已登录后重试。" ||
    /^unexpected status 401(?:[ :]|$)/.test(text.trimStart())) return "auth";
  if (text === "当前权限未允许该操作，模型未返回其他结果") return "permission";
  if (text === "context deadline exceeded") return "timeout";
  if (/^ACP 切换模型.*ACP error -32602: Unknown model ID:/i.test(text)) return "model";
  return "";
}
export function failureText(text = "", cause?: string) {
  if (text.includes("连续 5 分钟没有新输出")) return locale() === "zh" ? "连续 5 分钟没有新输出或工具活动，本次执行已停止。" : "Stopped after 5 minutes without output or tool activity.";
  if (text.includes("模型连续调用工具")) return locale() === "zh" ? "工具调用轮次已用完，模型尚未给出最终结果。" : "Tool round limit reached without a final answer.";
  const issue = legacyIssue(text);
  if (issue === "auth") return word("codexAuth");
  if (issue === "permission") return word("oldDenied");
  if (text === "服务重启，回复已中断，请重新发送。" || text === "服务重启，任务已中断。可在对话里要求继续未完成的部分。")
    return locale() === "zh" ? "服务已重启，可直接要求继续未完成的部分。" : "Service restarted. Ask to resume the unfinished work.";
  if (issue === "timeout") return word("oldTimeout");
  const zh = locale() === "zh";
  switch (cause || issue) {
    case "catalog": return zh ? "暂时无法加载模型列表，稍后可以再试。" : "The model list could not be loaded. Try again later.";
    case "model": return zh ? "服务未识别所选模型，请检查成员的模型设置。" : "The service did not recognize the model. Check the member’s settings.";
    case "auth": return zh ? "请检查模型服务的登录状态或 API 密钥。" : "Check the provider sign-in or API key.";
    case "permission": return zh ? "当前权限不允许此操作，请先检查授权。" : "Check permissions before trying this action again.";
    case "capacity": return zh ? "服务已限流或额度不足，请稍后检查用量。" : "The service reached a rate or quota limit. Check usage before retrying.";
    case "balance": return zh ? "账户余额不足以调用这个模型，可换用免费模型或充值后重试。" : "The account balance cannot cover this model. Switch to a free model or top up.";
    case "transport": return zh ? "连接中断，未收到完整结果。" : "The connection closed before a complete result arrived.";
    case "timeout": return zh ? "请求超时，未收到完整结果。" : "The request timed out before a complete result arrived.";
    case "missing": return zh ? "找不到本地引擎，请检查安装和成员设置。" : "The local engine is unavailable. Check the installation and member settings.";
    case "empty": return zh ? "模型没有返回有效回复。" : "The model did not return an answer.";
  }
  return text;
}
export function roomPreview(room: Pick<Room, "status" | "last_preview">) {
  const preview = room.last_preview || "";
  return room.status === "error" ? failureText(preview) : preview;
}
export function statusLabel(status?: string) {
  switch (status) {
    case "working":
      return tr().statusWorking;
    case "done":
      return tr().statusDone;
    case "error":
      return tr().statusError;
    case "queued":
    case "running":
    case "waiting_children":
    case "waiting_dependencies":
    case "waiting_approval":
    case "declined":
    case "waiting_input":
    case "stopping":
    case "interrupted":
    case "cancelled":
      return word(status);
    default:
      return tr().statusIdle;
  }
}
export function statusDotClass(status?: string) {
  switch (status) {
    case "waiting_approval":
    case "waiting_input":
      return "bg-amber-500";
    case "running":
    case "working":
    case "waiting_children":
      return "bg-sky-500";
    case "waiting_dependencies":
    case "queued":
      return "bg-violet-500";
    case "done":
      return "bg-emerald-500";
    case "error":
    case "interrupted":
      return "bg-destructive";
    default:
      return "bg-muted-foreground/45";
  }
}
export function countLabel(n: number) {
  return locale() === "zh" ? `${n} 条` : `${n} message${n === 1 ? "" : "s"}`;
}

export function deliveryLabel(m: import("./types").Message) {
  const parts = Object.values(m.deliveries ?? {});
  const state = m.delivery ?? (parts.length > 1 && parts.every(p => p === "delivered") ? "delivered" : "");
  if (!state) return "";
  if (parts.length > 1) {
    const count = parts.filter((v) => v === "steered" || v === "delivered" || v === "restarted").length;
    return `${word(state === "queued" ? "queuedNote" : state)} · ${count}/${parts.length}`;
  }
  return word(state === "queued" ? "queuedNote" : state);
}
