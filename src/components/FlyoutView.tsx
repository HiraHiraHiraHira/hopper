import React, { useEffect, useState } from "react";
import { ArrowUpRight, Inbox, Power, Trash2 } from "lucide-react";
import { HopperService, events, type TelemetrySnapshot } from "../mygo";
import { HopperLogo } from "./HopperLogo";

export const FlyoutView: React.FC = () => {
  const [snap, setSnap] = useState<TelemetrySnapshot | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    HopperService.getTelemetry().then(setSnap).catch(() => {});
    const off = events.telemetry.on((s) => setSnap(s));
    return () => {
      off();
    };
  }, []);

  const gpu = snap?.gpu;
  const pct = gpu?.used_pct ?? 0;

  return (
    <div className="flyout-root">
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <HopperLogo size={20} />
          <span className="brand-wordmark">Hopper</span>
        </div>
        <span className={`tag ${snap?.comfy_online ? "ok" : ""}`}>
          <span className={`status-dot ${snap?.comfy_online ? "ok" : ""}`} />
          {snap?.comfy_online ? "ComfyUI 在线" : "ComfyUI 待机"}
        </span>
      </div>

      <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 8 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline" }}>
          <span className="caption">显存占用</span>
          <span className="num" style={{ fontSize: 15, fontWeight: 600 }}>
            {gpu?.ok ? `${gpu.used_mib} / ${gpu.total_mib} MiB` : "不可用"}
          </span>
        </div>
        <div className="progress-track">
          <div
            className="progress-fill"
            style={{ width: `${Math.min(100, pct)}%` }}
          />
        </div>
        <div style={{ display: "flex", justifyContent: "space-between" }} className="caption num">
          <span>{gpu?.ok ? `${gpu.temp_c}°C · 负载 ${gpu.gpu_util_pct}%` : "未检测到 GPU"}</span>
          <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
            <Inbox size={12} />
            待审 {snap?.pending_inbox ?? 0}
          </span>
        </div>
      </div>

      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
        <button
          className="btn primary"
          onClick={() => HopperService.showMainWindow()}
        >
          <ArrowUpRight size={14} />
          打开 Hopper
        </button>
        <button
          className="btn"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              await HopperService.releaseVRAM("");
              const next = await HopperService.refreshTelemetry();
              setSnap(next);
            } finally {
              setBusy(false);
            }
          }}
        >
          <Trash2 size={14} />
          {busy ? "释放中..." : "释放显存"}
        </button>
      </div>

      <div style={{ display: "flex", justifyContent: "flex-end" }}>
        <button className="btn ghost sm" onClick={() => HopperService.quitApp()}>
          <Power size={12} />
          退出
        </button>
      </div>
    </div>
  );
};
