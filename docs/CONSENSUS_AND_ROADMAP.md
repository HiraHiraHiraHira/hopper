# Hopper 架构共识与演进路线图

本文档记录 **Hopper** 的核心产品定位、架构边界、v1 已交付基线，以及后续分阶段的演进方向，作为人与 AI Agent 长期协作的统一交接依据。

---

## 一、产品定位与核心原则（不可退让的底线）

Hopper 是构建在标准 ComfyUI 与可插拔本地命令行引擎之上的 **本地优先创意工作室 & Agent 原生工作流队列**。

1. **ComfyUI 专注节点执行，Hopper 专注创作体验与人机交接**
   - Hopper 不替代 ComfyUI 的节点图运行时，也不在代码里重写扩散模型推理逻辑。
   - 任何 ComfyUI 导出的 `workflow_api.json`，配上声明式 `schema.json`，即成为一份带类型定义的 **配方（Recipe）**，在桌面创作台、无头 CLI 与原生 MCP 中自动共享，无需改代码或重编译。
2. **一套纯 Go 核心，驱动三个平等入口**
   - 同一个纯 Go 核心（`internal/*`）同时支撑：
     - **Hopper 桌面端**（MyGo + React 原生 WebView 应用，空闲 0 显存）；
     - **Hopper CLI**（`hopper ... --json`，无头可脚本化）；
     - **Hopper MCP**（`hopper mcp`，零第三方依赖的 JSON-RPC 2.0 stdio 服务，15 个工具）。
   - 关闭桌面窗口绝不阻塞 CLI 或 AI Agent 通过 MCP 执行任务。
3. **人机协同的 LOA 放行边界（收件箱 Inbox）**
   - AI Agent 负责探索创意方向、起草参数组合或提议新工作流，并推送到 `~/.hopper/inbox/*.json`（通过 `hopper draft push`、`hopper_push_draft` 或 `hopper_register_recipe(require_approval: true)`）。
   - 由人在桌面收件箱里直观审校、微调参数，再单条或批量放行进入单卡串行队列执行。
4. **文件优先的分镜板与血缘追踪（Projects）**
   - 项目资产以透明 JSON 文件保存（`~/.hopper/projects/<slug>/project.json`）。
   - 每次生成都会自动记录所用配方 / 外部引擎 ID、最终生效参数、随机种子、创建者、阶段（`reference → draft → selected → final`）以及 `source_asset_id` 父子血缘——即便跨引擎流转（例如 ComfyUI 出图 → 外部 SeedVR2 超分 → 视频 / 配音）血缘链依然不断。
5. **单卡显存纪律与仓库零硬编码**
   - 桌面端、CLI、MCP 共享同一把跨进程 GPU 独占锁（`Local\HopperGPUExecutionMutex`），确保在 8 GB 等单卡显存环境下多端并发绝不撞车；异常退出由系统内核自动回收锁。
   - 仓库代码（`src/`、`cmd/`、`internal/`）中不允许出现本机路径、用户名或写死的配方 / Runner ID；全部机器相关配置统一隔离在 Git 之外的 `~/.hopper/config.json`。

---

## 二、v0.1.x 已交付基线（v1 共识 100% 落地）

