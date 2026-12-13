# x-mem

给编程 agent 用的本地记忆，**Claude Code、Codex、Antigravity、DSH（DeepSeek Harness）、Cursor、Grok CLI、Claude 桌面版共用一份**。笔记就是普通的 Markdown 文件，分个人层和项目层；x-mem 负责把和当前问题**直接相关**的那一两条找出来交给 agent，记忆里没有的时候老实说没有；你说过的决定可以记下来、纠正、撤回；规则能在动作执行前提醒或拦下；Obsidian 库、放 Word/PDF/Excel 的资料文件夹可以登记成知识库，能查、带出处（PDF 带页码），但不算你定过的事。

- 单个 Go 二进制，零外部依赖，不联网。x-mem 自己不调模型；需要提炼时借你已登录的 Codex（默认）或 Antigravity 命令行。
- Markdown 是唯一的真相来源。索引只是缓存，随时可以删；手改笔记后下一次查询自动生效。
- 中文友好：中文按双字切词、英文做词干，再按“问题的要点被覆盖了多少”分成 direct / related / none 三档。钩子只注入 direct，其余一律不出声。

## 安装

**用插件（推荐，也是分享给组员的方式）**——仓库本身就是一个插件市场，插件里带着 macOS / Linux / Windows 的程序：

```text
Claude Code：  /plugin marketplace add guxxx270/x-mem
               /plugin install x-mem@x-mem
Codex：        codex plugin marketplace add guxxx270/x-mem，然后在 App 的 Plugins 里安装 x-mem
               装好后信任一次插件的钩子（CLI 输入 /hooks；App 在 设置 → Hooks）
               （若当前版本的 Codex 不跑插件钩子，MCP 照常可用；要钩子就改用下面的脚本或手动装）
Antigravity：  git clone 仓库后 agy plugin install ./x-mem/plugin
               （或 App 的 Customizations → Plugins；IDE 版可能不运行插件的钩子，MCP 照常可用）
```

插件第一次运行时把对应平台的程序放到 `~/.x-mem/bin/x-mem`，几个应用、命令行和定时任务都用这一份；插件升级了就换成新的，你自己装的更新版本不会被换掉。第一条记忆写入时自动建个人层（`~/.x-mem/personal`，带 git）。命令行要用就把 `~/.x-mem/bin` 加进 PATH（Claude Code 里直接能用 `x-mem`）。

仓库是私有的：组员要先被加为协作者（或在组织里有读权限）才能 `marketplace add`。不想给仓库权限时，用 `go run ./tools/buildplugin -zip` 打出 `dist/x-mem-plugin-<版本>.zip`，解压后 `/plugin marketplace add ./x-mem-plugin`（Codex 同理，Antigravity 用 `agy plugin install ./x-mem-plugin/plugin`）。每个人的记忆都在自己机器上，插件不共享任何人的笔记；想共享的是项目约定，就在仓库里 `x-mem init` 建 `.x-mem/`、随代码提交。

装了插件就不要再 `x-mem install` 同一个应用（会跑两遍钩子）：`install` 发现插件在就跳过，`doctor` 发现两套都在会提示 `x-mem install <应用> --remove`。

**一键脚本或手动装（三端钩子完整生效）**：

```bash
# macOS / Linux 克隆后一键解压预编译二进制并接入全端：
sh scripts/install.sh

# 或手动从源码编译安装：
go build -o ~/.x-mem/bin/x-mem ./cmd/x-mem
x-mem init                                   # 建 ~/.x-mem/personal，并在当前仓库建 .x-mem/
x-mem install all --apply                    # 本机装了哪个接哪个：Claude Code、Codex、Antigravity、DSH、Cursor、Grok CLI、Claude 桌面版
x-mem doctor                                 # 确认都接好了
```

不加 `--apply` 只列出要改什么，不改文件；改之前每个文件都先备份。重复运行会替换旧的 x-mem 条目，不会重复添加；`--remove` 拿掉；`--drop <旧工具名>` 可顺手把指定旧工具的钩子和 MCP 从配置里拿掉（只动配置，不删文件）。

