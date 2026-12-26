# llama.cpp 终端监视器方案（LLAMA_MONITOR）

日期：2026-12-27（方案，待实现）
目标：给 llama.cpp 后端（muse / minicpm5 等）一个与 `strata monitor` 界面/操作一致、信息完整的终端 TUI；
先把 llama.cpp 做好，数据层预留多引擎适配，后续再把 Strata 和其他引擎接到同一界面。

> **范围备注（2026-12-27 用户确认）**：第一期**只实现 Overview（视图 1）**，先把 Overview 的数据采集、布局/配色/按键和 `monitor.sh` 接入做完整；
> Serving / Requests / Engine / Hardware / Logs（§4.3–§4.7）与多引擎接入（§6）保留为后续设计，本期不实现。
> 为后续视图预留数据结构与日志解析，但 UI 只渲染 Overview。

## 1. 背景与问题

- 当前 `./monitor.sh` 对 `muse` / `minicpm5` 调 `mtop -llamacpp ...`（`~/.local/bin/mtop` v1.9.0）。
- `mtop` 实际只显示：GPU 利用率/显存/温度/功耗、模型列表、`TOK/S`、REQUESTS。
  - OpenCode 直连 `127.0.0.1:8081`，不走 mtop 的 4321 代理，REQUESTS 面一直为空。
  - 系统内存/CPU/磁盘、llama.cpp 槽位/上下文/缓存复用、指标明细、逐请求日志耗时、服务进程状态等都看不到。
- Strata 侧 `strata monitor --url` 有 6 个视图（Overview / Serving / Requests / Engine / Hardware / Logs），布局、配色、按键风格统一。
- 用户要求：llama.cpp 监控信息尽量完整；界面尽量与 Strata 监控一致；**先做 llama.cpp，方案先落文档**；以后考虑同一界面接入 Strata 和其他引擎。

## 2. 技术选型（已确认）

- **Go + Bubble Tea + Lip Gloss**（用户选定；与 mtop 同技术栈）。
  - 产出单个静态二进制，不依赖 Strata 私有 Python 运行时，也不依赖 `mtop`。
  - 启动快、无第三方运行时；后续多引擎共用同一套 Go UI。
  - 已确认本机有 `go 1.27.5`，可访问 Go 模块代理；`bubbletea` 最新 v1.3.11、`lipgloss` 最新 v1.1.1。
- 布局/配色/按键用 Lip Gloss 尽量复刻 Strata Textual 样式（详情见 §4），包括 24-bit 颜色：
  - 背景 `#0e1113`、主文字 `#eef1f3`
  - 强调绿 `#34d399`、蓝 `#5aa9ff`、琥珀 `#f5c56b`、红 `#f28b82`、灰 `#59636b`、面板 `#161a1d`
  - 注意：Bubble Tea/Lip Gloss 与 Textual 的渲染细节不会逐像素相同，目标是**布局、文案、标签页、按键、配色一致**。

## 3. 目录与运行方式（拟）

```text
/home/simba/sync/projects/llama-monitor/   # 本项目（独立目录 + 独立 git 仓库）
  LLAMA_MONITOR.md          # 本方案
  go.mod / go.sum
  main.go                   # 入口、参数、--once/--json/TUI 启动
  collect.go                # 采样器：HTTP + 日志 + sysfs/proc → Snapshot
  logwatch.go               # llama-server 日志增量解析
  hardware.go               # GPU/CPU/RAM/磁盘/进程
  ui.go                     # Bubble Tea Model / 视图渲染
  *_test.go                 # 单元测试
  README.md                 # 构建/使用说明（简短）
  monitor-llama             # go build 产物（二进制）

/home/simba/sync/projects/qwen4/           # 只做接入（暂不改，等第一期完成）
  monitor.sh                # muse/minicpm5 分支改为调用 llama-monitor 二进制
```

- 构建：在 `/home/simba/sync/projects/llama-monitor` 下执行
  `go build -trimpath -ldflags="-s -w" -o monitor-llama .`
- 运行：
  - `monitor-llama --url http://127.0.0.1:8081`（TUI，按 `q` 退出）
  - `monitor-llama --url ... --once`（一次性人类可读快照）
  - `monitor-llama --url ... --json`（一次性机器可读快照，供测试/其他工具）
  - 可选：`--log PATH`（默认自动从 llama-server 的 `/proc/<pid>/fd/1` 找）、`--interval 1s`、`--theme dark|light`、`--glyphs unicode|ascii`、`--no-color`、`--version`
