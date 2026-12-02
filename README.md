# git-daily-weekly-report

根据指定 Git 仓库在日期范围内的提交记录，生成可直接使用的个人中文日报或周报。

同一套写作规则有两种用法：

- **插件**：给 dsh（DeepSeek Harness）与 Codex 用的技能，在对话里让它生成，也能定时推送。
- **应用**：Windows 桌面端的 GitReport，把本地仓库做成卡片，点一下就生成并存档，不必开对话。

两种用法的产出是同一体裁——「今日工作总结」或「本周工作总结」加中文序号条目，每条动词开头、只陈述实际完成的工作，不写汇报人、时间、计划等字段。没有提交时回退到工作区未提交改动，再回退到项目可见信息；都不足时如实说明，不编造成果。

---

## 插件

dsh 与 Codex 都有官方插件通道，两条通道装的是同一份 `skills/git-daily-weekly-report`，按你用的客户端选一条。

### 安装到 dsh

包在 `package.json` 里声明了 `dsh.bundle`，可以直接走 dsh 自己的插件安装命令（包名带 `@chtholly-fan/` scope，技能名本身仍是 `git-daily-weekly-report`）：

```bash
dsh plugin --profile web add @chtholly-fan/git-daily-weekly-report
```

dsh 会把包装进该 profile 的 `node_modules`，并登记到 `dsh.profile.bundles`；profile 下次启动时，包内的 `index.js` 会把 `skills/git-daily-weekly-report` 植入 `$DSH_HOME/skills`（所有 profile 共享的用户级 skill 根），所以 web 与 desktop 装一次即可共用。

- 来源不限于 registry，GitHub 与本地 tarball 同样可以：`dsh plugin --profile web add ./chtholly-fan-git-daily-weekly-report-<版本>.tgz`
- desktop profile 由桌面应用独占管理，`dsh plugin --profile desktop add ...` 只在桌面版自带的 dsh 下放行，且应用运行时会撞上 profile 的文件锁；建议先完全退出应用，或改用应用内的插件市场安装。
- 如果 `$DSH_HOME/skills/git-daily-weekly-report` 已经存在、又不带本插件的版本戳，插件会跳过并在日志里说明，不会覆盖你现有的目录。

更新与卸载（应用内插件市场的更新按钮同理，装完要重启应用让插件重新植入）：

```bash
dsh plugin --profile web update @chtholly-fan/git-daily-weekly-report
dsh plugin --profile web remove @chtholly-fan/git-daily-weekly-report
```

### 安装到 Codex

仓库自带 `.codex-plugin/plugin.json`（技能入口）与 `.agents/plugins/marketplace.json`（市场清单），注册成 Codex 市场后即可安装：

```bash
codex plugin marketplace add ChthollyFan/git-daily-weekly-report --ref main
codex plugin add git-daily-weekly-report@git-daily-weekly-report
```

也可以只注册本地路径（`--ref` 仅对远端源有效）：

```bash
codex plugin marketplace add <本仓库路径>
```

更新要先刷新市场再重装：`.codex-plugin/plugin.json` 的 `version` 是插件缓存目录名，版本没变 Codex 不会替换文件。

```bash
codex plugin marketplace upgrade git-daily-weekly-report
codex plugin remove git-daily-weekly-report@git-daily-weekly-report
codex plugin add git-daily-weekly-report@git-daily-weekly-report
```

卸载：

```bash
codex plugin remove git-daily-weekly-report@git-daily-weekly-report
codex plugin marketplace remove git-daily-weekly-report
```

### 使用

技能触发后，向它提供仓库路径与日期即可，例如“用 git-daily-weekly-report 生成今天的日报”或“生成本周周报”。参数含义：

| 参数 | 说明 |
|------|------|
| `repo` | Git 仓库路径，缺省时若当前目录是 Git 仓库则用它 |
| `type` | `daily` 或 `weekly`，默认 `daily` |
| `date` | `YYYYMMDD` 或 `YYYY-MM-DD`，日报默认今天，周报作为范围结束日 |
| `days` | 周报最多回溯天数上限，默认 `7` |

脚本可以单独运行，输出是 JSON：

```bash
python skills/git-daily-weekly-report/scripts/fetch_git_commits.py --repo <repo> --type weekly --date 20260814 --days 7
```

返回结构包含 `ok`、`repo`、`type`、`ref`、`start`、`end`、`commits`（每笔含 `hash`、`subject`、`files` 等）与 `worktree`（未提交改动）。

