# llama-monitor

llama.cpp 后端（muse / minicpm5 等）的终端监控 TUI，界面与 `strata monitor` 的 Overview 对齐。
第一期只实现 Overview（视图 1）；方案与后续设计见 `LLAMA_MONITOR.md`。

## 构建

```bash
cd /home/simba/sync/projects/llama-monitor
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o monitor-llama .
```

Go 1.27+；依赖 Bubble Tea v1.3.11、Lip Gloss v1.1.1。

## 运行

```bash
./monitor-llama --url http://127.0.0.1:8081
./monitor-llama --url http://127.0.0.1:8081 --once   # 一次性纯文本快照
./monitor-llama --url http://127.0.0.1:8081 --json   # 一次性 JSON 快照
./monitor-llama --version
```

### 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--url` | `http://127.0.0.1:8081` | llama.cpp server 地址 |
| `--log` | 自动探测 | llama-server 日志；默认从 `/proc/<pid>/fd/1` 或 `/tmp/opencode/{muse,minicpm5}-model.log` 查找 |
| `--interval` | `1s` | 轮询间隔 |
| `--once` | | 输出一次纯文本 Overview 后退出 |
| `--json` | | 输出一次 JSON `Snapshot` 后退出 |
| `--theme` | `dark` | `dark` 或 `light` |
| `--glyphs` | `unicode` | `unicode` 或 `ascii` |
| `--no-color` | | 关闭 TUI 的 ANSI 颜色 |
| `--version` | | 打印版本 |

### 按键

| 按键 | 作用 |
| --- | --- |
| `Space` | 冻结 / 恢复自动刷新（冻结时 `r` 仍可手动拉取一次，标记保持 `[FROZEN]`） |
| `r` | 立即刷新 |
| `t` | 切换 dark / light 主题 |
| `?` 或 `Esc` | 显示 / 关闭按键帮助 |
| `↑`/`↓`、`k`/`j`、`PgUp`/`PgDn`、`Home`/`End` | 滚动 Recent requests 列表 |
| `q` / `Ctrl+C` | 退出 |

## 数据来源与显示原则

- HTTP：`/health`、`/props`、`/slots`、`/metrics`（1.2s 超时，直连，不走代理）。
- 日志：增量读取 llama-server 日志，解析 task 速度与 release 记录；`print_timing` 行前缀按进程启动时间换算为 `分.秒.毫秒.微秒`。
- 硬件：sysfs `/sys/class/drm/card*/device`（GPU、显存、温度、功耗、PCIe 链路）+ `/proc`（CPU、内存、磁盘、进程）。首次硬件采样没有 CPU/磁盘差分，显示 `--`；第二次轮询起显示速率（不在启动前预热）。
- 缺失数据一律显示 `--` / `unavailable`，不伪造 0。PCIe 仅显示链路（如 `Gen4 x16`），吞吐不可得时为 `-- MB/s`。
- 窗口宽度 `<70` 或高度 `<22` 自动切换为紧凑布局（迷你卡片 + 精简表格/底栏）；过窄时按优先级裁剪 Recent requests 列并为底栏保留退出提示。

## 测试

```bash
go test ./...
gofmt -l .
go vet ./...
```

覆盖指标解析/速率、日志解析/截断/轮转/回填、硬件 sysfs/差分、状态推导（Reading/Generating/Queued/Idle/Error）/陈旧与断连/loading、布局宽高约束/紧凑/ASCII/主题/滚动/按键。
