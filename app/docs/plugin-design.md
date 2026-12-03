# GitReport 应用内置插件设计规格

本文是「应用内置插件」功能的设计定稿，对应 GitHub 探索地图
[#12 应用内置插件设计：自定义风格 + 定时生成与推送](https://github.com/ChthollyFan/git-daily-weekly-report/issues/12)
及其八张子票（#13、#14、#15、#17、#18、#19、#20、#21）的结论汇总。

- 状态：设计定稿，**尚未进入实施**。
- 范围：只有设计。实施计划、代码改动、依赖引入另立需求，不在本文授权范围内。
- 阅读顺序：第 2 章边界 → 第 4 章插件机制 → 第 5、6 章两个插件 → 第 10 章界面 → 第 12 章接口 → 第 15 章验收。

## 1. 背景

`app/` 是一个 Wails v2 + Go 的单进程桌面应用（`app/main.go`），生成流水线在
`app/internal/generate/generate.go`：采集 → 读风格 → 调模型 → 原子落盘，写盘前用
`ErrBusy` 保证同一时刻只有一个生成任务。

`docs/plugin-ideas.md` 提了两个功能想法：自定义风格、定时生成与推送。本次把它们做成
**编译期内置插件**：代码随应用一起编译，用户侧通过开关决定是否生效，默认关闭。

用户已收窄范围的两处：

1. 推送通道**只做 Windows 推送**（系统通知中心 Toast），企业微信机器人、通用 webhook、
   SMTP 邮件三路本次不做，设计上留字段位。
2. **先完成插件的设计**，再谈接入插件。

## 2. 目标与边界

### 2.1 目标

| # | 目标 |
|---|------|
| G1 | 插件在应用内可见、可安装/启用、可移除，默认全部关闭 |
| G2 | 「自定义风格」插件：用户写一份 Markdown 风格说明，替代内置默认风格 |
| G3 | 「定时生成与推送」插件：按卡片配计划，到点自动生成并弹 Windows 通知 |
| G4 | 两个插件的数据与既有功能隔离：关闭插件不丢失已写内容、不影响手动生成 |
| G5 | 应用关窗后可继续在托盘运行，保证定时任务不会因为关窗而失效 |

### 2.2 明确不做

| 不做的事 | 原因 / 归属 |
|---|---|
| 外部动态加载插件（dll/so/子进程/manifest 目录扫描） | 编译期内置已满足当前两个插件 |
| 插件版本管理、依赖声明、健康检查、权限模型 | 当前只有两个内置插件 |
| 企业微信机器人、通用 webhook、SMTP 邮件通道 | 用户已明确「只考虑 Windows 推送」 |
| 多套风格切换、按卡片指定风格、模板市场、风格纳入报告导出 | 超出「替代内置默认风格」这个目标 |
| 移除插件时连带删除数据 | 另立需求 |
| Windows 服务 / 计划任务 | 明确「只在应用运行期间生效」 |
| 错过触发的补跑、错过清单展示 | 用户已明确选择「严格静默」 |
| 推送历史独立页面 | 记录就展开在计划卡片里 |
| 报告正文校验（首行关键词、编号递增） | 那是技能侧 `send_report.py` 的规则，应用侧不引入 |

## 3. 术语

| 术语 | 含义 |
|---|---|
| 内置插件 | 编译进二进制的插件，由 `app/internal/plugin` 的登记表描述，不落任何可执行文件 |
| 安装 = 启用 | 插件只有「已安装/未安装」一个状态，安装即启用，移除即关闭 |
| 计划（plan） | 一条定时规则：哪张卡片、日报还是周报、什么时候跑、跑完弹不弹通知 |
| 触发时刻 | 计划命中的那个本地时间点，秒截断为 `:00`，用作去重键 |
| 排队 | 生成服务忙时触发的计划，在本进程内存里等手动任务做完再跑 |
| 生效来源 | 本次生成实际使用哪一份风格规则：插件风格 / 应用自带风格 / 内置默认 |

## 4. 插件承载机制

### 4.1 形态

编译期内置。`app/internal/plugin` 包从现在的「只有一个 `Generator` 接口」扩展为
「`Generator` 接缝 + 插件描述符登记表」。**`plugin.Generator` 保持内部接缝，不升级为用户可见插件。**

```text
plugin
├── Generator        既有接缝：Name() / Complete(ctx, llm.Request)  ← 不改动语义
├── Descriptor       新增：内置插件的静态描述
├── Registry         新增：编译期登记的插件清单
└── State            新增：启用状态的读写（数据目录/plugins.json）
```

### 4.2 描述符

```go
// Descriptor 描述一个内置插件。字段都是静态常量，编译期确定。
type Descriptor struct {
	ID             string // 稳定标识，落盘用：custom-style / schedule-notify
	Name           string // 界面显示名
	Summary        string // 一句话说明
	Icon           string // 内联 SVG 字符串
	DefaultEnabled bool   // 恒为 false；保留字段表达「默认关闭」这个硬要求
}
```

`Icon` 用内联 SVG 而不是图片文件，避免为两个图标新增资源目录与打包路径。
界面渲染时直接 `innerHTML` 注入，SVG 内容来自编译期常量，不接受运行期输入。

### 4.3 启用状态

独立文件 `数据目录/plugins.json`：

```json
{
  "version": 1,
  "enabled": ["custom-style", "schedule-notify"]
}
```

- 只存启用列表，未列出的插件即为未安装。
- 文件不存在、解析失败、`version` 不认识：**一律视为全部未安装**，记一条 warn 日志，不阻塞启动。
- 未知 ID（例如降级后残留）：读时忽略，不在界面上渲染，保留在文件里不删。
- 与 `settings.json` 分开：插件状态变化频率与设置项不同，混在一起会让设置页的保存覆盖插件状态。

### 4.4 安装与移除语义

| 动作 | 行为 |
|---|---|
| 安装 | 把 ID 写进 `enabled`；侧栏出现该插件条目；插件开始生效 |
| 移除 | 从 `enabled` 删掉；侧栏条目消失；正在查看该插件时跳回商城；**数据文件一律留盘** |
| 默认状态 | 未安装。首次启动侧栏只有「插件商城」 |

移除时若有正在跑的定时任务：移除等于关闭计划触发，**已经开始的生成不打断**，按生成结束后的
`notify` 设置决定是否弹通知（此时插件已关，按「关掉即静默」处理，不再弹）。

### 4.5 路由与导航

现有视图只有 `wall | detail | reading | settings`（`app/frontend/dist/index.html`）。
新增第五个视图 `plugins`，页内再分：

```text
plugins
├── plugins/market              插件商城（常驻）
└── plugins/<id>                已安装插件的设置页
```

- 入口：顶栏在 ⚙ 设置按钮**左侧**加一个「插件」按钮。
- 未安装的插件页不可达：直接造出 `plugins/<id>` 的路由时回退到 `plugins/market`。
- 移除当前正在查看的插件后跳回 `plugins/market`。
- 侧栏结构：第一项固定「插件商城」，其后按 `enabled` 顺序排已安装插件。

## 5. 插件一：自定义风格

### 5.1 现状与要补的

现状已有一半：

- `app/internal/store/style.go` 的 `EnsureStyle` / `ReadStyle`：数据目录下 `style/report-style.md`，
  空内容回落默认，已有内容永不覆盖。
- `app/internal/prompt/prompt.go`：`//go:embed style.md` 提供 `DefaultStyle`，风格为空时回落并追加
  「## 用户长期偏好（优先级高于上面的风格规则）」段落。
- `app/internal/generate/generate.go` 的 `loadRules()` 读风格与同级 `preferences.md`。

缺的是：**插件那份风格文件、启用开关、以及「当前生效的是哪一份」的展示**。

### 5.2 生效链

生成时按顺序取第一份非空内容：

| 顺序 | 来源 | 条件 |
|---|---|---|
| 1 | `style/custom-style.md`（插件那份） | 插件已安装 **且** 文件去空白后非空 |
| 2 | `style/report-style.md`（应用自带那份） | 文件去空白后非空（现状行为） |
| 3 | `prompt.DefaultStyle`（内置默认） | 前两份都不可用 |

三条硬规则：

1. **关闭插件即完全不读 `custom-style.md`**，文件原样留盘，重新安装后内容还在。
2. 插件已装但 `custom-style.md` 为空或只有空白 → **回落第 2 份**，不算生效；状态条要说明这一点。
3. 生效链只影响「风格规则」这一层，不改采集范围、模型参数、存档格式。

### 5.3 文件与读写

- 路径：`数据目录/style/custom-style.md`，UTF-8 无 BOM。
- 首次安装插件时**不预生成文件**（与 `EnsureStyle` 的行为刻意不同）：空文件等于「还没写」，
  预填一份空模板会让状态条显示混乱。用户点保存才创建。
- 读取用 `os.ReadFile` + `strings.TrimSpace` 判空；读取失败按「不可用」处理并记 error 日志。
- 写入：`os.MkdirAll` 父目录 → 写临时文件 → `os.Rename` 原子替换（与报告落盘同一手法）。

### 5.4 界面状态条

风格页顶部固定一条状态条，三态：

| 状态 | 触发条件 | 文案 | 样式 |
|---|---|---|---|
| 生效 | 插件已装 + 文件非空 | 「当前生效：插件风格」 | 绿 |
| 已装但空 | 插件已装 + 文件空/空白 | 「当前生效：应用自带风格（插件风格还没写内容）」 | 黄 |
| 未装 | 插件未安装 | 「当前生效：应用自带风格」或「内置默认」，取决于 `report-style.md` 是否非空 | 中性 |

插件风格生效时，额外固定显示一句：「应用自带风格当前不生效」。

**只在插件页显示生效来源**。设置页的「风格文件」面板不加提示（用户已确认接受）。
设置页现有预埋文案「插件提供的自定义风格在「插件」里单独管理」保留。

### 5.5 编辑与保存

- 插件页内置一个 Markdown 文本框（无语法高亮、无预览），加载时读文件内容。
- **手动保存**，不做自动保存；保存按钮只在内容有改动时可用。
- 保存时 `TrimSpace` 后写盘；保存成功后状态条立即刷新，**下次生成即生效，不需要重启**。
- 有未保存修改时离开插件页（切侧栏、切视图）：拦一次，给「仍然离开 / 留下先保存」两个选择。
- 外部修改冲突：**保存即覆盖**，不弹确认框。若写盘前检测到文件 mtime/size 与加载时不同，
  写一条 warn 日志（记录两份 mtime），仍然覆盖。这是用户明确接受的静默覆盖风险。

## 6. 插件二：定时生成与推送（计划与调度）

### 6.1 存储

独立文件 `数据目录/schedules.json`，**每条计划带 `cardId`**，不写进 `cards.json`：

```json
{
  "version": 1,
  "appLastSeenAt": "2026-12-03T09:12:00Z",
  "plans": [
    {
      "id": "pl_7f3a1c",
      "cardId": "c_1a2b3c",
      "kind": "daily",
      "hour": 18,
      "minute": 30,
      "weekday": 0,
      "enabled": true,
      "notify": true,
      "lastRun": {
        "scheduledFor": "2026-12-02T10:30:00Z",
        "startedAt": "2026-12-02T10:30:01Z",
        "finishedAt": "2026-12-02T10:31:12Z",
        "result": "ok",
        "reason": "",
        "reportPath": "reports/c_1a2b3c/2026-12-02-daily.md"
      },
      "createdAt": "2026-12-01T03:00:00Z",
      "updatedAt": "2026-12-02T10:31:12Z"
    }
  ]
}
```

字段约定：

| 字段 | 说明 |
|---|---|
| `id` | 计划唯一标识，前缀 `pl_`，创建时随机生成 |
| `cardId` | 指向 `cards.json` 里的卡片；**不级联删除** |
| `kind` | `daily` 或 `weekly` |
| `hour` / `minute` | 本地时间，0-23 / 0-59，分钟粒度 |
| `weekday` | 仅 `weekly` 用，ISO 编号 1=周一 … 7=周日；`daily` 时为 0 |
| `enabled` | 计划开关；关闭时完全不参与命中判断 |
| `notify` | 该计划生成完成后是否弹通知；**同时控制成功与失败两类通知** |
| `lastRun.result` | `ok` / `failed` / `cancelled` / `skipped` |
| `lastRun.reason` | 失败或取消时的原因摘要，非成功态必有值 |

时间一律按**本地时区**解释，存 RFC3339。不做夏令时特判：本应用的目标用户在中国时区，
且 `time.Ticker` 每次都比对系统本地时间，夏令时即使发生也只是命中时刻平移。

`appLastSeenAt` 只用于错过检测，见 6.3。

### 6.2 计划校验

保存前逐条校验，不通过就拒绝保存并给出具体字段：

| 校验 | 处理 |
|---|---|
| `cardId` 必须存在于 `cards.json` | 拒绝：「所选卡片不存在」 |
| `hour` ∈ [0,23]，`minute` ∈ [0,59] | 拒绝 |
| `kind=weekly` 必须给 `weekday` ∈ [1,7] | 拒绝 |
| `kind=daily` 忽略 `weekday` | 保存时置 0 |
| 同一张卡片、同一 `kind`、同一时刻（含 weekday）已有另一条计划 | **允许保存，界面给黄色警告**：两条会在同一时刻触发，其中一条会排队 |

新建和修改**只对未来生效**：当天该时刻已过就不补触发；改时间后重新从下一个未来时刻算起。

### 6.3 错过检测

需求原文要求「应用没开、错过的那一次，下次启动时要知道」。**用户明确选择了严格静默**，
所以这里的实现与其字面要求存在偏差，记录在此以免后人误以为是漏做：

- 启动时读 `appLastSeenAt`，对每条 `enabled` 计划，算出 `[appLastSeenAt, now)` 区间内最近一个
  应当触发却没触发的时刻 T。
- 若 `lastRun.scheduledFor < T`（或从未跑过且 T 落在区间内），**只写一行 app.log**：
  `plan=pl_xxx missed scheduledFor=2026-11-30T10:30:00+08:00`。
- **不补跑、不弹窗、界面不显示、不写 `push-history.json`**。
- 判定完立即把 `appLastSeenAt` 更新为当前时间。
- 首次启动（无该字段）：不检测，直接写入当前时间。

日志不写死条数上限，按每条计划最多一行。

### 6.4 调度循环

单 goroutine，`time.Ticker` **每 30 秒**触发一次：

```text
tick:
  now = time.Now()
  for plan in plans where enabled:
      T = 最近一个 <= now 的计划时刻（按 kind/weekday/hour/minute 算）
      if T == zero: continue                        // 今天还没到点
      if plan.lastRun.scheduledFor == T: continue    // 已跑过，去重
      if cardMissing(plan.cardId): continue
      enqueue(plan, scheduledFor = T)
```

- 去重键是**触发时刻秒截断到 `:00`**，不是「跑过几次」。
- 不用 `time.AfterFunc` / cron 库：系统休眠、时钟被改、跨零点都会让定时器失效，轮询比对系统时间
  是唯一不受这些影响的写法。
- 30 秒是精度与开销的折中：最坏晚 30 秒触发，代价是空闲时每 30 秒读一次内存中的计划表，
  不读盘不建连接。

### 6.5 触发与排队

触发走**与手动按钮完全一样的主流程**，只是入口多一个可选参数：

```go
// StartGenerate 触发一次生成。
// baseTime 为 nil 时按当前时间决定报告范围（手动点击）；
// 非 nil 时用该时刻决定范围（定时触发），保证排队到第二天跑的计划仍按原计划日期取数。
func (a *App) StartGenerate(cardID string, kind string, baseTime *time.Time) error
```

排队规则（用户选择「排队，等手动结束再跑」）：

| 情况 | 行为 |
|---|---|
| 生成服务空闲 | 立即开始 |
| `ErrBusy`（有任务在跑） | 进内存 FIFO 队列，`lastRun.result` 暂不写 |
| 队列长度已达 3 | 丢弃新来的这条，`lastRun.result = "skipped"`，`reason` 记 `queue-full`，写日志 |
| 手动任务与排队任务都在等 | **手动永远优先** |
| 多条排队任务都就绪 | 按 `scheduledFor` 升序，同刻按 `planId` 字典序 |
| 队列里未开始就退出应用 | 逐条记 `result = "cancelled"`，`reason = "app-quit"`；队列不跨重启 |

`baseTime` 必须一路传到采集层：排队到次日凌晨才跑的计划，报告范围仍按**触发时刻所在的日期**算，
否则会生成一份日期错位、内容为空的报告。

### 6.6 取消与退出

- 界面上「取消」按钮接到既有的 `Service.Cancel()`，结果记 `cancelled`，`reason = "user-cancelled"`。
- 托盘模式下点「退出」且正在生成：弹**原生确认框**「正在生成日报，退出会中断，确认退出？」，
  确认后先取消再退，取消结果记 `cancelled`。
- 渲染进程正常打开时点窗口关闭按钮：收进托盘，**不中断正在进行的生成**。
- 系统休眠跨过的触发时刻：醒来后 `now` 已远离 T，`T` 仍是「最近一个 <= now」，
  此时会立即补跑一次。**这是刻意行为**（休眠期间应用并未退出），与 6.3 的「启动时错过」不同。

### 6.7 与手动生成的关系

| 场景 | 行为 |
|---|---|
| 手动生成 | 只生成，不推送、不写 `push-history.json`、不发通知 |
| 定时生成成功 | 生成结束按 `notify` 决定是否弹通知，并写一条推送记录 |
| 手动生成失败 | 沿用现有错误提示，不弹系统通知 |
| 定时生成失败 | 记 `result=failed`，按 `notify` 弹失败通知（不带重试） |

`notify=false` 时：生成照跑，`push-history.json` **仍然写一条 `result=skipped` 的记录**
（`reason = "notify-off"`），便于事后确认「那天跑了但没通知」。

## 7. 通知（Windows 推送）

### 7.1 通道范围

只有一个通道：`windows-toast`，发到 Windows 通知中心。`push-history.json` 里保留 `channel` 字段
（值固定 `windows-toast`），将来加通道不用改记录格式。

### 7.2 AUMID 注册与图标

这是整套方案里**最容易踩的坑**，研究票 #18 已在本机 Win10 22H2 实测：

- 裸 exe（非 MSIX 打包）可以直接弹通知中心 Toast，不需要打包。
- **硬前提**：必须先在 `HKCU\Software\Classes\AppUserModelId\<AUMID>` 写 `DisplayName`，
  否则 `Show()` 不报错、`Setting` 仍返回 Enabled、历史记录 +1，**但屏幕上什么都没有**。
  应用无法从返回值感知这次静默丢弃，所以这一步必须在启动时无条件确保执行。

约定：

| 项 | 值 |
|---|---|
| AUMID | `ChthollyFan.GitReport` |
| 注册表位置 | `HKCU\Software\Classes\AppUserModelId\ChthollyFan.GitReport` |
| DisplayName | `GitReport` |
| IconUri | `%LOCALAPPDATA%\GitReport\icon.ico`（首次运行时从嵌入资源释放） |
| 依赖库 | `git.sr.ht/~jackmordaunt/go-toast/v2`（已在间接依赖里，Unlicense OR MIT，纯 Go 无 CGO） |

- 注册时机：应用启动时，插件已安装才注册；注册失败记 error 日志并在插件页显示一条警示。
- 图标必须是 `.ico`，复用 `app/build/windows/icon.ico`（含 256/128/64/48/32/16 多尺寸）。

### 7.3 成功通知

| 项 | 内容 |
|---|---|
| 标题 | `日报已生成 · <卡片名>` / `周报已生成 · <卡片名>` |
| 正文 | `<N> 次提交 · <报告第一段正文首句>`，合计裁剪到约 120 字符 / 最多 3 行 |
| 按钮 | 无（点通知本体即跳转） |
| 点击 | 打开该报告文件 |

正文裁剪规则：按字符数截断到 120，末尾加 `…`，**换行一律用 `&#10;`**（Toast 的正文字段不认 `\n`）。
标题最多 2 行、正文合计最多 4 行，超出部分系统直接截断且不带省略号，所以要自己裁。

`<N> 次提交` 从报告 front matter 或正文里已有的提交数取；取不到就省掉这一段，只留正文首句。

### 7.4 失败通知

失败分两类，处理方式**必须不同**：

| 类型 | 判定 | 通知 | 重试按钮 | 应用内 |
|---|---|---|---|---|
| 生成失败 | 没有产出报告文件 | `日报生成失败 · <卡片名>` + 原因摘要 | **不带** | 计划卡片红点 + 原因 |
| 推送失败 | 报告已存在，但 Toast 没发出去 | `通知未能发出，请到插件页查看` | **带** | 计划卡片红点 + 原因 + 历史里可重试 |

为什么推送失败不能靠再发一条 Toast 告知：由 7.2 可知 AUMID 出问题时 Toast 会被静默丢弃，
「发一条失败通知」这件事本身也可能失败。因此**主告知路径永远是应用内的红点与原因**，
补发的那条 Toast 只是尽力而为。

`notify=false` 时两类通知都不发，但应用内红点与记录照写。

### 7.5 点击跳转

不用 COM `SetActivationCallback`（要求应用常驻且注册回调），也不打算为此引入常驻 COM 服务。
改用 **Toast 按钮 + 自定义 URI 协议**：

1. 首次运行时在 `HKCU\Software\Classes\gitreport` 注册协议：
   `shell\open\command` = `"<exe完整路径>" --open-report "%1"`。
2. Toast 的按钮 `activationType="protocol"`，`arguments` = `gitreport://open-report?path=<urlencoded绝对路径>`。
3. 应用启动时解析 `--open-report` 参数：校验路径在报告目录内（防目录穿越）、文件存在，然后打开报告视图。

注意两点：

- Windows 会规范化 URI，`gitreport://open-report` 会被改写成 `gitreport://open-report/`，
  解析时两者都要认。
- 用户关闭通知、开启专注助手时点击链路不通，此时不该阻塞派发——Toast 发出即算 `ok`。

### 7.6 节流与内容限制

| 约束 | 做法 |
|---|---|
| 一次触发至多一条通知 | 生成结束只走一次派发 |
| 同一计划 1 分钟内不重复弹 | 派发前比对 `push-history.json` 里该计划最近一条 `at` |
| 不自动重试 | 失败即止，等用户点「重试」 |
| 不合并多条 | 系统连发 5 条不会合并，每条约 5 秒，所以数量必须由应用侧控制 |
| 中文与 emoji | 正常显示，无需转义 |

## 8. 推送记录

独立文件 `数据目录/push-history.json`：

```json
{
  "version": 1,
  "records": [
    {
      "at": "2026-12-02T10:31:13Z",
      "planId": "pl_7f3a1c",
      "reportDate": "2026-12-02",
      "reportPath": "reports/c_1a2b3c/2026-12-02-daily.md",
      "result": "ok",
      "reason": "",
      "channel": "windows-toast"
    }
  ]
}
```

- `result`：`ok` / `failed` / `skipped`（`skipped` 用于 `notify=false`，`reason = "notify-off"`）。
- 按 `planId` 分组，**每组只保留最近 20 条**，写入时裁剪；总条数不限。
- 该文件与 `lastRun` 分工：`schedules.json` 的 `lastRun` 记**生成结果**，
  `push-history.json` 记**推送结果**，两者独立，不互相覆盖。
- 重试：对已存在的报告重发通知，结果**追加一条新记录**，不改旧记录。
  报告文件已不存在时提示「报告文件已不存在，无法重试」，也不写记录。

## 9. 托盘常驻与生命周期

### 9.1 为什么必须做

关闭窗口即退出进程的话，「定时生成」只在窗口开着的时段有效，需求事实上不成立。用户已确认
「关窗收进托盘继续跑，退出走托盘菜单」。

### 9.2 实现要点

| 需求 | 做法 |
|---|---|
| 关窗不退出 | `options.App.HideWindowOnClose = true`（Wails 内建，关窗直接 `SW_HIDE`，**不经过 `OnBeforeClose`**） |
| 托盘图标与菜单 | `fyne.io/systray`（Windows 纯 Go 实现），菜单项：打开主窗口 / 立即生成全部计划？（不做）/ 退出 |
| 托盘菜单「打开」 | `runtime.WindowShow(ctx)`（Wails 已处理「最小化 → 恢复 + 前置」） |
| 托盘菜单「退出」 | 置状态位后调 `runtime.Quit(ctx)`；`OnBeforeClose` 里读该状态位，为真才 `return false` 放行 |
| 二次启动 | `options.SingleInstanceLock` + `OnSecondInstanceLaunch` 里 `WindowShow`，避免开两份抢同一个 `schedules.json` |
| 托盘图标点击 | `ClickedCh` 必须判 `ok` 再读，通道关闭时会读到零值 |
| 退出清理 | `OnShutdown` 里取消正在进行的生成、`systray.Quit()` |

`OnBeforeClose` **不能恒返回 true**：Wails 的 `runtime.Quit` 会再次进入 `OnBeforeClose`，
恒 true 会导致退不掉。必须用一个 `quitting bool` 状态位区分「用户点 X」与「程序要退出」。

### 9.3 托盘模式下的生成行为

- 不弹窗口、不抢焦点，静默后台跑。
- 进度只推给**已经打开的**窗口；窗口隐藏时收到的进度事件直接丢弃。
- 结束按 7.3 / 7.4 发通知。
- 系统休眠醒来后若补跑，同样静默。

### 9.4 风险边界

以下项研究票标记为**待实测**，实施时必须在目标机器上验证，不能按文档假设：

- 隐藏窗口后 WebView2 的内存占用是否可接受
- 点 X 时任务栏图标是否残留（`HideWindowOnClose` 已知有闪烁问题）
- 托盘图标在 150% DPI、explorer 重启后的表现
- 关窗后定时 goroutine 是否仍按预期触发

## 10. 界面规格

可点原型见 [`docs/prototype/plugin-pages.html`](../../docs/prototype/plugin-pages.html)，本章描述的是
原型对应的实现规格，两者不一致时以本章为准。

### 10.1 入口

顶栏在 ⚙ 设置按钮**左侧**插入：

```text
[GitReport ▸]  [搜索框]                    [🧩 插件] [⚙]
```

按钮行为：切到 `plugins` 视图并停在 `plugins/market`（每次从顶栏进来都回商城，不记忆上次位置）。

### 10.2 插件中心整体布局

```text
┌──────────────────────────────────────────────────────────────┐
│ 插件                                                          │
├────────────────┬─────────────────────────────────────────────┤
│ ▣ 插件商城      │  （当前插件的内容区）                        │
│ ──────────────  │                                             │
│ 🎨 自定义风格    │                                             │
│ ⏰ 定时生成与推送 │                                             │
└────────────────┴─────────────────────────────────────────────┘
```

- 左侧栏宽 198px，第一项固定「插件商城」，其后按 `enabled` 顺序列已安装插件。
- 插件名前的图标用 `Descriptor.Icon` 的内联 SVG。
- 窗口窄于 720px 时侧栏收成仅图标的窄条（与现有响应式断点一致）。

### 10.3 插件商城

平铺内置插件卡片，每卡：

| 区域 | 内容 |
|---|---|
| 头部 | 图标 + 名称 + 状态徽标（`未安装` 灰 / `已安装` 绿） |
| 正文 | 一句话说明（`Descriptor.Summary`）+ `默认关闭` 标签 |
| 底部 | 未安装：「安装」按钮；已安装：「打开」+「移除」 |

- 「安装」点击即写 `plugins.json` 并刷新侧栏，**不弹确认**。
- 「移除」点击：若该插件无任何用户数据（无 `custom-style.md` / 无计划），直接移除；
  否则弹确认「移除后该插件的设置会保留，重新安装即可恢复。确认移除？」。
- 商城为空态不可能出现（内置插件恒为两个）。

### 10.4 自定义风格页

```text
┌─────────────────────────────────────────────────────────────┐
│ 自定义风格                                    [已安装] [移除] │
│ 用你自己写的规则替代应用内置的日报风格。                       │
├─────────────────────────────────────────────────────────────┤
│ ✅ 当前生效：插件风格                                          │
│    应用自带风格当前不生效                                      │
├─────────────────────────────────────────────────────────────┤
│ 启用插件风格                          [ ●──── ]               │
│ 关闭后改用应用自带风格，这里写的内容不会丢。                     │
├─────────────────────────────────────────────────────────────┤
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ （Markdown 文本框）                                       │ │
│ └─────────────────────────────────────────────────────────┘ │
│ 文件：~/.git-daily-weekly-report/app/style/custom-style.md   │
│ 保存会直接覆盖该文件。                        [放弃修改] [保存] │
└─────────────────────────────────────────────────────────────┘
```

要点：

- 状态条三态见 5.4，颜色分别是绿 / 黄 / 中性。
- 编辑区为纯 textarea，等宽字体，高度自适应（最少 12 行）。
- 保存按钮在无改动时禁用；有改动时「放弃修改」与「保存」都可用。
- 未保存修改时切侧栏或切视图，弹「还有未保存的修改，仍然离开？ / 留下先保存」。

### 10.5 定时生成与推送页

```text
┌─────────────────────────────────────────────────────────────┐
│ 定时生成与推送                                [已安装] [移除] │
│ 按计划自动生成报告，并弹 Windows 通知。                        │
├─────────────────────────────────────────────────────────────┤
│ 应用关窗后会留在托盘继续运行，到时才会自动生成。  ● 运行中     │
├─────────────────────────────────────────────────────────────┤
│ [ + 新建计划 ]                                                │
│                                                              │
│ ┌─────────────────────────────────────────────────────────┐ │
│ │ git-daily-weekly-report  [日报] [周一至周日每天 18:30]    │ │
│ │ 计划启用 [●─]   生成后弹通知 [●─]                         │ │
│ │ ● 上次运行：2026-12-02 18:30 成功                         │ │
│ │ 最近 3 条 ▾                                              │ │
│ │   12-02 18:31  ✅ 通知已发出                              │ │
│ │   12-01 18:31  ❌ 通知失败：AUMID 未注册     [重试]        │ │
│ │ [立即生成] [编辑] [删除]                                  │ │
│ └─────────────────────────────────────────────────────────┘ │
│                                                              │
│ ┌ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ┐ │
│   旧仓库名  [周报] [周五 20:00]  卡片已删除                   │
│   这张计划指向的卡片已被删除，不会再触发。       [删除计划]    │
│ └ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ┘ │
└─────────────────────────────────────────────────────────────┘
```

状态点语义：

| 点 | 含义 |
|---|---|
| 黄点 + 「排队中」 | 已进队列，等当前生成结束 |
| 蓝点 + 「生成中」 | 正在跑，显示进度文案 |
| 绿点 + 「成功」 | `result=ok` |
| 红点 + 原因 | `result=failed`，原因截断到 40 字符 |
| 灰点 + 「已取消」 | `result=cancelled` |
| 灰点 + 「已跳过」 | `result=skipped` |

计划卡片已删除时：整卡 `opacity: .6` + 虚线边框，只留「删除计划」，不给「立即生成 / 编辑」。
新建/编辑表单里的卡片下拉框只列现存卡片。

### 10.6 文案表

界面文案统一简体中文、名词用「计划」「卡片」「报告」，动词用「生成」「弹通知」「重试」。

| 位置 | 文案 |
|---|---|
| 顶栏按钮 | `插件` |
| 商城页标题 | `插件` |
| 未安装徽标 | `未安装` / 已安装徽标 `已安装` / 标签 `默认关闭` |
| 风格页状态条（三态） | `当前生效：插件风格` / `当前生效：应用自带风格（插件风格还没写内容）` / `当前生效：应用自带风格` |
| 风格页附注 | `应用自带风格当前不生效` |
| 计划页横幅 | `应用关窗后会留在托盘继续运行，到时才会自动生成。` |
| 通知标题（成功） | `日报已生成 · <卡片名>`、`周报已生成 · <卡片名>` |
| 通知标题（生成失败） | `日报生成失败 · <卡片名>` |
| 通知标题（推送失败） | `通知未能发出，请到插件页查看` |
| 重试成功/失败 | `已重新发出通知` / `重试失败：<原因>` |

## 11. 状态机

### 11.1 插件状态

```mermaid
stateDiagram-v2
    [*] --> 未安装
    未安装 --> 已安装: 点「安装」
    已安装 --> 未安装: 点「移除」（数据留盘）
    已安装 --> 已安装: 开关计划 / 编辑风格
```

### 11.2 一次定时触发的生命周期

```mermaid
stateDiagram-v2
    [*] --> 空闲
    空闲 --> 排队中: 计划命中但生成服务忙（ErrBusy）
    空闲 --> 生成中: 计划命中且服务空闲
    排队中 --> 生成中: 前一个任务结束
    排队中 --> 已跳过: 队列已满（上限 3）
    排队中 --> 已取消: 应用退出
    生成中 --> 成功: 生成完成并落盘
    生成中 --> 失败: 采集/模型/写盘报错
    生成中 --> 已取消: 用户取消 / 退出确认
    成功 --> 通知判定
    通知判定 --> 已通知: notify=true 且 Toast 发出
    通知判定 --> 未通知: notify=false
    已通知 --> [*]
    未通知 --> [*]
    已跳过 --> [*]
    已取消 --> [*]
    失败 --> 失败告知: notify=true
    失败告知 --> [*]
```

注意「推送失败」是「成功」之后的独立分支：报告已生成，只是通知没出去，它不改变生成的 `result`。

### 11.3 应用生命周期

```mermaid
stateDiagram-v2
    [*] --> 启动中
    启动中 --> 窗口显示: 无 --open-report 参数
    启动中 --> 报告视图: 带 --open-report 参数
    窗口显示 --> 最小化到托盘: 点窗口关闭按钮（HideWindowOnClose）
    最小化到托盘 --> 窗口显示: 托盘菜单「打开」/ 二次启动
    最小化到托盘 --> 退出中: 托盘菜单「退出」
    窗口显示 --> 退出中: 托盘菜单「退出」
    退出中 --> [*]: 取消生成 → systray.Quit
```

## 12. 接口清单

新增/改动的 Go 侧入口，签名按仓库现有风格（方法注释用中文 Doxygen）。

### 12.1 插件注册表

```go
// All 返回全部内置插件描述符，顺序即界面侧栏顺序。
func All() []Descriptor

// Get 按 ID 取描述符，不存在时返回 false。
func Get(id string) (Descriptor, bool)

// IsEnabled 判断插件是否已安装。
func IsEnabled(id string) bool

// SetEnabled 安装或移除插件，并持久化到 plugins.json。
func SetEnabled(id string, enabled bool) error
```

### 12.2 风格

```go
// CustomStylePath 返回插件风格文件的绝对路径。
func CustomStylePath() (string, error)

// LoadCustomStyle 读取插件风格内容，未安装时返回空串与 errPluginDisabled。
func LoadCustomStyle() (string, error)

// SaveCustomStyle 覆盖写插件风格文件（原子替换）。
func SaveCustomStyle(content string) error

// ActiveStyleSource 返回当前生效的风格来源：plugin / app / default。
func ActiveStyleSource() (source string, reason string)
```

生成侧改动：`loadRules()` 在取风格前先查 `ActiveStyleSource`，按 5.2 的顺序取内容。

### 12.3 计划

```go
// Schedule 是一条定时计划。
type Schedule struct {
	ID        string   `json:"id"`
	CardID    string   `json:"cardId"`
	Kind      string   `json:"kind"`    // daily | weekly
	Hour      int      `json:"hour"`
	Minute    int      `json:"minute"`
	Weekday   int      `json:"weekday"` // 1-7，daily 时为 0
	Enabled   bool     `json:"enabled"`
	Notify    bool     `json:"notify"`
	LastRun   *RunInfo `json:"lastRun,omitempty"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

// ListSchedules 返回全部计划（含指向已删除卡片的）。
func (a *App) ListSchedules() ([]Schedule, error)

// SaveSchedule 新建（ID 为空）或更新一条计划，保存前按 6.2 校验。
func (a *App) SaveSchedule(s Schedule) (Schedule, error)

// DeleteSchedule 删除一条计划，不影响已生成的报告。
func (a *App) DeleteSchedule(id string) error

// SetScheduleEnabled 切计划开关。
func (a *App) SetScheduleEnabled(id string, enabled bool) error

// SetScheduleNotify 切「生成后弹通知」。
func (a *App) SetScheduleNotify(id string, notify bool) error
```

### 12.4 生成入口改动

```go
// StartGenerate 触发一次生成。
// baseTime 为 nil 时按当前时间决定范围（手动）；非 nil 时按该时刻决定范围（定时）。
func (a *App) StartGenerate(cardID string, kind string, baseTime *time.Time) error
```

现有 `App` 上的生成相关方法需要保持前端调用兼容：老签名保留为 `StartGenerate(cardID, kind, nil)` 的包装。

### 12.5 通知与记录

```go
// NotifyResult 是通知派发结果，供界面显示。
type NotifyResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// SendReportNotification 按计划设置发一条成功通知。成功返回 OK=true。
func SendReportNotification(plan Schedule, report ReportRef) NotifyResult

// SendFailureNotification 发失败通知；retryable 决定是否带「重试」按钮。
func SendFailureNotification(plan Schedule, reason string, retryable bool) NotifyResult

// ListPushHistory 取某计划最近 20 条推送记录。
func (a *App) ListPushHistory(planID string) ([]PushRecord, error)

// RetryPush 对已存在的报告重发通知，追加一条新记录。
func (a *App) RetryPush(planID string) (NotifyResult, error)
```

### 12.6 托盘

```go
// setupTray 初始化托盘图标与菜单，只在 Windows 上调用。
func setupTray(a *App)

// quitting 标记用户已从托盘选择退出，OnBeforeClose 据此决定是否放行。
// 必须用显式状态位：Wails 的 runtime.Quit 会重新进入 OnBeforeClose，
// 若该回调恒返回 true，进程将永远退不掉。
```

## 13. 数据文件一览

全部位于 `%USERPROFILE%\.git-daily-weekly-report\app\`：

| 文件 | 归属 | 说明 | 缺失时 |
|---|---|---|---|
| `plugins.json` | 本次新增 | 已安装插件 ID 列表 | 视为全部未安装 |
| `schedules.json` | 本次新增 | 计划表 + `appLastSeenAt` | 视为无计划 |
| `push-history.json` | 本次新增 | 推送记录，按计划每组最近 20 条 | 视为无记录 |
| `style/custom-style.md` | 本次新增 | 插件那份风格 | 视为内容为空 |
| `style/report-style.md` | 既有 | 应用自带风格 | `EnsureStyle` 会补一份默认 |
| `cards.json` / `settings.json` / `secrets.json` | 既有 | 不改结构 | —— |
| `app.log` | 既有 | 错过检测、队列丢弃、覆盖冲突写在这里 | —— |

报告仍在 `..\reports\<reportDir>\<date>-<kind>.md`，位置与 front matter 格式都不变。

## 14. 失败与边界矩阵

| 场景 | 应用行为 | 用户看到 | 记录位置 |
|---|---|---|---|
| `plugins.json` 损坏 | 全部当未安装，记 warn | 侧栏只剩商城 | app.log |
| `schedules.json` 损坏 | 当无计划，记 error，**不覆盖原文件**（改名为 `.corrupt` 后新建） | 计划页空态 | app.log |
| 计划指向的卡片被删 | 不触发，卡片灰显 | 「卡片已删除」 | 界面上 |
| 计划的卡片目录被删 | 生成时报错，记 `failed` | 红点 + 原因 | schedules.json |
| 队列已满 | 丢弃第 4 条 | 「已跳过：队列已满」 | app.log |
| 应用退出时队列有任务 | 全部记 `cancelled` | 下次打开看到「已取消」 | schedules.json |
| AUMID 注册失败 | 通知静默丢弃，界面给警示条 | 插件页红色提示 | app.log |
| Toast 发出但用户关了通知 | 仍记 `ok` | 无 | push-history.json |
| 时区/系统时间被改 | 下一 tick 按新时间重新比对 | 无 | 无 |
| 休眠跨过触发时刻 | 醒来补跑一次 | 正常通知 | schedules.json |
| 应用未启动错过 | 纯静默 | 无 | app.log |
| 风格文件被外部改坏（非法编码） | 读取失败按「不可用」回落 | 状态条变黄或中性 | app.log |
| 同卡同时刻两条计划 | 都保存，都触发，一条排队 | 保存时黄色警告 | 界面上 |

## 15. 验收用例

实施完成时必须逐条验证，每条给出可观察的证据。

### 15.1 插件机制

| ID | 用例 | 期望 |
|---|---|---|
| AC-01 | 全新数据目录启动 | 侧栏只有「插件商城」，两插件显示 `未安装`、`默认关闭` |
| AC-02 | 安装自定义风格 | 侧栏出现条目，`plugins.json` 写入该 ID |
| AC-03 | 移除自定义风格 | 侧栏条目消失，`custom-style.md` 与 `schedules.json` 内容不丢 |
| AC-04 | 手工把 `plugins.json` 写成非法 JSON 后启动 | 全部未安装，启动不崩，app.log 有 warn |
| AC-05 | 直接构造 `plugins/xxx` 路由 | 回退到商城 |

### 15.2 自定义风格

| ID | 用例 | 期望 |
|---|---|---|
| AC-10 | 插件未装，生成日报 | 使用 `report-style.md` 或默认，与现状一致 |
| AC-11 | 插件已装，`custom-style.md` 为空 | 状态条黄，回落到应用自带风格 |
| AC-12 | 插件已装并写入内容，立即生成 | 使用插件风格，无需重启 |
| AC-13 | AC-12 后移除插件，再生成 | 回到应用自带风格，文件仍在 |
| AC-14 | 编辑后不保存，切侧栏 | 弹拦截确认 |
| AC-15 | 有未保存修改时点保存 | 原子写盘，状态条立即变绿 |
| AC-16 | 保存后有外部进程改文件，再保存 | 直接覆盖，app.log 有 warn |

### 15.3 调度

| ID | 用例 | 期望 |
|---|---|---|
| AC-20 | 配一条 1 分钟后的日报计划，等 | 到点触发（最多晚 30 秒），产出当日报告 |
| AC-21 | 同一条计划连跑两次 tick | 只触发一次（`scheduledFor` 去重） |
| AC-22 | 手动生成进行中触发计划 | 进入排队，手动结束后自动开始 |
| AC-23 | 排队 3 条后第 4 条触发 | 第 4 条被丢弃并记 `skipped` |
| AC-24 | 生成中从托盘退出 | 弹原生确认；确认后取消再退出 |
| AC-25 | 关闭窗口 | 窗口消失、进程存活、托盘图标在 |
| AC-26 | 托盘「打开」 | 窗口恢复并前置 |
| AC-27 | 再次双击 exe | 不启第二个进程，已有窗口前置 |
| AC-28 | 写一条计划指向不存在的 cardId 后启动 | 不触发，界面灰显 |
| AC-29 | 应用整天未启动后启动 | 界面无任何错过提示，app.log 有 `missed` 行 |
| AC-30 | 计划排队到次日才跑 | 报告范围按触发时刻的日期，不按实际运行日期 |

### 15.4 通知与记录

| ID | 用例 | 期望 |
|---|---|---|
| AC-40 | 首次运行后检查注册表 | `HKCU\...\AppUserModelId\ChthollyFan.GitReport` 存在且 DisplayName 为 GitReport |
| AC-41 | 删掉 AUMID 键后触发计划 | 界面红点，插件页有 AUMID 警示，app.log 有 error |
| AC-42 | 正常生成成功 | Toast 标题/正文按 7.3，点击打开报告 |
| AC-43 | 生成失败 | Toast 不带重试按钮，红点在应用内 |
| AC-44 | `notify=false` | 不弹 Toast，`push-history` 有一条 `skipped` |
| AC-45 | 点历史里的「重试」 | 重发 Toast，追加一条新记录 |
| AC-46 | 删掉报告文件后重试 | 提示「报告文件已不存在，无法重试」，不写记录 |
| AC-47 | 同一计划 1 分钟内手动触发两次 | 第二次不弹（节流） |
| AC-48 | 成功通知里点按钮 | 唤醒应用并打开对应报告（协议未注册时降级为无动作） |

## 16. 待实测与风险

以下是设计阶段**没有定论**、实施时必须实测的项。研究票 #18、#19 的原报告记在
`%TEMP%\wayfinder-map12\` 下，不在仓库里。

| 风险 | 影响 | 验证方式 |
|---|---|---|
| Win11 上只写 AUMID 注册表是否够 | Win11 通知机制有额外校验 | 在 Win11 上实测一次成功/失败通知 |
| 「专注助手」开启时的行为 | 通知可能被折叠进历史 | 手动开启后触发一次 |
| 用户关闭通知后 `Setting` 是否为 `DisabledForApplication` | 决定是否要读设置态做提示 | 手动关闭后检查 |
| 点击 Toast 本体（非按钮）的行为 | 可能是「无动作」 | 手动点一次 |
| Toast 正文实际可容纳行数 | 30/40 字符截断可能过短 | 用真实报告内容调 |
| 隐藏窗口后 WebView2 内存 | 长期驻留可能吃内存 | 任务管理器观察 1 小时 |
| 点 X 时任务栏图标残留 | 视觉瑕疵 | 手动复现 |
| 托盘图标 150% DPI 与 explorer 重启 | 图标消失 | 手动复现 |
| Wails 首次启动带 `--open-report` 时报告视图时序 | 可能读不到数据 | 手动构造 URI 打开 |

## 17. 与现状的差异（改动点清单）

按文件列出实施时需要动的位置，**只作评估范围用，不是实施计划**。

| 文件 | 改动 |
|---|---|
| `app/internal/plugin/plugin.go` | 新增 `Descriptor`、`Registry`、`All`/`Get`/`IsEnabled`/`SetEnabled` |
| `app/internal/store/` 新增 `plugin_state.go` | `plugins.json` 读写 |
| `app/internal/store/` 新增 `schedule.go` | `schedules.json` 读写 + 校验 |
| `app/internal/store/` 新增 `push_history.go` | `push-history.json` 读写 + 裁剪 |
| `app/internal/schedule/` 新增包 | 调度循环、命中计算、队列 |
| `app/internal/notify/` 新增包 | AUMID 注册、URI 协议注册、Toast 派发 |
| `app/internal/tray/` 新增包 | systray 初始化、菜单、`OnBeforeClose` 状态位 |
| `app/internal/generate/generate.go` | `loadRules` 走生效链；`Start` 增加 `baseTime` |
| `app/app.go` | 绑定新的 `App` 方法；启动时启调度器与托盘 |
| `app/main.go` | `HideWindowOnClose`、`SingleInstanceLock`、`OnBeforeClose`、`OnSecondInstanceLaunch`、`--open-report` 解析 |
| `app/frontend/dist/index.html` | 顶栏按钮、`plugins` 视图、三个页面、路由守卫 |
| `app/go.mod` | 新增 `fyne.io/systray`、`git.sr.ht/~jackmordaunt/go-toast/v2`（后者当前只是间接依赖） |
| `app/wailsjs/` 生成的绑定 | 由 `wails generate` 或构建自动更新，不手改 |

依赖引入属于实施阶段的事，需要单独获批。

## 18. 变更记录

| 日期 | 变更 |
|---|---|
| 2026-12-03 | 初版定稿，汇总 #13/#14/#15/#17/#18/#19/#20/#21 结论 |