### 设置页（仅 dsh web / desktop）

dsh 端装好后，设置页会多一个「报告总结」导航项。页内用「报告设置 | 自动推送」两个分区切换，顶栏显示当前插件版本与更新入口；两个分区各存各的配置。留空的字段沿用技能里的默认规则，填了才覆盖。

#### 报告设置

| 分组 | 可配置项 |
|------|----------|
| 输出格式 | 日报标题、周报标题、序号格式、序号是否跨条连续、条与条之间是否空一行 |
| 写作规则 | 写作规则文本、日报与周报的条数上下限、是否强制动词开头 |
| 风格规则 | 替换 `report-style.md` 的风格规则正文 |
| 样例库 | 替换默认的样例文本 |
| 无提交时的兜底 | 替换兜底策略正文 |
| 额外提示词要求 | 纯追加的要求，不覆盖任何现有规则 |

设置保存在 `$DSH_HOME/git-daily-weekly-report/report-summary.json`。技能文件本身不会被改写：注入发生在技能被加载的那一刻，且只在 dsh 端生效——Codex 端仍使用 `skills/git-daily-weekly-report` 里的默认内容。面板上展示的默认值是从技能文件现读的，所以技能升级后默认值会跟着变。

把某一项清空并保存，等于回到技能默认；「恢复全部默认」会一次性清空所有覆盖项。

#### 自动推送

同一页的「自动推送」分区负责三件事：存好推送通道的凭证、逐个通道试发验证、创建与管理定时任务。发送本身仍由技能脚本完成，面板不负责生成正文。

| 通道 | 需要的字段 | 说明 |
|------|-----------|------|
| 企业微信群机器人 | webhook 地址、消息类型 | 群设置里添加机器人后复制地址，`key` 就是全部凭证；超长正文自动分段发送 |
| 通用 webhook | URL、请求头、请求体模板 | 模板支持 `{{content}}`、`{{title}}`、`{{date}}`、`{{type}}`，可用于钉钉、飞书等 |
| 邮件 SMTP | 服务器、端口、加密方式、账号、授权码、收件人 | 支持 SSL / STARTTLS / 明文；QQ、163 这类邮箱要用授权码而非登录密码 |

配置保存在 `~/.git-daily-weekly-report/push-config.json`，是明文：里面的 webhook 地址、邮箱授权码等同于密码，别提交进仓库或分享出去。技能脚本读同一份文件，所以 Codex 端也能手工编辑它来推送。

每个通道卡片顶部有「测试此通道」，用当前填的内容（不必先保存）单独发一条固定测试消息，能在正式启用前确认该通道凭证是否可用；结果会显示在面板顶部，失败时带上具体原因。有格式要求的字段（发件人、收件人、抄送的邮箱，两个 webhook 地址，SMTP 服务器主机名，`HH:mm` 形式的日报/周报时间，端口与各类数值区间）在输入时就即时校验：不合法会描红，并在字段下方写明原因，点「保存」会被先拦下并列出出问题的字段；绕过面板直接改配置文件时，host 仍会忽略格式不对的邮箱并给出提示。命令行方式验证：

```bash
python skills/git-daily-weekly-report/scripts/send_report.py --type daily --text "今日工作总结
1、完成推送联调" --dry-run
```

加 `--dry-run` 只做校验与组装、不发请求。去掉它就会真的发送，正文先归档到 `~/.git-daily-weekly-report/reports/<日期>-<类型>.md`，同一天重复推送会被拒绝，需要时加 `--force`。

定时任务可以直接在设置页创建：卡片上方显示承载会话（首次创建时自动新建一个落在「未分组」的会话，日报与周报共用），下面两个按钮分别创建日报、周报，任务列表里能看到已建的任务并逐条取消。到点后 dsh 把提醒投递到承载会话，agent 按技能步骤生成正文并调用 `send_report.py` 发送。创建失败或官方调度未启用时会弹出确认框，可把同一份指令复制给任意 dsh 会话，由模型代为创建。这条路依赖 dsh 的「自动化任务」能力，而它默认是关闭的，需要先在插件管理页启用带闹钟图标的「自动化任务」（或把 `@deepseek-ai/dsh-experimental-schedule-bundle` 加进 profile 的 `dsh.profile.bundles`）。任务绑定承载会话，且要求 dsh 宿主当时在运行；关机期间不会补跑。

#### 版本与更新

