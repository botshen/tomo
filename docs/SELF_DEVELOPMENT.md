# 用 Tomo 开发自己

把工作版的会话目录设为 Tomo 源码根目录。AI 可以在这里改代码、跑后台测试，需要看界面时再打开 **Tomo Dev**。开发期间不需要切分支。并行修改同一个文件仍然要协调，独立编程副本只包含选定提交的内容。

| | 工作版 | 开发版 |
| --- | --- | --- |
| 服务端口 | 4789 | 4790 |
| 会话、模型和项目权限 | `~/.tomo` | `~/.tomo-dev` |
| 可执行文件、私有控制通道和日志 | `~/.tomo-runtime/work` | `~/.tomo-runtime/dev` |
| 界面 | 已打包的 Tomo.app | Dev.tsx，标题 Tomo Dev，侧栏 DEV，热更新端口 18790 |

工作版从独立构建目录加载。开发版直接读取当前仓库，不会替换工作版进程旁的 CLI。两个服务分别启动并在关窗后继续运行。退出系统或重启电脑后用下列 start 命令重新启动。

## 日常开发

在仓库根目录执行以下命令。开发命令按需从源码构建 `bin/control/tomo`。工作版和开发版的终端默认连接各自的服务。要在普通终端中操作开发版，用 `dev exec` 明确指定目标。

```sh
./scripts/tomo dev start
```

默认启动服务并打开开发窗口，窗口就绪后命令返回。重复执行会复用服务和已有窗口。只要服务时加 `--headless`。需要跟踪前端日志时用 `./scripts/dev.sh` 或 `./scripts/tomo dev start --foreground`。NSH 提示更新时按 ⌘R，重载前请处理未发送的草稿和附件。后端重启会保留窗口内的草稿，前端重载会重新创建窗口状态。

```sh
./scripts/tomo dev status
./scripts/tomo dev exec ls
./scripts/tomo dev test
./scripts/tomo dev restart --wait 30s
./scripts/tomo dev logs
./scripts/tomo dev stop
```

- `test` 复制当前 `core/` 和 `app/`，包括未提交的新文件。复制后再校验一次，源文件在复制期间发生改变时会退出。Go vet、竞争检测、NSH 类型检查和无头测试都在临时副本中运行。记下输出的 `Testing work source`。在已登录的 macOS 桌面上，`./scripts/tomo dev test --native` 包含以上检查，并在同一份副本中加跑屏幕外的原生回归。
- 改 Go 后运行 `restart`。先构建、再等空闲、再切换。界面会自动重连。从工作版或外部终端执行时，没有 `--wait` 且服务忙碌会直接返回，超时不会强杀。正在执行、等人回复、独立提醒检查、活跃终端、处理中写入和存储异常都会阻止替换。请先结束空闲的交互终端。停止服务会丢失内存中的终端缓冲区。
- 在开发版自己的任务中执行 `./scripts/tomo dev restart` 时，构建成功后会提示等待切换。让 AI 完成本轮回复，关闭仍在运行的交互终端。独立进程会等开发版空闲后再重启，默认最多等两分钟，`--wait` 可指定等待时间。超时不会强杀。用 `./scripts/tomo dev status` 核对实际运行版本。
- 可以在开发版单独配置模型。要复制本机模型和成员，先确认开发版是可信的、已停止且没有配置和会话，再运行 `./scripts/tomo dev import --models`。这会复制 `config.json` 和 `agents.json`，包括明文密钥和角色说明。不会复制聊天、附件、项目授权或终端会话。
- 数据目录锁、固定端口和私有控制通道用于防止误操作。不同实例仍以同一个系统用户运行，全权限模型依然可以访问其他文件。不要把它当作安全沙箱。
- 建议提示词为“修改当前目录中的代码，保留工作版运行。用 `./scripts/tomo dev test --native` 在后台验证，不操作我的桌面、提交代码或切换工作版。”

## 不打扰当前桌面的测试

日常回归直接运行下面任一条，不需要先启动客户端。

| 目标 | 命令 | 范围 |
| --- | --- | --- |
| 快速检查 | `./scripts/tomo dev test` | Go 和 NSH 逻辑、布局、模拟交互 |
| macOS 原生回归 | `./scripts/tomo dev test --native` | 包含快速检查，再用 AppKit 离屏验证原生输入、窗口、布局和绘制 |
| 渲染频率 | `./scripts/perf-wait.sh --stream 25` | 仅在临时副本打开性能计数器，详见[性能测试](PERFORMANCE.md) |

`--native` 使用 `nsh test --offline --target macos --headless`。在已登录的 macOS 会话中，测试窗口、菜单和对话框不出现在桌面上。NSH 不支持该参数时，测试直接报错。仅传 `--target macos` 仍会显示窗口。`dev start --headless` 只启动 Go 服务，无法测试 UI。

需要连真实 Go 服务分步验证时，给测试实例分配独立数据目录、服务端口和空闲的 NSH 端口。确认测试副本指向该服务后，用 `nsh run Dev.tsx --offline --target macos --headless --port <测试端口>` 启动，在同一副本通过 `nsh test --attach=<测试端口>` 操作。`--attach` 会直接修改目标会话的界面状态，显式指定测试端口，避免连接到正在使用的客户端。结束后关闭该实例和测试服务。

离屏测试可以保存截图、检查窗口焦点、模拟粘贴和文件选择。真实输入法候选窗、跨应用拖放、系统权限弹框、全屏与多显示器切换、桌面合成开销需要另外验证。优先使用独立测试桌面。对当前桌面做前台操作时，先和使用者约好时间。

参考 [NSH 测试与离屏运行](https://nsh.dev/docs/testing-and-trace/)和 [NSH 命令行参数](https://nsh.dev/docs/cli/)。

## 安装、升级与回滚（macOS）

```sh
./scripts/tomo dev build
./scripts/tomo work status
```

`build` 在单独目录生成候选版本，工作版保持运行。核对输出的 `source` 和 `test` 打印的 12 位源码指纹。两者不一致说明验收和打包使用了不同的前后端源码，请用同一份源码重新测试和构建。`work status` 同时显示已启用和候选版本的指纹。

首次迁移若提示端口被非托管服务占用，请先确认是不是原来的工作版。等旧任务结束，保留所需草稿和终端输出后再退出旧启动脚本。控制器不会停止旧进程，也不会按端口查杀进程。

验收后，在工作版本身以外的终端执行下列命令。工作版里正在运行的终端也属于活跃工作。

```sh
./scripts/tomo dev promote --confirm --wait 1m
./scripts/tomo work start
```

切换前关闭旧工作版窗口，避免继续使用旧前端。升级会切换后台和下次打开的应用，已开窗口不会被强制关闭。服务必须通过私有通道身份检查和 HTTP 健康检查，才能记录新版本。若候选程序退出或检查失败且可以安全停止，会尝试重启原版本。无法确认归属、存储损坏或有未完成任务时，先看 `work status` 与 `work logs`。不要手动删除锁或控制通道。

```sh
./scripts/tomo dev rollback --confirm
./scripts/tomo work start
```

回滚恢复上个可执行版本，保留现有数据，不撤销代码或对话。更改存储格式前另行备份并验证向下兼容。`./scripts/tomo work stop` 可以停止空闲的工作版服务。

安装后，即使仓库暂时无法编译，仍能在其他目录启动已安装的工作版。

```sh
~/.tomo-runtime/work/current/tomo work start
```