| 核心支柱 | 状态 | 已实现能力 |
| :--- | :--- | :--- |
| **动态工作流配方引擎** | 已完成 | 声明式 `schema.json + workflow_api.json`、自动推断 Schema、最多 3 枚 LoRA 链动态注入、一键另存变体、前端按能力动态匹配配方与 Runner（`recipeMatch.ts`，零 ID 硬编码） |
| **LOA 人机交接收件箱** | 已完成 | 文件化草稿与新工作流提案、参数微调、单条与批量多选放行/归档（批量放行严格走单卡 FIFO 队列） |
| **项目分镜板与暗房灯箱** | 已完成 | 阶段筛选、跨引擎 `source_asset_id` 血缘追踪、独立不透明暗房灯箱（窗口控制图标反色）、1:1 像素缩放、双图对比滑块、纯 Go PNG 元数据读取、一键复现参数到创作台 |
| **资产拖放体检与安全导入** | 已完成 | `hopper inspect` / `hopper import` 与窗口拖放体检单：头文件指纹识别、ComfyUI `/object_info` 依赖预检、安全复制优先与可选回收站清理、个人 LoRA 元数据侧挂 |
| **原生感桌面交互与动态下拉** | 已完成 | 冻结视觉宪法（[`DESIGN.md`](../DESIGN.md)）、拦截 WebView 默认右键菜单并提供防溢出自定义右键菜单、启动按 `/object_info` 动态填充模型/LoRA 下拉选项 |
| **ComfyUI 原生 HTTP/WS 客户端** | 已完成 | 零依赖 RFC 6455 WebSocket 实时步数与中间预览流、即时中断、`json.RawMessage` 兼容视频/音频/文本异构 `/history` 输出、大模型冷启动与长视频超时加固 |
| **可插拔外部引擎 Runner** | 已完成 | 安全 argv 参数模板替换（`{{key}}`、`{{output}}`）、必填参数校验、重显存任务自动先卸载 ComfyUI、图片/视频/音频本地文件选择器、实时画布支持音频播放器与 3D 网格卡片 |
| **开箱探测与可视化设置** | 已完成 | `hopper init` 与设置页一键自动探测本机 ComfyUI、解析 `extra_model_paths.yaml` 共享模型目录与本地润色 LLM 端点；支持在设置页直接可视化增删改 `services` 与 `runners` |
| **Agent 生态与自动发版** | 已完成 | 15 个原生 Go MCP 工具、便携 `skills/hopper/SKILL.md`、Windows CI（Go 单测 + Node 22 前端单测 + CLI + MyGo 桌面端真编译）及推送 `v*` 标签自动发布 GitHub Release（NSIS 安装包、桌面便携 ZIP、CLI 独立 ZIP、`SHA256SUMS.txt`） |

---

## 三、v1 刻意守住的边界（暂不提前塞入）

为了保持 v1 轻量、稳定、好维护，以下能力在 v0.1.x 中**刻意留白**：

- 应用内画布涂抹 Mask / 局部重绘编辑器；
- 外部素材抓取联动（如 `harvest` 采集参考图直接入项目）；
- 本地 LoRA 训练 Runner 预设；
- SQLite WAL 检索索引（资产量在千级以下时，纯 `project.json` 更透明简单）；
- 除 `lock_other.go` 之外的完整 macOS / Linux 原生系统适配层。

---

## 四、后续三条演进路线

### 路线 A：UI/UX 手感打磨与审美偏好沉淀（与 `haystack` 协同推进）
不提前空想抽象的设计规范，而是等 `haystack` 工作流成型后，把 Hopper 作为第一块实战靶场——边用 Hopper 干真实创作、边修改别扭的交互，同时反向纠偏 `haystack` 并沉淀稳定的 UI/UX 偏好：
- ~~常用画幅比例快捷行（`3:4`、`16:9`、`1:1`、`9:16`）与保比例网格搜索~~（已交付）；
- ~~高频键盘快捷键（`Ctrl+Enter` 提交生成、灯箱 `←/→` 切图、`Esc` 关闭）~~（已交付，主按钮保留隐式 `title` 提示）；
- 结合真实使用截屏持续优化创作台、收件箱、项目板与设置页的信息密度和留白节奏。

### 路线 B：开源通用化与跨平台（v0.2 方向）
- ~~启动时动态查询 ComfyUI `/object_info`，按用户本机实际安装的底模 / VAE / LoRA 列表自动填充下拉选项~~（已交付，持续打磨离线回退体验）；
- 将 Windows 专属系统调用（`explorer.exe`、`cmd.exe`、`Windows.Forms`、`taskkill` 等）按 `*_windows.go` / `*_darwin.go` / `*_linux.go` 拆分，支持 macOS 与 Linux 原生打包；
- 当画廊与项目资产增长到数千级时，引入可选的 SQLite WAL 侧挂索引加速全文检索。

### 路线 C：旗舰创意工作室差异化能力（v0.3+ 方向）
- **画布 Mask 局部重绘编辑器**：内置涂抹/擦除蒙版画笔，直接对接 ComfyUI 局部重绘配方；
- **分镜板 → 剪辑软件一键导出**：把项目里标为 `final` 的图片、视频、配音与配乐一键生成剪映草稿（例如通过 MCP 联动）；
- **批量参数 / LoRA 权重对比矩阵（XYZ 宫格）**：一键跑多组权重或提示词对照实验，直接入项目板横向挑片；
- **生态联动与炼丹扩展**：接入 `harvest` 参考图采集流，以及共享同一把单卡 GPU 锁的本地 LoRA 训练 Runner。
