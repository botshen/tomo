# Grok Bot 的群聊、身份与接话

## Grok Bot 指什么，哪些界面能当设计证据？

### Takeaway
官方有独立的 Grok Bot 产品，支持 Mac 桌面和多 Bot 群聊。判断谁在发言、如何指定回复时，优先看它的群聊说明和设计复盘。普通 Grok 聊天页、X 的账号和 Grok Build 各有适用范围。[产品区分](https://grok.com/help/products-and-models/what-is-grok-bot) · [群聊说明](https://docs.grok.com/grok-bot/chat-and-collaboration) · [设计复盘](https://grok.com/news/designing-grok-bot)

### Cited Findings
- 2026 年 8 月 11 日，Grok 发布 Grok Bot，介绍了单聊、跨设备继续同一段对话、多个 Bot 在群里协作和相互交接。官方入门文档列出 macOS、Windows 和 Linux。[发布公告](https://grok.com/news/introducing-grok-bot) · [桌面入门](https://docs.grok.com/grok-bot/get-started)
- Grok 聊天助手与 Grok Bot 在产品上分开。官网的更新记录还记载，部分订阅用户可从 grok.com 侧栏的 Bots 分区进入 Bot 会话或群聊。判断具体界面需看当时选中的功能，仅凭域名容易混淆。[产品指南](https://grok.com/guides/bot/grok-bot-vs-grok-chat) · [网页更新记录，9 月 19 日、10 月 3 日](https://grok.com/product/grok/changelog)
- 官网产品页展示 Invoice Bot 点名 AP Bot、再交给 Alex 的例子。该段明确属于 Slack 或 Teams 中的协作示意。带 APP 标记的消息及其排版不能证明 Mac 客户端也如此。[产品页，Bots work with your team, and each other](https://grok.com/product/bot)
- 官方组织将 X 上的 @grok 与聊天助手写入 grok-prompts 的说明。公开的 grok-build 仓库提供 Rust 命令行、终端界面和运行时源码。两者均无法提供 Grok Bot 桌面群聊的视图实现证据。[xai-org 项目目录](https://github.com/xai-org) · [grok-build 源码与目录说明](https://github.com/xai-org/grok-build)

### Inferences
- Tomo 最值得借用的是长期成员身份、输入时可指定对象、发出后能看到接话人。是否有全局主助手、是否自动委派、是否给每位成员放工作面板，应由 Tomo 的对等群聊目标单独决定。

### Gaps
- 本次只核对公开文档、官网演示和商店图，没有安装或登录桌面客户端。未找到可核实的官方 Grok Bot Mac 视图源码。不能判断它采用哪种 UI 技术，也无法根据静态示例测量耗电、帧率、动效时长或精确尺寸。

## 对话、头像和输入区实际呈现了什么？

### Takeaway
两张官方桌面原图均为浅色单聊。右侧黑底白字的用户消息与左侧浅灰底深字的 Bot 回答形成对照。交接摘要和审批选项各有独立的呈现方式。这些画面不能证明深色模式或群聊的排版。[交接对话原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-mobile-app-development-bots-handoff-chat-a5851460.jpg) · [退款审批原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-support-refunds-8e4cb8c6.jpg)

### Cited Findings
- **成员层级。** 设计团队把长期 Bot 作为侧栏的主要对象。复盘开头的界面示例列出名称、时间和消息摘要，群聊摘要带发言人。桌面支持将侧栏收窄、从聊天标题进入详情、把常用 Bot 置顶或按项目分区。[设计复盘，From chat history to a Bot roster](https://grok.com/news/designing-grok-bot) · [管理 Bot](https://docs.grok.com/grok-bot/bots) · [桌面快捷键](https://docs.grok.com/grok-bot/chat-and-collaboration)
- **Mobile Orchestrator 交接对话。** 左栏从上到下可见搜索框、一排较大的彩色头像和分组的双行成员列表。当前成员有浅灰底，部分行末有蓝点。右侧标题栏显示小头像与名称。白色时间线中，发给谁、收到谁的消息、创建例程等事件以居中的灰色小字穿插在左右消息之间。两条跨 Bot 通信还合成一行，配两个相叠的小头像和数量。底部圆角输入栏左端是加号，中间占位文案点名当前 Bot，右端是黑色圆形麦克风图标。[开发指南](https://grok.com/guides/bot/grok-bot-for-mobile-app-development) · [交接对话原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-mobile-app-development-bots-handoff-chat-a5851460.jpg)
- **SupportGrok 退款审批。** 绿色背景位于应用窗口外。窗口内是浅色双栏，左侧为搜索和成员，右侧为对话。Bot 的第一条浅灰消息旁可见表情、回复箭头和省略号，下一条列出三个蓝色工单链接。下方有独立的浅灰审批块，标题旁有关闭图标，白底的两个选项按行排列。输入栏同样左侧加号、右侧麦克风。静态图无法确定这些消息操作是否仅悬停时显示。[支持指南](https://grok.com/guides/bot/grok-bot-for-support) · [退款审批原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-support-refunds-8e4cb8c6.jpg)
- **浅色会话。** 官方 Android 商店第 1 张以浅底、左侧彩色小头像、名称和摘要展示成员列表。第 2、4 张以浅底衬深字，右侧有淡色消息块，左侧 Bot 回答和内嵌内容垂直排列。这是手机宣传图。桌面设置文档另行确认跟随系统、浅色、深色三项，按 Bot 颜色或黑色显示强调色的说明专指一对一消息和卡片。[Google Play 的 Grok Bot 第 1、2、4 张图](https://play.google.com/store/apps/details?id=ai.x.grok.bot&hl=en_US&gl=US) · [桌面设置，Appearance](https://docs.grok.com/grok-bot/settings-and-notifications)
- **头像。** 设计团队试过首字母、表情及多种插画风格，认为复杂细节在侧栏缩小后难读，最终选择一致的简单造型、富表情的眼睛和有限的变化及配饰。创建时可选形状与颜色，详情中还能改图。[设计复盘，Who is this](https://grok.com/news/designing-grok-bot) · [创建与编辑](https://docs.grok.com/grok-bot/bots)
- **接话与状态。** 设计复盘区分空闲、工作、等待、受阻、思考和完成。其演示先用头像动作表示活动，悬停再显示具体动作。设置文档把需要处理、未读结果、工作中或正在输入分开列在侧栏说明里。两组分类用途不同。[设计复盘，Presence as interface](https://grok.com/news/designing-grok-bot) · [侧栏状态说明](https://docs.grok.com/grok-bot/settings-and-notifications)
- **按需查看。** 设计团队为 Bot 的电脑试过悬浮、并排、模态和全屏，最终安排为标题栏图标提示活动、打开侧栏预览、需要帮助时再全屏接管。复盘还演示了把多条 Bot 通信汇为一条可查阅的时间线事件，以及把有结构的结果放进正文。[设计复盘，Their computer, not yours 与 The shape of information](https://grok.com/news/designing-grok-bot)
- **输入区。** 支持粘贴、附件、听写、@ 提及和定向回复。桌面用 Return 发送，Shift + Return 换行。波形按钮仅在符合条件的单聊中且输入为空时提供实时语音。新建 Bot 的加号在侧栏顶部。桌面更新记录还提到引用内容以小标签进入输入框，Esc 可关闭详情侧栏。[消息与快捷键](https://docs.grok.com/grok-bot/chat-and-collaboration) · [新建 Bot](https://docs.grok.com/grok-bot/bots) · [桌面更新记录](https://grok.com/product/bot/changelog)

### Inferences
- **版面建议。** Tomo 用一列时间线承载群聊，每个新发言人开启一组，头像占固定小列，姓名与正文左缘对齐，时间采用次要字色。相邻同一人连续发言可省掉重复头像，保留文本缩进。换人间距应大于同一人相邻消息的间距。发生显式回复、跨日或长时间中断时重新显示身份。避免给每位 AI 配一整块高饱和底色。
- **身份建议。** 为 Tomo 设计自己的轮廓，辅以颜色和名称。列表、正文、@ 候选、回复预览、正在输入提示复用同一身份。两位成员同色或头像相似时，仍能通过名字识别。附件和结构化结果才需要独立容器，普通正文留在时间线。
- **动效建议。** 把头像动作降为可选反馈。默认用静态短句说明谁在做什么。只有实际进入或结束活动时才短暂变化，窗口不可见、进程空闲或系统开启减少动态效果时停用装饰动效。让键盘聚焦和点按都能获得悬停可见的信息。

### Gaps
- 现有图源不能证明同版本 Mac 群聊在深浅模式下的每一项间距、按钮顺序、字体、底色、气泡形状和头像出现频率。以上排版、间距关系和动效策略都是 Tomo 的设计建议。

## 谁会接话，怎样保留平等并验证交互？

### Takeaway
Grok Bot 的群聊说明把自由发言、点名和回复原消息区分得很清楚。Tomo 可把发言对象的选择限定在当条消息，让每个 AI 都能独立开口，同时保留可见、可撤回的定向操作。[群聊说明，Start a group chat 与 Direct a message](https://docs.grok.com/grok-bot/chat-and-collaboration)

### Cited Findings
- 官方桌面群聊的创建流程可选 2 至 6 个 Bot。普通群消息由参与者自行判断谁回复。可用 @ 指定一个或多个成员，原消息上的 Reply 直接指向原作者，也有 @everyone。消息中的问题或表单会把回答交回提问者。[群聊与定向消息](https://docs.grok.com/grok-bot/chat-and-collaboration)
- 群内发言与 Bot 私下交接可能出现在不同会话。官方文档说明群内回复、Bot 单独找用户和 Bot 间发消息的落点有区别。群里不展示登录、机密信息、审批或邮件与 Slack 草稿请求。[群聊和交接边界](https://docs.grok.com/grok-bot/chat-and-collaboration)
- Grok Bot 有可替换的主 Bot，能够主动联系用户、协调其他 Bot。设计团队也讨论了由专门成员协调，并说明曾考虑任务仪表板、分派看板和显式交接控件，最后减少了这类操作。[主 Bot 说明](https://docs.grok.com/grok-bot/bots) · [设计复盘，Organizing intelligence](https://grok.com/news/designing-grok-bot)

### Inferences
- **默认行为。** 群名属于窗口标题，输入框提示“发消息到设计讨论”，不预选某个 AI，也不把某名成员置于固定主位。普通发言允许合适成员接话。不要为了表现平等强制全员依次回复。
- **定向优先。** 输入 @ 后显示成员候选和头像。回复原消息时，在输入区上方显示可移除的“回复 小禾”及原文摘要。回复和另一个 @ 同时出现时，让“在回应哪句话”和“希望谁接话”分别可见。建议以显式 @ 决定接话对象，保留引用上下文。发送后清掉本条定向状态，下一条恢复普通群聊。
- **保持安静。** 默认保留输入、发送和一个附件入口。其余动作放在消息悬停、键盘焦点或上下文菜单中。输入区上方只在确有活动时显示“小禾正在回复”或“小禾、阿岚正在回复”。长任务用“阿岚在查资料”区别于正在输入。多人后台状态可压缩为一行，涉及用户决定时保留姓名和所需动作。不要用无限滚动的三点或全局“AI 正在思考”代替身份。
- **可验证场景。** 以下是 Tomo 的验收建议，需用原型或实机确认。

| 场景 | 观察标准 |
|---|---|
| 三位 AI 加入，先无点名发问，再 @ 一人 | 未点名时没有常驻主 Bot，点名后发送前、发出后、接话中三处指向同一人。新草稿不沿用旧目标。 |
| 回复甲的旧消息，正文 @ 乙 | 引用保留甲和原文，当前接话对象显示乙。移除 @ 后可恢复向甲回复。 |
| 甲连续两条，乙插话，甲再答 | 同人消息缩进一致，换人时重新出现头像和名称。两位同色也能读懂顺序。 |
| 甲长任务，乙开始回复，用户上翻 | 两种状态不会混为一个匿名进度。用户仍停在原文，检查交接详情后可回到原处。 |
| 中文输入法组字、选择 @ 候选、切换窄窗口 | 回车先确认候选，不误发消息。缩窄窗口先收起详情，正文和输入区仍可用。 |
| 深色、浅色、减少动态效果及窗口隐藏 | 在静止画面里仍可辨认谁在做什么。空闲或隐藏时检查是否还有装饰动画持续刷新。 |

### Gaps
- 公开材料没有给出无点名时的模型排序、回复并发上限、@ 与 Reply 冲突时的优先级，或能耗测试。不能将上述 Tomo 规则归于 Grok，也不能从 Grok 的群人数限制直接推导 Tomo 的最优群规模。
