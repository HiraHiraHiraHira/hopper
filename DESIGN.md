# Hopper Design System (`DESIGN.md`)

> 冻结视觉宪法（Paved Road 真源：[src/styles.css](src/styles.css)）。双主题：**Silk & Obsidian**（Light） / **Carbon Ink**（Dark）。

## 1. 色板与语义角色（Signal-Only）

| 角色 | Light（Silk & Obsidian） | Dark（Carbon Ink） | 用途 |
| :--- | :--- | :--- | :--- |
| `--bg-sidebar` / `--bg-canvas` | `#f4f4f6` / `#fbfbfc` | `#0e0f12` / `#131418` | 侧栏与主工作区底色 |
| `--bg-surface` / `--bg-stage` | `#ffffff` / `#f2f2f5` | `#181a1f` / `#101115` | 卡片面板与预览画布 |
| `--border-subtle` / `default` / `strong` | `rgba(9,9,11,.075/.12/.22)` | `rgba(255,255,255,.075/.12/.22)` | 1px 发丝分层，优先于大阴影 |
| `--text-primary` / `secondary` / `tertiary` | `#09090b` / `#52525b` / `#8a8a96` | `#f4f4f6` / `#9a9da8` / `#676b78` | 正文、辅助说明与弱元数据 |
| `--cta-bg` / `--cta-text` | `#18181b` / `#ffffff` | `#f4f4f6` / `#09090b` | 唯一实心主行动（Obsidian / Chalk） |
| `--accent` / `--accent-text` | `#2557d6` / `#1e46b5` | `#5b8cff` / `#8bb0ff` | 焦点环、选中徽章与链接信号 |
| `--ok` / `--warn` / `--danger` | `#16804a` / `#b45309` / `#c82829` | `#22a062` / `#d9822b` / `#dc4c4c` | 仅表达真实状态、缺依赖与报错 |

## 2. 字体栈与排印刻度

- `--font-sans`：`"Segoe UI Variable", "Noto Sans SC", system-ui, -apple-system, sans-serif`（`font-optical-sizing: auto`）
- `--font-code`：`"Cascadia Mono", Consolas, ui-monospace, monospace`（路径、配方 ID、命令）
- 尺寸层级：`--text-metric: 28px` / `--text-heading: 15px` / `--text-body: 13.5px` / `--text-caption: 12px`
- 所有数值、尺寸、步数、显存与时间必挂 `.num`（`tabular-nums`）；外框默认 `user-select: none`，仅输入框与日志加 `.selectable`。

## 3. 间距、圆角与层级

- **4/8pt 间距刻度**：`--space-1: 4px` · `--space-2: 8px` · `--space-3: 12px` · `--space-4: 16px` · `--space-6: 24px` · `--space-8: 32px` · `--space-12: 48px`
- **圆角刻度**：`xs: 6px`（控件/徽章）· `sm: 8px`（列表项/分段器）· `md: 10px`（面板/画布框）· `lg: 14px`（弹窗）· `pill: 9999px`（筛选胶囊）
- **Z-Index 分层**：drawer `80` → modal `90` → lightbox `100` → toast `200` → context-menu `300`；动效仅用 `--dur-fast: 120ms` / `--dur-base: 180ms` + `--ease-out` / `--ease-drawer`。

## 4. 按钮层级与诚实控件态

- **实心主按钮 `.btn.primary`**：每个视图同时仅服务 1 个核心拍板动作（如 Studio「运行配方」、Inbox 右侧单条「放行生成 / 采纳此配方」）。
- **批量高影响操作降权**：如 Inbox 左侧「批量放行」一律用描边次级 `.btn.sm`，严禁与右侧实心主按钮双主冲突诱发误触。
- **次级与危险操作**：`.btn`（默认描边）、`.btn.ghost`（辅助图标/轻量链接）、`.btn.danger`（中断/移入回收站）；无修改时提交按钮诚实禁用（如设置页「已是最新」）。

## 5. 原生桌面体验与隐式快捷键

- 无边框顶栏右侧预留 `var(--mygo-titlebar-right, 144px)` 安全距；亮色模式切入暗房灯箱时同步 `SetWindowButtonsTheme("dark")` 反色窗口控制图标。
- 全局拦截 WebView 默认右键菜单（仅输入框、可编辑区与 `.selectable/pre/code` 活跃选区放行系统复制粘贴）；自定义菜单通过 `clampMenuPosition` 防视口溢出翻折。
- **隐式快捷键原则**：主按钮内禁塞廉价 `<kbd>` 角标（保留 `title="Ctrl+Enter"` 悬停提示与全局快捷键监听）；所有弹窗/抽屉/灯箱均支持 `Esc` 关闭。

## 6. Paved Road 分流边界（Type 2 vs Type 1）

- **Type 2（直接落码）**：沿用既有 `src/styles.css` Token、组件原语与双列/三列工作台骨架，新增小功能、字段或弹窗；完成后跑单测、构建与术语机检。
- **Type 1（先视觉对比拍板）**：修改 `:root` / `[data-theme="dark"]` 全局色板与字阶、新增全新视觉原语、或推翻页面主骨架；必须先产出双主题对比图交人类拍板后再合入。