顶栏的版本号取自本包 `package.json`。「检查更新」查 npm registry 上的最新版本，查不到只提示原因，不影响两个分区的读写。当前是实体包安装且确实有新版本时，按钮会变成「安装更新」，点了执行 `dsh plugin --profile <名字> add <包名>@<版本>`，装完要重启 dsh 才生效；安装还会把被 `dsh plugin add` 重写掉的加载列表补回去。

如果 `dependencies` 里写的是 `link:...`（开发链接形态，代码直接指向工作区），面板只提示而不会安装——那时直接在工作区 `git pull` 就是更新。

---

## 应用（GitReport）

Windows 桌面端，单文件免安装，11MB 左右。把本地 Git 仓库加成一张卡片，点「总结日报」或「总结周报」直接生成，报告存在本机并能在应用里翻看，不上传任何东西。

### 下载

到 [Releases](https://github.com/ChthollyFan/git-daily-weekly-report/releases) 下 `GitReport.exe`，双击运行。

第一次运行 Windows 会弹「Windows 已保护你的电脑」，因为 exe 没有代码签名；点「更多信息」→「仍要运行」即可。

### 前提

| 条件 | 说明 |
|------|------|
| Git for Windows | 采集靠系统 `git` 命令，必须能在 PATH 里找到 |
| WebView2 Runtime | Win11 与 1803 之后的 Win10 随 Edge 自带，一般无需另装 |
| 一个模型 API Key | DeepSeek 官方，或任意 OpenAI 兼容端点 |

### 首次配置

打开设置（右上齿轮）：

- **模型**：选服务商、填 Base URL、模型名与 API Key。默认指向 DeepSeek 的 `https://api.deepseek.com` 与 `deepseek-chat`；用别的兼容端点时把 Base URL 改成 `https://<你的域名>/v1` 这类形式。
- **采集**：默认只统计已提交的记录；想让未提交的工作区改动也进日报，把「包含未提交的工作区改动」打开。

### 使用

1. 点「+ 添加仓库」，选一个本地 Git 仓库目录。
2. 进卡片，选日期（默认今天；周报取当周周一到所选日期）。
3. 点「总结日报」或「总结周报」。生成时显示「采集 Git 提交 → 读取风格规则 → 调用模型生成 → 写入存档」四步，随时可以取消。
4. 生成完的报告出现在卡片下方的存档里，点开可读，也能单独删除。同一仓库、同一类型、同一日期重复生成会覆盖旧记录。

### 数据目录

全部在 `%USERPROFILE%\.git-daily-weekly-report\app\` 下：

| 路径 | 内容 |
|------|------|
| `cards.json` | 已添加的仓库卡片 |
| `settings.json` | 模型与采集设置 |
| `secrets.json` | API Key，用 Windows DPAPI 按当前账户加密，换机或换账户要重填 |
| `style/report-style.md` | 报告风格规则，首次启动自动写入，可自己改；删掉下次启动会重新生成 |
| `reports/<仓库目录名>/<日期>-<类型>.md` | 生成的报告，带 front matter |
| `app.log` | 启动与错误日志，出问题先看它 |

卸载就是删掉 exe；想连数据一起清掉，再删上面这个目录。

### 从源码构建

需要 Go 1.22+、Node.js（只有改前端才用得上，当前前端是纯静态文件）与 Wails CLI：

```bash
cd app

go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
wails build -trimpath -webview2 browser -ldflags "-s -w"
```

产物是 `app/build/bin/GitReport.exe`。跑测试与静态检查：

```bash
cd app
go test ./...
go vet ./...
```

### 发版

推一个 `app-v<版本>` 标签（例如 `app-v0.2.0`），`.github/workflows/release-app.yml` 会在 Windows runner 上构建并把 `GitReport.exe` 发到 Releases；标签里的版本号会通过 `-ldflags` 注入成应用内的当前版本，应用「设置 → 检查更新」就是读这份 Release 做比较并支持一键升级。

注意应用版本与插件的 `v*` 标签是两套：`v*` 发 npm 包，`app-v*` 发桌面端产物，互不干扰。

---

## 使用范围

- 把当天或本周的 Git 提交整理成日报、周报、工作汇报或开发总结。
- 合并同一主题的多笔提交，避免逐条罗列无信息量的 commit message。
- 按用户既有日报风格输出，若运行时提供了更新版本的日报 CSV，以该 CSV 为风格来源。
- 不依据 Git 记录之外的推测补写工作内容；信息不足时向用户说明。