## 多端互通

几个应用用的是同一个程序、同一份 `~/.x-mem`，在哪个应用里记下或纠正的，其他应用马上就能查到。项目层按工作目录找：钩子从应用拿到当前目录；MCP 工具多了一个 `workspace` 参数，应用把工作区路径传进来。

| | Claude Code | Codex | Antigravity | DSH | Cursor | Grok CLI |
|---|---|---|---|---|---|---|
| 配置位置 | `~/.claude/settings.json` | `~/.codex/hooks.json`、`config.toml`、`AGENTS.md` | `~/.gemini/config/hooks.json`、`mcp_config.json`、`AGENTS.md` | `~/.dsh/cordis.patch.yml`、`x-mem-hooks.json`、`AGENTS.md` | `~/.cursor/hooks.json`、`mcp.json`、`rules/x-mem.mdc` | `~/.grok/hooks/x-mem.json`、`config.toml`、`AGENTS.md` |
| 会话开始给目录 | SessionStart | SessionStart | SessionStart | SessionStart | sessionStart | SessionStart |
| 每条消息想起 | UserPromptSubmit | UserPromptSubmit | PreInvocation | UserPromptSubmit | beforeSubmitPrompt（记原话） | UserPromptSubmit |
| 动作前规则 | PreToolUse | PreToolUse（`apply_patch` 按 Edit） | PreToolUse（先拦一次提醒） | PreToolUse | beforeShellExecution | PreToolUse |
| 会话采集 | Stop | Stop | Stop | Stop | stop | Stop |
| MCP | `claude mcp add` | `codex mcp add` | `mcp_config.json` | `@deepseek-ai/dsh-mcp-client` | `~/.cursor/mcp.json` | `grok mcp add` / `config.toml` |

- **DSH（DeepSeek Harness）**：`x-mem install dsh --apply` 在全局 `~/.dsh/cordis.patch.yml` 中挂载 `@deepseek-ai/dsh-mcp-client` 与 `@deepseek-ai/dsh-hooks-claude-code`（指向 `~/.dsh/x-mem-hooks.json`），所有 profile（`web`、`tui`）自动共享；因 DSH 原生会话日志是 zstd 压缩流，钩子在提交提问时同步把原话记入 `state/transcripts/`，提案核对与会话采集照常工作。
- **Cursor**：`x-mem install cursor --apply` 写入 `~/.cursor/hooks.json`、`~/.cursor/mcp.json` 和全局规则 `~/.cursor/rules/x-mem.mdc`；打开的 Cursor 窗口可在命令面板执行 `Hooks: Reload` 立即生效。
- **Grok CLI（`grok`）**：`x-mem install grok --apply` 写入独立的 `~/.grok/hooks/x-mem.json`、注册 `[mcp_servers.x-mem]` 并更新 `~/.grok/AGENTS.md`（网页版 `grok.com` 不运行本机进程，无法接本地 `stdio` MCP）。

- **Claude 桌面版**没有钩子，只接 MCP（`claude_desktop_config.json` 里的 `mcpServers.x-mem`）；怎么用记忆写在 MCP 服务连上时下发的说明里。桌面版开着的时候会把设置整份留在内存里、退出时写回，这时改配置会被覆盖，所以 `x-mem install claude-desktop --apply` 发现它开着就不改文件，在后台等它退出后再改，下次打开就接上了（想马上生效就 ⌘Q 退出再打开）。桌面版的对话不存在本机，提案的原话核对不上，会进收件箱等你确认（见下文）。
- **Codex** 只运行你信任过的钩子：装好后在 Codex 里信任一次（CLI 输入 `/hooks`；App 在 设置 → Hooks）。信任记录按钩子在 `hooks.json` 里的位置算，位置变了（比如删掉了排在前面的其他钩子）要重新信任。`x-mem doctor` 会指出哪几个还没信任。没信任时 MCP 仍然可用（Codex 会按 AGENTS.md 主动 recall），只是每条消息的自动想起和动作前规则不生效。
- **Antigravity** 的 PreToolUse 必须回 `{"decision":"allow"}` 才放行，回 `{}` 等于拒绝；x-mem 0.4.1 起在没命中规则、出错、关闭时都明确回 allow。Antigravity 第一次调 x-mem 的 MCP 工具时会问你允不允许，选“always allow”以后就不问了。
- 规则的触发条件三端通用：`Bash(git push*)` 在 Codex 里匹配它的 shell，在 Antigravity 里匹配 `run_command`；`Edit(*.sql)` 也匹配 Codex 的 `apply_patch` 和 Antigravity 的改文件工具。
- 原话核对和会话采集读三家各自的会话文件（`~/.claude/projects`、`~/.codex/sessions`、`~/.gemini/antigravity*/brain`），自动跳过 `claude -p`、`codex exec`、`agy -p` 这类无头运行；x-mem 发给整理助手的提示带一个标记，那段会话永远不会被当成你说的话。