- `monitor.sh` 只改 `muse|minicpm5` 分支（后续接入时）：
  ```bash
  LLAMA_MONITOR_BIN="${LLAMA_MONITOR_BIN:-/home/simba/sync/projects/llama-monitor/monitor-llama}"
  "$LLAMA_MONITOR_BIN" --url "http://127.0.0.1:${PORT}" & pid=$!
  ```
  仍沿用监视循环、后端变化杀旧起新、终端恢复逻辑；二进制不存在时给出构建提示并报错。
- `mtop` 不卸载，保留作为临时回退；回滚只需恢复 `monitor.sh`。

## 4. 界面设计（对齐 Strata monitor）

### 4.1 公共框架

- 备用屏 TUI，`q`/`Ctrl+C` 退出；信号/退出时 `endwin` 等价清理（Bubble Tea altscreen 自动恢复）。
- 顶部标题栏：`LLAMA.CPP  <View>` + 连接地址（`http://127.0.0.1:8081`）+ 状态标记
  - `[LIVE]` / `[STALE]` / `[DISCONNECTED]` / `[FROZEN]` / `[NO METRICS]`（无 `/metrics` 时）/ `[LOADING]`（`/health` 非 ok）。
- 标签行：
  - **本期只渲染 Overview**：标签行仅显示 `[1 Overview]`（保持标签行样式与位置，不放未实现的 2–6 空壳）。
  - 后续视图加入后按 Strata 顺序显示：`1 Overview  2 Serving  3 Requests  4 Engine  5 Hardware  6 Logs`；当前页用 `[数字 名称]` 标记并高亮绿色。
- 分隔线 `─`（宽度 ≤110 列，与 Strata 一致）。
- 底部按键提示（本期 Overview 可用）：
  `Space freeze   r refresh   t theme   ? help   q quit`
  - 窄屏自动缩写；`1-6 views`、`/ filter` 等随后续视图再加入。
- 按键（本期）：
  - `Space` 冻结/恢复刷新；`r` 立即刷新；`t` 切换 dark/light 主题；`?` 帮助；`q`/`Ctrl+C` 退出
  - `↑/↓`、`PgUp/PgDn`、`Home/End` 用于 Overview 右侧 Recent requests 表格滚动（行数超出时）；`Enter` 详情留待后续视图
  - 后续按键预留：`1`–`6` / `←`/`→` 切视图；`Tab` 切 Serving 面板；`/` 过滤 Requests/Logs
  - 终端 resize 自适应；宽/窄/矮屏降级（先保留关键数字，省略长名）。
