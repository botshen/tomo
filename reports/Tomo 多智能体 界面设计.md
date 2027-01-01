# 让 Tomo 群聊看得清、插得上话

Tomo 最值得先打磨的是**一条能看清谁在接话、随时能补充要求的群聊时间线**。建议默认只开会话侧栏和当前群聊，把屏幕留给成员的发言。人和 AI 用同样的署名层级，普通消息由合适的成员接话，点名只影响当条请求。多人同时工作时，界面要说清谁在回应原问题、谁引用了别人的结果、谁正等你决定。工具过程可以收成一行，用户关心的结论、文件和问题留在原文旁。以下依据公开截图、产品文档和部分版本源码提出设计方案，未安装实测各客户端，也未测量 Tomo 的能耗。

## Grok Bot 把成员放在前面，把交接过程收成一行

两张官方桌面图都是**浅色单聊**。在 Mobile Orchestrator 的交接示例里，左栏用搜索、常用头像和分组列表组织成员，选中行铺浅灰底。右侧是白色对话区，用户消息靠右、黑底白字，Bot 回答靠左、浅灰底深字。值得细看的是两段回复之间的空隙。几次跨 Bot 通信只占一行灰字，叠放的小头像和数量交代了参与者，读者可以直接接着看结论。([交接对话原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-mobile-app-development-bots-handoff-chat-a5851460.jpg))