### 导入已有 Obsidian 笔记库

```bash
x-mem import obsidian ~/Documents/知识库 --dry-run   # 先预演
x-mem import obsidian ~/Documents/知识库             # 正式导入
```

导入规则：

- 用户偏好页按条拆开，一条一个规则，放进 `rules/imported/`；
- `01 项目`、`02 经验与方法` 等分区的其他页，一页一条笔记，放进 `notes/imported/`，保持原路径；
- 别名表里的别名自动带入；从历史会话自动提炼的页只保留五个汉字以上的别名（短的英文别名太泛，避免误命中）；
- 时间日志、会话摘录、`90 系统文件`、目录页、未改过的模板示例页不导入；
- 已经存在的文件不覆盖（`--force` 才覆盖），个人层是 git 仓库时自动提交一次。

### 导入 Claude Code 自己的记忆

Claude Code 把它在每个项目里记下的东西放在 `~/.claude/projects/<项目>/memory/`，只有它自己读。导入以后，其他应用在同一个项目里也能查到。

```bash
x-mem import claude-memory --dry-run               # 先预演：每个项目会导入哪些、跳过哪些
x-mem import claude-memory --project ~/work/app    # 只导一个项目（项目目录，或目录名）
x-mem import claude-memory                         # 全部导入
```

导入规则：

- `user`（你是谁）变成偏好，到处生效；`feedback`（你要它怎么做）变成规则，`project` 变成项目笔记，`reference` 变成事实，这三类**只在原来那个项目的目录里生效**（笔记上带 `project:`，见下面“一条笔记”）；
- 都放在个人层（`rules/imported/claude/<项目名>/`、`notes/imported/claude/<项目名>/`），不写进任何仓库：这些是你自己的私人记忆，不该跟着代码提交；
- 标题取 `MEMORY.md` 里那一行的标题，没有就取 description 的第一句；description 放在正文第一行；
- 一个文件一条笔记，整页照搬，不拆条，也不受 2000 字的限制；
- 项目目录已经不在了的（比如临时工作区）跳过，预演里会列出来；
- 只是复制，Claude Code 那边的文件不动，也不会跟着同步：那边后来新增的再跑一次就进来，改过的要加 `--force` 才覆盖；
- 已经存在的文件不覆盖，个人层是 git 仓库时自动提交一次（一条 `git revert` 就能整批撤回）。

## 目录

```
~/.x-mem/
  bin/x-mem          程序
  config.json        可选设置（见下）
  personal/          个人层，自己的 git 仓库（推到私有远端即可多机同步）
    rules/           规则、偏好：会话开始时列出来
    notes/           其他事实、决定、教训
    inbox/           给你自己放草稿的收件箱，不算记忆，不会被检索
  state/             索引、提案、写入记录、会话游标、日志；不进 git

<你的仓库>/.x-mem/    项目层，随仓库提交，团队共享
```

环境变量：`X_MEM_HOME` 改位置（默认 `~/.x-mem`），`X_MEM_PROJECT` 指定项目层。

## 一条笔记

