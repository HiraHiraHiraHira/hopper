import React, { useState } from "react";
import {
  Copy,
  Cpu,
  ExternalLink,
  HardDrive,
  Play,
  RefreshCw,
  Settings,
  Square,
  Thermometer,
  Trash2,
} from "lucide-react";
import { HopperService, type TelemetrySnapshot } from "../mygo";
import type { ContextMenuItem } from "../components/ContextMenu";
import { Sparkline } from "../components/Sparkline";

interface HardwareViewProps {
  telemetry: TelemetrySnapshot | null;
  vramHistory: number[];
  tempHistory: number[];
  onRefresh: () => Promise<void>;
  onGoSettings: () => void;
  onOpenContextMenu: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onNotify: (msg: string) => void;
}

const GROUP_TITLES: Record<string, string> = {
  visual: "视觉与视频引擎",
  llm: "本地大模型",
  audio3d: "音频、写歌与 3D",
};

export const HardwareView: React.FC<HardwareViewProps> = ({
  telemetry,
  vramHistory,
  tempHistory,
  onRefresh,
  onGoSettings,
  onOpenContextMenu,
  onNotify,
}) => {
  const [busyKey, setBusyKey] = useState<string>("");
  const [showDesktopProcs, setShowDesktopProcs] = useState(false);

  const gpu = telemetry?.gpu;
  const allProcs = telemetry?.processes || [];
  const isDesktopProc = (name: string, mem: number) =>
    mem === 0 || /^(brave|chrome|msedge|msedgewebview2|firefox|dwm|explorer)\.exe$/i.test(name);
  const computeProcs = allProcs.filter((p) => !isDesktopProc(p.name, p.used_mib));
  const desktopProcs = allProcs.filter((p) => isDesktopProc(p.name, p.used_mib));
  const disks = telemetry?.disks || [];
  const services = telemetry?.services || [];

  const grouped = services.reduce<Record<string, typeof services>>((acc, s) => {
    const g = s.group || "visual";
    if (!acc[g]) acc[g] = [];
    acc[g].push(s);
    return acc;
  }, {});

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
      {/* Swiss 3-Column Telemetry Strip */}
      <div>
        <div className="metric-strip">
          <div className="metric-cell">
            <div className="metric-label">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <Cpu size={13} />
                显存占用
              </span>
              <span className={`tag ${gpu?.safe_for_heavy ? "ok" : "warn"}`}>
                {gpu?.safe_for_heavy ? "空间充足" : "显存紧张"}
              </span>
            </div>
            <div className="metric-value num">
              {gpu?.ok ? gpu.used_mib : "—"}
              <span style={{ fontSize: 13, fontWeight: 450, color: "var(--text-tertiary)", marginLeft: 6 }}>
                / {gpu?.ok ? `${gpu.total_mib} MiB (${gpu.used_pct.toFixed(1)}%)` : "无 GPU"}
              </span>
            </div>
            <div className="metric-sub num">
              {gpu?.ok ? `可用 ${gpu.free_mib} MiB · GPU 负载 ${gpu.gpu_util_pct}%` : gpu?.error || "等待 nvidia-smi"}
            </div>
            <Sparkline data={vramHistory} max={100} />
          </div>

          <div className="metric-cell">
            <div className="metric-label">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <Thermometer size={13} />
                核心温度
              </span>
              <span className={`tag ${telemetry?.comfy_online ? "ok" : ""}`}>
                {telemetry?.comfy_online ? "ComfyUI 在线" : "ComfyUI 待机"}
              </span>
            </div>
            <div className="metric-value num">
              {gpu?.ok ? `${gpu.temp_c}°C` : "—"}
            </div>
            <div className="metric-sub">{gpu?.gpu_name || "本地 GPU"}</div>
            <Sparkline data={tempHistory} max={90} />
          </div>

          <div className="metric-cell">
            <div className="metric-label">
              <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
                <HardDrive size={13} />
                磁盘余量
              </span>
              <button className="btn ghost icon-only" onClick={onRefresh} title="刷新">
                <RefreshCw size={12} />
              </button>
            </div>
            <div style={{ marginTop: 4 }}>
              {disks.map((d) => (
                <div key={d.drive} className="disk-row">
                  <div className="disk-head num">
                    <span style={{ fontWeight: 550 }}>{d.drive}</span>
                    <span>
                      剩 {d.free_gib.toFixed(1)} GiB / {d.total_gib.toFixed(0)} GiB
                    </span>
                  </div>
                  <div className="progress-track">
                    <div className="progress-fill" style={{ width: `${Math.min(100, d.used_pct)}%` }} />
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>

        {/* Quiet Single-Row GPU Compute Process Footer */}
        <div
          className="panel"
          style={{
            padding: "10px 16px",
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            gap: 12,
            flexWrap: "wrap",
          }}
        >
          <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <span className={`status-dot ${computeProcs.length === 0 ? "ok" : "warn"}`} />
            <span className="caption" style={{ color: "var(--text-primary)" }}>
              {computeProcs.length === 0
                ? "当前无重型 AI 计算进程占用显存，GPU 处于空闲就绪状态。"
                : `检测到 ${computeProcs.length} 个 GPU 计算进程：`}
            </span>
            {computeProcs.map((p) => (
              <span key={p.pid} className="tag code-text">
                {p.name} ({p.used_mib} MiB)
                {p.can_kill && (
                  <button
                    className="btn ghost"
                    style={{ height: 16, padding: "0 4px", fontSize: 11 }}
                    onClick={async () => {
                      await HopperService.killGPUProcess(p.pid);
                      await onRefresh();
                      onNotify(`已结束进程 ${p.name}`);
                    }}
                  >
                    ×
                  </button>
                )}
              </span>
            ))}
            {desktopProcs.length > 0 && (
              <button
                className="btn ghost sm"
                onClick={() => setShowDesktopProcs((v) => !v)}
              >
                {showDesktopProcs
                  ? "收起桌面进程"
                  : `查看 ${desktopProcs.length} 个桌面图形进程`}
              </button>
            )}
            {showDesktopProcs &&
              desktopProcs.map((p) => (
                <span key={p.pid} className="tag code-text">
                  {p.name} ({p.used_mib} MiB)
                </span>
              ))}
          </div>
          <button
            className="btn sm"
            disabled={busyKey === "__release"}
            onClick={async () => {
              setBusyKey("__release");
              try {
                await HopperService.releaseVRAM("");
                await onRefresh();
                onNotify("已执行显存释放");
              } finally {
                setBusyKey("");
              }
            }}
          >
            <Trash2 size={12} />
            一键释放显存
          </button>
        </div>
      </div>

      {/* Config-driven Local AI Engines */}
      {services.length === 0 ? (
        <div className="panel empty-state">
          <div style={{ fontSize: 14, fontWeight: 550, color: "var(--text-primary)" }}>
            尚未在配置文件中注册本地服务
          </div>
          <div className="caption muted">
            Hopper 零硬编码：你可以在「设置」中为 ComfyUI、本地 LLM 或其他引擎添加启动命令与互斥规则。
          </div>
          <button className="btn sm" onClick={onGoSettings}>
            <Settings size={13} />
            前往设置
          </button>
        </div>
      ) : (
        Object.entries(grouped).map(([groupKey, list], idx) => (
          <div key={groupKey}>
            <div className="section-header" style={{ marginBottom: 12 }}>
              <span className="section-title">{GROUP_TITLES[groupKey] || groupKey}</span>
              {idx === 0 && (
                <span className="caption muted">启动重型引擎时将自动释放冲突显存</span>
              )}
            </div>
            <div className="engine-grid">
              {list.map((svc) => (
                <div
                  key={svc.key}
                  className={`engine-card ${svc.running ? "running" : ""}`}
                  onContextMenu={(e) => {
                    const items: ContextMenuItem[] = [];
                    if (svc.running) {
                      if (svc.url) {
                        items.push(
                          {
                            label: "在浏览器中打开",
                            icon: <ExternalLink size={13} />,
                            onSelect: () => HopperService.openURL(svc.url!),
                          },
                          {
                            label: "复制服务地址",
                            icon: <Copy size={13} />,
                            onSelect: () => {
                              navigator.clipboard.writeText(svc.url!).catch(() => {});
                              onNotify(`已复制：${svc.url}`);
                            },
                          }
                        );
                      }
                      items.push(
                        { kind: "separator" },
                        {
                          label: `停止 ${svc.name}`,
                          icon: <Square size={12} />,
                          danger: true,
                          onSelect: async () => {
                            await HopperService.stopService(svc.key);
                            await onRefresh();
                            onNotify(`已停止 ${svc.name}`);
                          },
                        }
                      );
                    } else {
                      items.push({
                        label: `启动 ${svc.name}`,
                        icon: <Play size={13} />,
                        onSelect: async () => {
                          await HopperService.startService(svc.key, true);
                          onNotify(`正在启动 ${svc.name}...`);
                          setTimeout(onRefresh, 1800);
                        },
                      });
                    }
                    onOpenContextMenu(e, items);
                  }}
                >
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 8 }}>
                    <div>
                      <div style={{ fontSize: 13.5, fontWeight: 600 }}>{svc.name}</div>
                      <div className="caption muted">
                        {svc.category}
                        {svc.port ? ` · :${svc.port}` : ""}
                      </div>
                    </div>
                    <span className={`tag ${svc.running ? "ok" : ""}`}>
                      {svc.running ? "运行中" : "待机"}
                    </span>
                  </div>
                  <div style={{ display: "flex", gap: 8, marginTop: "auto" }}>
                    {svc.running ? (
                      <>
                        {svc.url && (
                          <button
                            className="btn sm"
                            onClick={() => HopperService.openURL(svc.url!)}
                          >
                            <ExternalLink size={12} />
                            打开
                          </button>
                        )}
                        <button
                          className="btn danger sm"
                          disabled={busyKey === svc.key}
                          onClick={async () => {
                            setBusyKey(svc.key);
                            try {
                              await HopperService.stopService(svc.key);
                              await onRefresh();
                              onNotify(`已停止 ${svc.name}`);
                            } finally {
                              setBusyKey("");
                            }
                          }}
                        >
                          <Square size={11} />
                          停止
                        </button>
                      </>
                    ) : (
                      <button
                        className="btn sm"
                        disabled={busyKey === svc.key}
                        onClick={async () => {
                          setBusyKey(svc.key);
                          try {
                            await HopperService.startService(svc.key, true);
                            onNotify(`正在启动 ${svc.name}...`);
                            setTimeout(onRefresh, 1800);
                          } catch (e) {
                            onNotify(String(e));
                          } finally {
                            setBusyKey("");
                          }
                        }}
                      >
                        <Play size={12} />
                        {busyKey === svc.key ? "启动中..." : "启动"}
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </div>
        ))
      )}
    </div>
  );
};