SupportGrok 的退款示例把工单链接放在正文，把需要人决定的两项选择单独成组。绿色背景在窗口外。两图底部都只有一条圆角输入栏，左端加号，右端麦克风。**画面可以说明信息的主次，无法确定群聊排版、悬停行为或深色外观。** 群聊文档另外明确，普通群消息允许成员自行判断是否回应，用户可以点名一人或多人，也可以直接回复原作者。审批、登录和机密信息请求不在群内显示。([退款审批原图](https://media.x.ai/v1/website/grok-bot-guides-grok-bot-for-support-refunds-8e4cb8c6.jpg)) ([群聊与定向回复](https://docs.grok.com/grok-bot/chat-and-collaboration))

Grok 团队用简单轮廓帮助人辨认小头像，把运行状态融入头像动作，也提供可协调其他成员的主 Bot。([设计复盘](https://grok.com/news/designing-grok-bot)) ([主 Bot 说明](https://docs.grok.com/grok-bot/bots)) 建议 Tomo 保留稳定的成员形象和可展开的交接摘要，去掉固定主位和持续动画。两人交换资料后，可以在结论前写「阿岚把测试记录交给了纪宁」，点开看相关消息。交接中出现的分歧、失败或需要人回答的问题应单独保留。

## 并排对照只改变视图，交给同伴复核要带上原文

判断协作关系时，最有用的问题是**纪宁作答时拿到了阿岚的哪条材料**。回答在屏幕上出现得晚，无法证明它读过前一份结果。下表把各产品可核实的交互与 Tomo 的取舍分开。

| 产品与场景 | 公开资料能确认什么 | Tomo 建议采用的做法 |
| --- | --- | --- |
| Talkio 桌面群聊 | 点群标题可查看成员。顺序与并行调用分开处理，生成中会禁用文本框。([群标题](https://github.com/llt22/talkio/blob/v2.16.3/src/components/desktop/DesktopChatPanel.tsx#L436-L505)) ([调度](https://github.com/llt22/talkio/blob/v2.16.3/src/stores/chat-dispatch.ts#L227-L269)) ([输入框](https://github.com/llt22/talkio/blob/v2.16.3/src/components/shared/ChatInput.tsx#L729-L759)) | 从群标题查看成员，生成中保持可写。两人同时回答时，各自保留署名和原位置。 |
| SillyTavern 群聊 | 成员共享群聊历史。单次指定一人回答可以越过通常的发言顺序，甚至点到已静音者。([群聊规则](https://docs.sillytavern.app/usage/core-concepts/groupchats/)) | 分开处理「这次请谁答」和长期参与偏好。点名一次不改变后续讨论的默认安排。 |
| Open WebUI 频道与普通聊天 | 频道里，讨论串中的模型能读到该串近期消息，顶层点名的直接上下文范围更小。普通聊天的比较模式会把选中答案带进下一问。([频道上下文](https://docs.openwebui.com/features/channels/#what-the-model-reads)) ([比较模式](https://docs.openwebui.com/features/chat/#compare-models-side-by-side)) | 显示引用来源。切换对照页只影响阅读，选择「引用到群聊」时才改变下一条消息的依据。 |
| Cherry Studio 对照与预览 | 同一问题可分别发给多个模型，某条回答可开分支。点击产物后，右侧才打开预览和相应工具。([多模型与分支](https://cherryai.com/docs/zh-cn/advanced-basic/chat/model-compare-branches/)) ([产物预览](https://cherryai.com/docs/zh-cn/advanced-basic/chat/artifacts-export/)) | 只在用户选中同题回答时提供对照。宽窗并排，窄窗按姓名切换。缩放、下载留在文件预览里。 |
| LobeHub 群聊与后台任务 | 群管理工具说明区分共享会话的发言和使用独立上下文的后台任务。([工具说明](https://github.com/lobehub/lobehub/blob/canary/packages/builtin-tool-group-management/src/systemRole.ts#L11-L47)) | 后台结果带回来源和所用材料。避免用同一个群名暗示所有任务都读过全部历史。 |

这里将 [Talkio v2.16.3 的 MIT](https://github.com/llt22/talkio/blob/v2.16.3/LICENSE)、[SillyTavern 1.20.2 的 AGPLv3](https://github.com/SillyTavern/SillyTavern/blob/1.20.2/LICENSE) 和 [Cherry Studio v2.2.12 的 AGPLv3](https://github.com/CherryHQ/cherry-studio/blob/v2.2.12/LICENSE) 列为开源样本。Open WebUI 和 LobeHub 分别采用 [Open WebUI License](https://github.com/open-webui/open-webui/blob/main/LICENSE) 与 [LobeHub Community License](https://github.com/lobehub/lobehub/blob/canary/LICENSE)，仅作公开源码对照。Grok Bot 只依据官方产品材料讨论，其他工作台也只比较交互。

## 日常只留两栏，靠署名、留白和输入位置引导视线

Apple 建议侧栏层级保持简单、选中项持续可见，工具栏优先放高频操作。检查器适合展示当前所选对象的详情。([侧栏](https://developer.apple.com/design/human-interface-guidelines/sidebars)) ([列表](https://developer.apple.com/design/human-interface-guidelines/lists-and-tables)) ([工具栏](https://developer.apple.com/design/human-interface-guidelines/toolbars)) ([检查器](https://developer.apple.com/videos/play/wwdc2023/10161/)) 下面是 Tomo 的原型建议，间距和字号需在实际 Mac 上调整。

**从侧栏到标题。** 每行上面是会话名和时间，下面是带发言人的最近一句。当前会话用系统选中底色，未读单独标记。主区标题写「发布讨论 · 4 位成员」，点开才看分工、状态和成员设置。窗口缩窄时先收起详情，再把并排对照改成切换，最后折叠导航。任何一步都保留草稿、当前选中项和阅读位置。

**从名字到正文。** 头像占固定小列，姓名、正文、引用和附件对齐到同一条左边线。人和 AI 使用同样的正文字号，时间退到次要字色。可先试用 28 pt 头像、14 pt 正文，同人连续两条间隔 6 pt，换人时拉开到 16 pt。连续消息省去重复头像，换人、跨日或越过未读线时恢复署名。用轮廓和姓名共同辨认成员，重名才补分工。普通文字直接排在背景上，文件、表格和需要选择的问题才单独成块。

**从输入到发出。** 常驻一个附件入口、一个文本框和发送动作。空群只需一句「直接发消息，或输入 @ 请某位成员回应」。建议引用阿岚时在输入框上方保留「回复阿岚」和原文片段，若正文又点名纪宁，同处说明「群内可见，仅请纪宁回应」。删掉点名就恢复向阿岚回复，发送后清除本次定向。附件旁标出上传失败或接收限制，例如「纪宁无法读取这张图」，让用户先修正。引用、复制、停止等操作可通过右键和键盘找到，悬停只提供快捷入口。

**从工具到结果。** 用户说「查一下登录失败的原因」就能开始，具体调用由成员按需选择。收到工具事件后，在对应署名下显示「阿岚正在查测试记录」。结束后把过程收成「查阅了 3 份记录」，展开再看文件和步骤。失败时保留已完成的部分，把原因和重试入口放在失败步骤旁。这样同一个群既能容纳简短问答，也能追查一项结论用了哪些材料。

## 插话要说明何时生效，待答复要能回到原问题

Eta 的群聊把多名接收者放在输入区附近，右侧集中展示任务、产物和成员。产品区分本轮追加指导与下一轮排队。([群聊原图](https://raw.githubusercontent.com/0xfe-project/eta/main/public/screenshot-war-room.png)) ([运行中追加与排队](https://github.com/0xfe-project/eta#multi-agent-war-rooms)) Tomo 可以借用这一区分，把常驻的全员按钮和成员面板收进点名候选与群详情。**输入框一直可写，消息何时进入任务则以工具回执为准。**

例如，阿岚在跑测试，纪宁在写说明。用户插话「@阿岚 先只跑登录用例」。若工具支持本轮追加，先显示「正在发给阿岚」，确认本轮已采纳后改成「阿岚本轮只跑登录用例」。只能排队时写「待发送给阿岚 · 下一轮」，允许编辑和撤回。若只是发进群里，则写「已发到群聊，当前测试未收到补充」。用户说「停掉阿岚这次测试」时，保留纪宁的工作，分别显示「已请求停止」和确认后的「已停止」。工具做不到的操作应直接说明，原文留在输入区供修改。

并行工作台还揭示了容易混淆的三件事。cmux 记录了查看工作区时，尚未聚焦的另一窗格通知也可能被撤回。Tern 让待处理问题停留到解决，可以就地回答或回到来源。OpenFactory 对长时间无更新的任务，只报告上次动作和沉默时长。([cmux 通知策略](https://github.com/manaflow-ai/cmux/blob/main/docs/notifications.md#L114-L135)) ([Tern 待处理请求](https://github.com/stencil-hq/tern/blob/main/docs/src/guide/agents.md#L136-L166)) ([OpenFactory 状态判断](https://github.com/AgentlyLabs/OpenFactory/blob/v1.33.0/docs/good-to-know.md#L138-L149))

据此建议 Tomo 仅在有事时显示**「待我答复 2 项」**。按有效请求计数，先列等得最久的问题。查看原文可消未读，只有答复生效、请求撤销或失效才减少待答复数。「纪宁在等阿岚的测试结果」不计入其中。打开问题时保留来源会话、成员和本次任务，回复前再次检查问题是否有效。用户正在输入时，新问题不抢焦点。需要授权时只在相应请求旁写清动作、对象和范围，提供「允许本次」与「拒绝」，敏感内容留在受限视图。

## 用一场会被打断的讨论验收，再测窗口空闲时的开销

建议先用同一段示例对话比较当前界面和原型，记录误发、误停、漏答、找回原文所需时间及草稿丢失情况。下列均为**待验证的验收条件**。

| 操作 | 应当观察到的结果 |
| --- | --- |
| 让两位使用相同模型的成员先后发言，引用甲的第二段并点名乙 | 灰度下仍能区分成员。键盘能完成点名，中文输入法按回车先确认候选。实际送给乙的内容含指定引用，下一条恢复普通群聊。 |
| 两路同时输出时，上翻选中文字、插话、单独停止一路 | 选区和阅读段落稳定，新内容只提示「下方有更新」。插话的生效轮次可查，停止和重试只影响目标成员。 |
| 输入中收到两个问题和一个完成通知，先查看其中一个问题 | 光标保持原位，待答复仍为两项。问题在别处撤回后，旧回复不会发到新任务。按 Esc 返回原草稿。 |
| 打开文件、缩窄窗口、放大文字并切换明暗外观 | 仍能读到收件人、问题与操作范围。关闭预览回到原消息。VoiceOver 能读出发言人、引用和关键状态变化，避免逐字播报。 |

无障碍测试建议覆盖文字放大到 200%、普通小字对比度至少 4.5∶1，以及系统「减弱动态效果」。([Apple 辅助功能指南](https://developer.apple.com/design/human-interface-guidelines/accessibility)) ([AppKit 动效偏好](https://developer.apple.com/documentation/appkit/nsworkspace/accessibilitydisplayshouldreducemotion)) 能耗方面，Apple 的归档指南建议减少定时器，并按窗口是否真正可见调整绘制。([减少定时器](https://developer.apple.com/library/archive/documentation/Performance/Conceptual/power_efficiency_guidelines_osx/Timers.html)) ([窗口可见性](https://developer.apple.com/library/archive/documentation/Performance/Conceptual/power_efficiency_guidelines_osx/WorkWhenVisible.html))

建议在同一台 Mac 上固定窗口大小，给改版前后各回放相同记录。空闲、单路输出、八路输出、八路输出但窗口完全被遮挡，各先测 60 秒。比较 CPU 唤醒次数、界面刷新次数、可取得的 GPU 时间和关键提示延迟。只合并同一消息的连续绘制，问题和错误立即更新。窗口仍可见时继续显示进展，完全遮挡后暂停展示用刷新，后台工作和结果保存照常进行。恢复时核对消息无遗漏、无重复。**八路和 60 秒是建议的测试条件，节能幅度仍须实测。**

## 结论

第一轮原型最值得观察的时刻，是用户说完「先只跑登录用例」之后。若他还得打开日志才知道谁收到了、这轮是否会改，就应先改进消息旁的反馈。若他能立即继续读纪宁的说明，等阿岚确实需要决定时再回到原问题，这套界面就有了判断下一项改动是否值得的标准。

## 本轮在 Tomo 上的验证

上面的调研描述了候选方案。实际实现保留了群聊里连续追问同一人的习惯，并把多路对照放在按需打开的分栏里。

| 使用场景 | 已实现的选择与验证 |
| --- | --- |
| 认出同伴 | 群聊显示组合头像和成员数。更换接话人不改变群头像。侧栏、标题、选人和每条回复使用一致的成员形象。 |
| 插话和点名 | 从当前会话的输入框直接发送，按消息查看实际送达情况。用键盘选两名成员时确认只更新草稿。向实际测试群发送 `@所有人` 后，Gemini 和 DeepSeek 各回复一次，逐人回执与后端任务匹配。 |
| 交给同伴 | 让一位成员看文本、另一位看图片。两人各拿一份原件，在不导入聊天历史的条件下独立回答。两份答复都回到发起人，发起人接续一次。分栏可查看三份对话、单独输入并返回。 |
| 读长对话 | 任务摘要、附件预览和历史按需展开。上屏的正文、成员与输入区优先保留，低频操作放在标题旁的菜单中。窄栏、暗色、失败和后台恢复用本地模拟数据复测。 |
| 等候和持续输出 | 静止等待时只更新必要的计时和状态，八路同时输出时合并正文刷新。CPU 和帧率有对照数据。尚未取得可归因到 Tomo 进程的 GPU 占用率。 |

完整交互说明见[协作使用指南](../docs/COLLABORATION.md)，性能数据见[复测记录](../docs/PERFORMANCE.md)。前文关于误发率、真实用户理解时间、VoiceOver 和 200% 文字缩放的建议仍需专门验证。