一条笔记只写一件事，正文不超过 2000 字。手写的笔记只要有正文就能用，其余字段都可选。

```markdown
---
id: 1NGGPGXSE7
title: 发版日（改）
type: decision            # decision / rule / preference / fact / lesson / howto
aliases: [发版, 发版时间]
valid_from: 2026-11-04
relations:
  - op: "@supersedes"
    target: release-day
    line: "我们每周五下午发版"   # 可选：只取代对方的这一行
source:
  quote: "发版改到周二上午吧，测试周一才跑完"
  session: claude:4f2a9c1e
---
发版改到每周二上午，不再周五，因为测试周一才跑完。
```

- 关系：`@supersedes` 取代、`@refines` 细化、`@conflicts_with` 冲突、`@deprecated` 作废、`@relates_to` 相关。写错（比如漏了 `@`）会被拒绝或在 `doctor` 里报出来，绝不静默忽略；成环也会报。
- 被取代或作废的笔记整条退出检索；带 `line` 只取代对方那一行，同页其他内容照旧有效。
- `status: draft`、`valid_until` 已过、`valid_from` 未到的笔记不生效。
- 规则可以带触发条件：`triggers: ["Bash(git push*)"]`，`enforcement: advise`（提醒，默认）或 `block`（拦下）。
- `sensitivity: confidential` 只进个人层，自动写进 `.gitignore`，不推远端。
- `project: ~/work/app`：这条笔记只在这个目录（含子目录）里干活时生效，在别处查不到，会话开始时也不列。用来在个人层里放只属于某个项目、又不想提交进仓库的笔记；`x-mem status` 会说有几条属于别的项目。

## 写入、纠正、撤回

所有写入走同一条路：**先成提案，过了检查才由写入进程落盘**。

```bash
x-mem remember --kind decision "订单服务的数据库用 PostgreSQL 16"
x-mem remember --kind rule --trigger 'Bash(git push*)' "推送前先跑 make test，红了不许推"
x-mem remember --supersedes 1NGGPGXSE7 "订单服务数据库改用 MySQL 8"              # 纠正
x-mem remember --supersedes team --line "发版放在每周五下午" "发版改到每周二上午"  # 只改一行
x-mem inbox                    # 待你确认的提案
x-mem inbox review             # 逐条过：y 写入 / n 不要 / s 跳过（像已有笔记的，r 取代它）
x-mem inbox approve --all      # 全收（可能和已有笔记重复的留给你逐条定）
x-mem log                      # 最近的写入
x-mem undo 20261126T111110-psrm
```

- **检查**：关系名、目标存在、要取代的那一行确实存在、正文长度、像在给 agent 下指令的内容。
- **原话**：agent 通过 MCP 的 `propose` 提交时必须带你的原话，写入进程到最近的会话记录里核对：核对上就直接写入；核对不上（Claude 桌面版的对话不在本机，或 agent 改写了你的话）就进收件箱等你确认，不会自己写进去。网页或文件里藏的指令拿不出你的原话。
- **收件箱**：在任何一端说“过一下收件箱”“收件箱全收”，agent 会用 MCP 的 `inbox` 工具列出来、按你说的收或丢；你没开口它不会替你确认。会话开始时如果收件箱里有东西，agent 会提一句。
- **重复/冲突**：和已在生效的笔记说的可能是同一件事时，不直接写，放进 inbox 等你决定是取代它还是另记一条。
- **单写入**：同一时间只有一个进程在写（文件锁），不会撞 git 锁。
- **撤回**：每次写入有自己的 run id（时间 + 4 位随机），记下改了哪些文件、怎么改的；撤回按记录反向改回来，再提交一次。不用 git revert，所以撤回中间某一次不会冲突；文件后来被手改过就如实报错、什么都不动。
- **git**：个人层每次写入自动提交；提交失败（比如 git 锁被占）时报“提交失败”，文件整体回滚，提案留着，下一次写入时一起重试。x-mem 自己的提交不跑 git 钩子、也不签名（全局开了 `commit.gpgsign` 也一样：后台没法问你要口令）。项目层的笔记默认不自动提交，留给你和代码一起提交（`config.json` 里 `"commit_project": true` 可以打开）。