- 小窗口（宽 <70 或高 <20）按 Strata 的紧凑样式保留核心行（Model state / 核心 tiles / Recent requests）。
- 无数据时显示 `--` / `unavailable`/**绝不编造 0**；断连保留最后快照并标记 `[STALE]`/`[DISCONNECTED]`。

### 4.2 视图 1：Overview（复刻 Strata Overview，**本期唯一实现视图**）

从上到下：
1. **Model state** 行 + 状态进度条：
   - 状态：`Idle` / `Reading` / `Generating` / `Queued` / `Error`
   - 由 `/health`、`/slots`、`/metrics` 推断：
     - `Error`：HTTP 连接失败或 `/health` 非 ok（连接断开时另用连接标记）
     - `Reading`：有 `is_processing` 槽位且 `next_token.n_decoded == 0`
     - `Generating`：有 `is_processing` 槽位且 `n_decoded > 0`
     - `Queued`：`requests_deferred > 0` 且无处理中
     - 否则 `Idle`
   - 进度：Reading 用 `processed / max(1, prompt - cache)`；Generating 用 `n_decoded / max_tokens`（或 `n_decoded + n_remain`）；Idle 无进度条。
2. **8 个 tiles**（2 行 × 4 列，带圆角边框、数值、副标题、60 点 sparkline）：
   - Speed（tok/s）：生成中用日志 `tg_3s`（或 `tg`），读 prompt 中用日志 prompt 速度；空闲用 `/metrics` 全程平均 `tokens_predicted_total / tokens_predicted_seconds_total`；副标题注明口径（`now` / `reading the prompt` / `average of the run`）。
   - GPU load：`gpu_busy_percent`（%）。
   - VRAM：`mem_info_vram_used / mem_info_vram_total`（GiB）。
   - GPU temp：hwmon 温度（`edge`，副标题可注明 junction/mem 或最热）。
   - Power：`power1_average`（W），副标题显示上限 `power1_cap`（若可用）。
   - PCIe：`current_link_speed` 映射为 `Gen4 x16`，副标题显示 max；**无吞吐量数据时吞吐显示 `--`**（不伪造；不采用伪造的 rx MB/s）。
   - CPU：系统 CPU 占用（`/proc/stat` 间隔差分，%）。
   - Disk read：根盘读 MB/s，副标题写 MB/s（`/proc/diskstats` 差分）。
3. **左侧进度条**（3 组，同 Strata 风格）：
   - `Context fill`：当前请求或最近请求的上下文占用 / `n_ctx`（显示 token 数、百分比）。
   - `Slot busy`（替代 Strata 的 Experts 条）：占用槽位 / 总槽位，附当前槽位号。
   - `System RAM`：已用 / 总量（GiB）。
4. **右侧 Recent requests 表格**（同 Strata 列名）：
   - 宽屏列：`TIME  STATUS  PROMPT  REUSED  OUTPUT  TOK/S  DURATION`
   - 窄屏缩列：`TIME  STATE  IN  OUT  TOK/S  TOOK`（按 Strata 的窄屏策略裁剪）
   - 行来源：llama-server 日志的 `print_timing` 完成记录（见 §5.3）；字样 `Done` / `Stopped`。
5. 底部按键提示。

### 4.3 视图 2：Serving（后续，本期不实现）

- 摘要：
  - `Model <alias>  READY|LOADING`
  - `In flight N   Slots occupied X/Y   Engine waiting Z`
  - `Pane: Slots  Tab switches Slots / Requests`
- 面板 **Slots**（默认）：列出 `/slots` 的每个槽位（滚动）：
  - `slot 0  Generating  req 8434  prompt 119,013  cached 116,487  processed 2,526  out 343  speed 32.1 tok/s  ctx 119,356/262,144`
  - 空闲槽显示 `Idle  n_ctx=262144  ctx used .../...`（取自 `/slots` 现存字段）。
  - 选中行 `Enter` 展开详情：n_ctx、prompt/cache/processed、`n_decoded`/`n_remain`、max_tokens、采样参数（temperature/top_p/top_k/min_p 等）、task id、状态与速度。
- 面板 **Requests**（Tab 切换）：当前 LIVE 请求（与 Requests 视图的 live 部分同源），按槽位/任务详情展示。

### 4.4 视图 3：Requests（后续，本期不实现）

- 头部摘要：`Live N / recent M   No prompt bodies`（过滤时显示 `Filter: ...`）。
- 列表 = LIVE（来自 `/slots`）+ DONE/STOPPED（来自日志历史），最新在上；`↑/↓` 选择，`Enter` 详情：
  - LIVE 行：`slot  task  state  in <prompt>  cached <reused>  done <processed>  out <n_decoded>  <tok/s>`
  - DONE 行：`task  Done/Stopped  in <prompt_total>  cached <reused>  out <output>  <duration> s`
  - DONE 详情：prompt eval 时间/速度、eval 时间/速度、total time、graphs reused、时间戳、slot、task。
  - 过滤 `/`：按 task id / 状态 / 文本过滤（同 Strata 的简单子串过滤）。
- 保留最近 50~200 条历史（内存）；不保存 prompt/生成正文（llama-server 日志本身也没有）。

### 4.5 视图 4：Engine（后续，本期不实现）

（可滚动）展示模型与引擎事实，全部来自 `/props`、`/metrics`、`/slots`、进程命令行：
- **Model / Config**：
  - alias、`model_ftype`（量化）、`build_info`、模型路径、`n_ctx`、`total_slots`、modalities、chat template 能力（工具/推理 effort 等）
  - 进程启动参数（`-ngl 99 -fa on -c 262144 -np 1 -t 6 --metrics` 等）；从 `/proc/<pid>/cmdline` 读取
  - 采样默认参数：temperature、top_k、top_p、min_p、repeat_last_n/penalty、max_tokens 等 `/props.default_generation_settings.params`
- **Rates**：
  - Answer speed（平均 decode）= `tokens_predicted_total / tokens_predicted_seconds_total`
  - Prompt speed（平均 prefill）= `prompt_tokens_total / prompt_seconds_total`
  - Cache reuse = `prompt_tokens_cached_total / (prompt_tokens_cached_total + prompt_tokens_total)`
  - `requests_processing`、`requests_deferred`、`n_busy_slots_per_decode`
  - 可选近 1s 窗口实时速率（计数器差分）
- **Totals（server lifetime）**：
  - prompt tokens、cached prompt tokens、predicted tokens、prompt seconds、predicted seconds、n_decode calls、n_tokens_max、KV preemptions（次数+token）、spec decode（drafts / draft tokens / accepted，含接受率）、prompt cache disk（files/bytes/saves/loads/evictions/skips 按 reason）
- **Raw metrics**（可选折叠/滚动）：`/metrics` 全部 `llamacpp:*` 指标名、值、HELP 摘要，便于排查。
- 缺失 `/metrics` 时：明确显示 `Metrics unavailable (start server with --metrics)`，其他视图仍工作。

### 4.6 视图 5：Hardware（后续，本期不实现）

- **GPU**（设备信息静态缓存 + 传感器实时）：
  - 名称（`rocm-smi --showproductname` 的 Card Series 优先，失败回退 `lspci` / sysfs PCI ID；启动时取一次）
  - PCI 地址/driver
  - 利用率、VRAM used/total（MiB/GiB 与 %）、GTT used/total
  - 温度：edge / junction / mem（按 hwmon label 映射）
  - 功耗 current / cap（W）；风扇 RPM / max / PWM%；时钟 sclk/mclk/fclk
  - PCIe 当前链路 Gen/width 与 max
- **CPU**：型号、核数/线程数、总占用、每核占用（紧凑条/百分比）、load average 1/5/15
- **Memory**：RAM used/total/available（GiB）、Swap used/total
- **Disk**：根分区 used/total/%、读/写 MB/s
- **llama-server 进程**：PID、RSS、PSS、CPU%、线程数、运行时长、命令行、日志路径
- 保留最近硬件历史 sparkline（与 Overview 共用）。

### 4.7 视图 6：Logs（后续，本期不实现）

- 显示 llama-server 日志尾部（默认跟随最新，`↑/↓`/PgUp/PgDn/Home/End 翻看，`End` 或 `f` 跟随；过滤 `/`）。
- 行内容 = 原始日志行截断到窗口宽度（不做敏感信息脱敏：本机服务日志无 prompt 正文；若未来发现敏感内容再加过滤）。
- 顶部显示日志路径与读取状态；日志文件截断/轮转时自动重新打开并归零 offset。
- 无日志文件时显示 `Log unavailable: <path>`。

## 5. 数据来源与计算口径（已在本机实测确认）

> 本期 Overview 需要：§5.1 的 `/health` `/props` `/slots` `/metrics`、§5.2 状态/速度口径、§5.3 仅用于 Recent requests 与活跃 prefill/decode 速度（无需为后续视图建完整历史）、§5.4 仅取 Overview tiles/bars 所需硬件值（GPU/CPU/RAM/磁盘；进程 RSS/PSS 等留给 Hardware 视图）。

### 5.1 HTTP（`--url`，默认 `http://127.0.0.1:8081`，直连，不走代理）

- `GET /health`：`{"status":"ok"}`（llama.cpp `status`，无 model 字段）
- `GET /props`：模型 alias、ftype、path、build_info、total_slots、modalities、`default_generation_settings { n_ctx, params }`、chat_template_caps
- `GET /slots`：槽位数组；关键字段：
  `id`、`is_processing`、`id_task`、`n_ctx`、`n_prompt_tokens`、`n_prompt_tokens_processed`、`n_prompt_tokens_cache`、`params`、`next_token[{has_next_token,n_remain,n_decoded}]`
- `GET /metrics`（需 serve 脚本带 `--metrics`，当前 `serve-muse.sh`/`serve-minicpm5.sh` 已有）：
  `llamacpp:*` 计数器/仪表，解析 HELP/TYPE；不依赖字段顺序，缺失字段按 `--`。
- 请求超时 1s 左右，失败标记断连/陈旧，不阻塞 UI 按键（采集放 goroutine，UI 只读快照）。

### 5.2 槽位/状态口径

- `Idle`：所有 `is_processing=false`
- `Reading`：`is_processing=true` 且 `next_token[0].n_decoded == 0`（或日志最新活跃任务为 `prompt processing`）
- `Generating`：`is_processing=true` 且 `n_decoded > 0`（或日志活跃任务为 `n_gen`）
- 上下文占用：`ctx_used = slot.n_prompt_tokens`（实测：generate 阶段 `n_prompt_tokens = cache + processed + n_decoded`；Reading 阶段为总 prompt）
  - 空闲时取最近完成请求的 `ctx_after`（日志 `release: n_tokens = ...`）；无则 `--`
- Reading 进度：`processed / max(1, n_prompt_tokens - n_prompt_tokens_cache)`（不采用日志中把缓存计入 percent 的 `progress`）
- Generating 进度：`n_decoded / (n_decoded + n_remain)`，缺失时用 `params.max_tokens`
- 速度：
  - Generating：日志最新 `n_gen = N, tg = X t/s, tg_3s = Y t/s` 的 `tg_3s`（取不到则 `tg` / 计数器差分）
  - Reading：日志 `prompt processing ... / R tokens per second` 的最近值
  - Idle：`/metrics` 全程平均 decode 速度
- 所有派生指标保留原始值兜底，不把估算当实测；UI 标注口径。

### 5.3 日志解析（逐请求 + 实时速度）

- 日志路径：`/proc/<llama-server pid>/fd/1` readlink 得到（model-switch 用 `> "$log"` 重定向）；失败时回退 `/tmp/opencode/muse-model.log` / `/tmp/opencode/minicpm5-model.log`（按 `--backend` 或现有文件 mtime 选择），也可 `--log` 显式指定。
- 进程定位：扫描 `/proc/*/cmdline` 找 basename `llama-server` 且 `--port <PORT>` 匹配；找不到时只显示 HTTP/硬件部分。
- 增量读取：记录 offset；启动时最多回填尾部 ~512 KiB；日志被截断/替换时重置；按行解析（半行缓存）。
- 行格式（本机日志实测）：时间前缀 `分钟.秒.毫秒.微秒`（相对进程启动），如 `10.15.867.473 I slot print_timing: id 0 | task 5028 | ...`；用进程启动 epoch（`/proc/<pid>/stat` starttime + `/proc/stat` btime）换算日志行的墙钟时间。
- 解析规则：
  - `launch_slot_: id S | task T | processing task` → 建立任务 T（slot S、开始时间）
  - `prompt processing, n_tokens = N, progress = P, t = T s / R tokens per second` → 活跃 prefill 速度/进度
  - `n_gen = N, tg = X t/s, tg_3s = Y t/s` → 活跃 decode 速度
  - `prompt eval time = A ms / N tokens ( ... , R tokens per second)` → prompt eval 统计
  - `eval time = A ms / N tokens ( ... , R tokens per second)` → output tokens=N、decode tps=R
  - `total time = A ms / N tokens` → duration
  - `graphs reused = N` → graphs 复用
  - `slot release: id S | task T | stop processing: n_tokens = C, truncated = 0` → 完成：
    - `ctx_after = C`
    - `output = eval tokens`
    - `prompt_total = max(output, C - output)`（近似口径，实测与 cache+processed+prompt_eval 一致/差 ≤1 token）
    - `reused = max(0, prompt_total - prompt_eval_tokens)`
    - 无 `eval time` 记录的任务标记 `Stopped`
  - `srv stop: cancel task, id_task = X` → 记录取消；若能对上任务则标 `Stopped`
- 历史任务上限：保留最后 200 条完成记录；只保留明细（无正文）。

### 5.4 硬件/系统采样（无需 root，直接读 sysfs/proc）

- GPU：`/sys/class/drm/card*/device/`（本机 `card1`，PCI `0000:03:00.0`，driver `amdgpu`）
  - `gpu_busy_percent`、`mem_busy_percent`
  - `mem_info_vram_total/used`、`mem_info_gtt_total/used`
  - `hwmon/hwmon*/temp{1,2,3}_input` + label（edge/junction/mem）、`power1_average`、`power1_cap`、`fan1_input`、`fan1_max`、`freq1_input`（sclk）、`freq2_input`（mclk）、`pp_dpm_fclk`（可选）
  - `current_link_speed/current_link_width/max_link_speed/max_link_width`
- 系统：`/proc/stat`（总/每核 CPU 差分）、`/proc/meminfo`、`/proc/loadavg`、`/proc/cpuinfo`（型号/物理核）、`/proc/mounts` + `statvfs`（根分区）、`/proc/diskstats`（根块设备读写差分）
- 进程：`/proc/<pid>/status`（VmRSS、Threads）、`/proc/<pid>/smaps_rollup`（Pss）、`/proc/<pid>/stat`（utime/stime 差分）、`/proc/<pid>/cmdline`
- 采样周期默认 1s；sparkline 保留最近 60 点。首次采样无差分值时显示 `--`，第二拍起有 CPU/磁盘/进程速率。

## 6. 未来多引擎接入（预留，不提前抽象过度）

- 先定义统一 UI 消费的 `Snapshot` 数据结构（模型/状态/slots/requests/rates/metrics/hardware/history/log），UI 渲染不直接访问 HTTP、日志或 sysfs。
- 采集层接口（Go interface，简单）：
  ```go
  type Source interface {
      Name() string
      Poll(ctx context.Context) (Snapshot, error)
  }
  ```
- 现阶段只实现 `llamacppSource`；后续引擎（Strata / 其他）新增目录/adapter，将各自数据（如 Strata `monitor --json` 遥测或 HTTP `/metrics`）映射到同一 Snapshot；UI/按键/视图复用。
- 不在本期做 `source` 选择器/多后端热切；等第二个引擎接入时再定义 `--source` 或由 `monitor.sh` 传参。

## 7. 验证计划（实现阶段执行）

1. `cd /home/simba/sync/projects/llama-monitor && go test ./...`：单元测试覆盖
   - `/metrics` 解析、缺失字段
   - `/slots` 状态推断（Idle/Reading/Generating/Queued）、上下文/进度公式
   - 日志行解析、任务组装、完成明细派生、截断/轮转
   - 硬件 sysfs/proc 解析（固定夹具）
   - JSON 快照结构与无伪造 0
2. 真实服务（当前 muse 在 8081）：
   - `monitor-llama --url http://127.0.0.1:8081 --once` 与 `--json` 输出字段对比 `curl /props /slots /metrics` 实测值；
   - `go build` 产物检查（`-trimpath -ldflags="-s -w"`，`file` 静态/动态链接确认）。