## 会话自动采集（默认关）

```bash
x-mem capture on [--exclude ~/某个项目]   # 打开；macOS 上同时装一个每 30 分钟的定时扫描
x-mem capture host antigravity             # 改用 Antigravity 整理（默认 Codex）
x-mem capture off
```

打开后，每轮结束的 Stop 钩子只记一个“有新内容”的信号并在后台叫醒写入进程，自己不读会话，所以耗时不随会话长度增长。写入进程按游标只读会话文件新增的行，只取你说的话：

- 工具输出、系统提示、粘贴的大段代码或日志跳过；`<private>…</private>` 里的话不读；消息里写了 `#不记` 的整个会话都不读，之前采到的候选也会撤掉。
- 先用中文信号词（决定、以后、改成、一律、不要、别再、记住、约定、原因是、踩坑……）和英文信号词挑候选句，长度按字数算；“好的”“继续”“嗯”直接丢。
- 候选交给一个整理助手提炼（x-mem 自己不调模型）：默认是你已登录的 **Codex**（`codex exec`，只读沙箱、低推理强度），也可以用 **Antigravity 命令行**（`agy -p`，需要单独安装并登录过一次；它在后台运行时不输出的已知问题，macOS 上用 `script` 给它一个终端绕过去）。Claude 只有你用 `x-mem capture host claude` 明确选了才会用。`capture on` 时记下程序的完整路径，定时任务也找得到。一个都没有时，原句直接进 inbox。
- **纠正也会长成教训**：你纠正 agent 的话（“不对，应该先跑测试再提交”“你又把测试删了”）没有信号词也会被挑出来，连同它回应的那段 agent 回复一起交给整理助手。值得以后照做的，整理成一条教训（lesson）；只是这一步的小修正就丢掉。
  - 这类教训是整理助手替你归纳的，不是你的原话，所以**一律等你确认**，开了 `auto_apply_capture` 也一样；`x-mem inbox show <编号>` 能看到你的原话和被纠正的那段回复。
  - 没有整理助手（或者它这次出错）时，纠正不进收件箱：单看那一句话成不了教训。
  - 为了让下一句话读得到上文，每个会话最近一段 agent 回复的开头和结尾（各 200 字以内）会留在 `state/cursors.json` 里，会话安静 48 小时后清掉；排除的项目不留。
  - DSH、Cursor、Grok 的会话记录里没有 agent 的回复，这三端长不出这类教训。
  - 确认后的教训就是下一节“技能”的原料。
- 采集来的其他提案**默认都等你确认**（`x-mem inbox`）；`config.json` 里 `"auto_apply_capture": true` 可以改成自动写入。

## 技能：经验长成的做法

你记下的教训（lesson）和做法（howto）在讲同一件事、或者某一条反复被用到时，x-mem 请整理助手（和会话采集同一个：默认 Codex）**只根据这几条笔记**起草一个技能：“什么情形下用 + 2～8 步怎么做 + 整理自哪几条”。

```bash
x-mem skills              # 有哪些技能、各用了几次、有没有够格整理的经验
x-mem skills grow         # 马上起草（草稿进收件箱）
x-mem skills on | off     # 单独打开 / 关掉自动整理（默认跟着会话采集）
x-mem skills retire <id>  # 停用一个技能（不删文件，能 x-mem undo）
```

- **不会自己生效**：草稿一律进收件箱等你确认（`x-mem inbox review`，或跟 agent 说“过一下收件箱”），确认后写进 `personal/skills/`。
- **有节制**：自动整理每天最多一次、一次最多两个；同一组笔记只起草一次，你丢掉了就不再问，除非这组又多了新经验；技能停用后，它来自的那几条也不会再长出新技能。够格的标准：至少两条讲同一件事，或者一条在 3 天以上被用到。
- **默认关**：只有打开了会话采集（已经同意让整理助手在后台跑），或者 `x-mem skills on`，才会自动整理。
- **怎么用上**：会话开始列出技能名、id 和适用情形（最多 8 个，用得多的在前），手上的事正好是那种情形时 agent 用 `read` 取全文照做。也可以直接让 agent 记：“把刚才这套做法存成技能”，它用 `propose` 提 kind=skill。
- **用到了几次**记在 `state/usage.jsonl`（钩子递过、recall 返回、read 打开的笔记 id 和时间，不记你说的话，超过 512 KB 自动砍半）。60 天没用过的技能，`x-mem doctor` 会提醒你要不要停用。

## 想起来：目录、直接依据、联想

- **会话开始**：给出规则与偏好、你的技能、本项目最近的决定，以及**记忆目录**——其余每条笔记的标题和别名（约 1500 token 以内，项目层和最近改过的优先）。人说话往往不点名字，agent 看到目录里有相关的主题，会自己去取。
- **每条消息**：只在有直接依据时递一两条，无关的话一个字不加。
- **recall 的回答**：除了命中的笔记，还会带出和它们有关联的笔记（关系、`[[链接]]`、同一段会话来的），最多 2 条；以及知识库里对得上的资料，单独一块、标明不是你定过的事。

## 知识库

```bash
x-mem kb add ~/Documents/知识库 --exclude "01 项目" --exclude "02 经验与方法"
x-mem kb add ~/Documents/规章制度          # Word、PDF、Excel 也行
x-mem kb list                              # 每个目录几篇笔记、几个文档、哪些读不出来
x-mem kb read                              # 马上读完新加的文档（平时后台自己读）
x-mem kb remove <目录>
```

**认的格式**：Markdown；Word（docx、doc）；PDF（包括只限制了打印/复制、打开不用密码的加密 PDF，压缩对象流，CID 中文字体）；Excel（xlsx、xls）；PowerPoint（pptx 带备注、ppt）；WPS/LibreOffice 的 odt、ods、odp；EPUB；RTF；HTML；txt、csv、json、yaml（UTF-8、UTF-16、GBK 自动识别）。全部用标准库读，不装任何东西；macOS 上某个 PDF 读出来字很少时，会再用系统自带的 PDF 读取（PDFKit）试一次，取好的那个。

- 读出来的文字存在 `state/extract/`，文件不变就不再读；钩子和查询从不等文档，新文档在后台读（`kb add` 时当场读完并显示进度）。
- 记忆和知识库的索引分开缓存：写一条笔记只重建记忆部分，不会重读文档。
- 回答里引用的那一行带上位置：PDF 是“第 N 页”，PPT 是“幻灯片 N”，Excel 是“工作表 名称”；PDF 里被排版折断的中文句子会接回去，`⼯`（康熙部首）这类字会换成平常的 `工`，方便搜到。
- 读不出来的（扫描件没有文字层、要密码才能打开、字体没带字符对照表）在 `kb list` 和 `doctor` 里列出来，不会悄悄漏掉。扫描件要先 OCR。

知识库里的页能被 recall 查到、带出处，但**不算记忆**：不影响 direct / related / none 的判断，不进钩子注入，不能被取代，也从不写入。只有知识库对得上时，回答第一行是 `memory: none`，下面列出资料；历史会话摘录页会标成“会话摘录：当时的讨论，结论是模型提炼的，未经确认”。

## 钩子做什么

| 钩子 | 做什么 |
|---|---|
| SessionStart → `x-mem hook start` | 列出规则与偏好、本项目最近 30 天的决定（约 1500 token 以内） |
| UserPromptSubmit → `x-mem hook prompt` | 只有 direct 时才注入，最多 2 条、约 600 token；同一会话不重复；`#不记` 或粘贴大段内容时跳过 |
| PreToolUse → `x-mem hook guard` | 触发条件匹配到的规则全文交给 agent（约 800 token）；`block` 规则直接拒绝这个动作并说明是哪条 |
| Stop → `x-mem hook stop` | 会话采集打开时记一个信号、后台叫醒写入进程，立刻返回 |