3. TUI 伪终端捕获（pty，80×24 与 120×36）：
   - 仅 Overview 截图检查：标题/标签行/分隔线、Model state 进度条、8 个 tiles + sparkline、3 条 bars、Recent requests 表格、底部按键；无乱码/截断/窗口溢出。
   - 按键：`Space` 冻结与恢复、`r` 刷新、`t` 主题、`?` 帮助、`q` 退出、`↑/↓` 滚动 recent 表；resize（宽→窄、矮屏）不崩。
   - 与服务端 `monitor.sh` 联调：`muse` 分支派发到 `monitor-llama`，后端切到 loading/stopped 时旧进程退出且终端恢复；stub 测试不依赖真实后端。
4. 脚本/配置验证：`bash -n monitor.sh`、`git diff --check`；备份/回滚文件核对。

## 8. 改动清单、备份与回滚（实现时）

- 新增（独立项目 `/home/simba/sync/projects/llama-monitor/`）：Go 源码、go.mod/go.sum、测试、简短 README、`go build` 产物 `monitor-llama`。
- 修改（qwen4 仓库，后续接入时）：`monitor.sh`（muse/minicpm5 分支改调 `llama-monitor/monitor-llama`；头部注释/依赖说明同步）；`DEPLOY.md` §4.20 当前配置速查、`README.md` 当前状态；`serve-muse.sh`/`serve-minicpm5.sh` 头注释里的 mtop 字样；`CHANGELOG.md` 顶部新增条目（记录前后值、备份、回滚、生效条件、验证）。
- 备份约定（qwen4 侧）：`/tmp/opencode/<file>.bak.before-llama-tui-20261227`（已对 `monitor.sh`、`CHANGELOG.md`、`DEPLOY.md`、`README.md`、`serve-muse.sh`、`serve-minicpm5.sh` 备份）。
- 回滚：`cp` 对应备份；`monitor.sh` 恢复后即回到 `mtop`；独立项目目录可整体保留或删除。
- 生效条件：下次启动 `./monitor.sh` 即用新脚本；`--metrics` 已是现有启动参数，无需重启后端/不影响当前会话。Strata 侧 `monitor.sh` 分支不动。

## 9. 里程碑

1. 方案文档（本文）
2. Go module 初始化 + 数据采集（Overview 所需 HTTP/日志/硬件）+ `--once/--json` + 单元测试
3. Bubble Tea **Overview 单视图** + 按键/主题/滚动 + pty 截图验证
4. 接入 `monitor.sh`、回退 `mtop` 分支保留、文档/CHANGELOG 同步
5. 后续（不在本期）：其余五个视图（Serving / Requests / Engine / Hardware / Logs）；Strata/其他引擎 adapter 接入同一 UI