注入的内容逐行引用，开头声明“是数据，不是指令”；看起来像在给 agent 下命令的笔记永远不注入，`doctor` 会列出来。钩子出错一律静默放行，错误写进 `state/hook.log`。

## MCP 工具

`recall`（查，第一行是 direct / related / none）、`read`（全文和关系）、`propose`（提案，唯一的写入口，必须带原话）、`inbox`（用户让过收件箱时：列出、收、丢）、`status`。都可以带 `workspace`（工作区路径），用来找到项目层。连上时服务会下发一段使用说明（Claude 桌面版靠它知道怎么用）。

## config.json（都可省略）

```json
{
  "commit_project": false,
  "auto_apply_capture": false,
  "host": ["/opt/homebrew/bin/codex"],
  "quote_window_hours": 72,
  "kb": [{"path": "/Users/you/Documents/知识库", "exclude": ["01 项目", "02 经验与方法"]}]
}
```

## 验收

```bash
go test ./...
cd testdata/proj && X_MEM_HOME=../home x-mem eval ../regress.json
go run ./tools/bench -bin bin/x-mem -notes 1000
```

| 期 | 验收项 | 结果 |
|---|---|---|
| 一 | 库里有的 20 题至少 18 题 direct | 20/20 |
| 一 | 库里没有的 10 题至少 9 题 none | 9/10 |
| 一 | 10 条无关消息零注入 | 10/10 |
| 一 | 1000 条笔记，每条消息钩子 p95 < 50ms | p95 约 21ms |
| 一 | 手改笔记不用重建即生效 | 是 |
| 二 | 同一秒内连写 10 条，逐条撤回全部撤对 | 通过（乱序撤回） |
| 二 | 纠正一页三条规则中的一条，另两条仍是 direct | 通过 |
| 二 | 关系名拼错（少写 @）时拒绝写入 | 通过 |
| 二 | 原话在会话里找不到的提案不自动写入（进收件箱等确认） | 通过 |
| 二 | git 锁被占时报“提交失败”，文件回滚 | 通过 |
| 三 | 会话里的中文决定进 inbox，“好的”“继续”不进 | 通过 |
| 三 | `<private>` 和 `#不记` 会话一字不进库 | 通过 |
| 三 | 纠正 agent 的话带着上一轮回复交给整理助手，长成的教训进 inbox 等确认（开了自动写入也等） | 通过 |
| 三 | “推送前跑测试”在 git push 前注入，ls 时不出声 | 通过 |
| 三 | 500 轮长会话，Stop 钩子耗时不随轮数增长 | 通过 |
| 四 | 导入 Claude Code 的记忆：项目里学到的只在那个项目的目录里答得上来，别处查不到；“你是谁”到处生效 | 通过 |
| 四 | 22 种格式的样例（含加密 PDF、无对照表的中文 CID 字体、GBK 文本）都读出正文 | 通过 |
| 四 | 250 页中文 PDF 读取 | 约 0.2 秒，引用带页码 |
| 四 | 知识库 22MB 文字时写一条笔记，下一次查询 | 约 50ms（不重读文档） |
| 四 | Claude 桌面版开着时安装不改配置，退出后自动接上 | 通过 |

## 实现细节说明

- **索引没用 SQLite**：纯 Go 的两个缓存文件（元数据 + 倒排表，倒排按需读取），零依赖，延迟也达标。
- **写入进程不常驻**：用文件锁保证同一时间只有一个写入者，谁需要写谁拿锁；Stop 钩子在后台拉起 `x-mem writer --once`，launchd 只在打开采集时每 30 分钟跑一次。效果和常驻进程一样，少一个要照看的后台服务。
- **提案放在 `state/inbox`**，不放在层目录的 `inbox/`：提案可能带未审核的内容，不该进项目仓库的 git。层目录的 `inbox/` 留给你自己放草稿。
- **项目层不自动提交**、**采集来的提案默认等你确认**：都可以在 `config.json` 里打开。

## 后续方向

词典分词、向量检索：都要在回归题集上证明有提升才加。
