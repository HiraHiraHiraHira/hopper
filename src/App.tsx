import React, { useCallback, useEffect, useState } from "react";
import {
  Activity,
  ArrowUpRight,
  FolderKanban,
  Inbox,
  Layers,
  ListOrdered,
  Moon,
  Settings,
  Sliders,
  Square,
  Sun,
  Trash2,
  X,
} from "lucide-react";
import {
  HopperService,
  events,
  type Asset,
  type CatalogSnapshot,
  type Config,
  type GalleryItem,
  type Item,
  type LoraEntry,
  type Project,
  type QueueSnapshot,
  type Recipe,
  type TelemetrySnapshot,
} from "./mygo";
import { HopperLogo } from "./components/HopperLogo";
import { LightboxModal, type LightboxTarget } from "./components/LightboxModal";
import { defaultRecipeID, findRecipeForLoraArch } from "./utils/recipeMatch";
import { InboxView } from "./views/InboxView";
import { StudioView } from "./views/StudioView";
import { ProjectsView } from "./views/ProjectsView";
import { LibraryView } from "./views/LibraryView";
import { HardwareView } from "./views/HardwareView";
import { SettingsView } from "./views/SettingsView";

type TabKey = "inbox" | "studio" | "projects" | "library" | "hardware" | "settings";
type ThemeMode = "light" | "dark";

const TAB_META: Record<TabKey, { title: string; subtitle: string }> = {
  inbox: { title: "收件箱", subtitle: "智能体起草的提案，等你审看拍板" },
  studio: { title: "创作台", subtitle: "声明式 ComfyUI 配方与实时采样流" },
  projects: { title: "项目与画廊", subtitle: "分镜血缘追踪、1:1 像素对比与资产库" },
  library: { title: "配方与 LoRA", subtitle: "动态工作流注册中心与视觉化 LoRA 墙" },
  hardware: { title: "算力与引擎", subtitle: "单卡显存互斥监测与本地服务调度" },
  settings: { title: "设置", subtitle: "管理本机路径、外部引擎与 MCP 接入" },
};

export const App: React.FC = () => {
  const [tab, setTab] = useState<TabKey>(() => {
    const t = new URLSearchParams(window.location.search).get("tab") as TabKey | null;
    return t && t in TAB_META ? t : "inbox";
  });
  const [theme, setTheme] = useState<ThemeMode>(() => {
    const cur = document.documentElement.getAttribute("data-theme");
    return cur === "dark" ? "dark" : "light";
  });

  const [config, setConfig] = useState<Config | null>(null);
  const [configPath, setConfigPath] = useState("");
  const [telemetry, setTelemetry] = useState<TelemetrySnapshot | null>(null);
  const [vramHistory, setVramHistory] = useState<number[]>([]);
  const [tempHistory, setTempHistory] = useState<number[]>([]);
  const [queue, setQueue] = useState<QueueSnapshot>({ running: null, pending: [], history: [] });
  const [queueOpen, setQueueOpen] = useState(false);

  const [recipes, setRecipes] = useState<Recipe[]>([]);
  const [inboxItems, setInboxItems] = useState<Item[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [gallery, setGallery] = useState<GalleryItem[]>([]);
  const [catalog, setCatalog] = useState<CatalogSnapshot>({ models: [], loras: [] });

  // Studio active state
  const [studioRecipeID, setStudioRecipeID] = useState("");
  const [studioValues, setStudioValues] = useState<Record<string, unknown>>({});
  const [studioProjectSlug, setStudioProjectSlug] = useState("");
  const [studioSourceAssetID, setStudioSourceAssetID] = useState("");

  // Lightbox & Toast
  const [lightbox, setLightbox] = useState<LightboxTarget | null>(null);
  const [toast, setToast] = useState<string>("");

  const notify = useCallback((msg: string) => {
    setToast(msg);
  }, []);

  useEffect(() => {
    if (!toast) return;
    const id = setTimeout(() => setToast(""), 3200);
    return () => clearTimeout(id);
  }, [toast]);

  const httpPort = config?.http_port || 7865;
  const fileURL = useCallback(
    (p: string) => {
      if (!p) return "";
      return `http://127.0.0.1:${httpPort}/api/file?path=${encodeURIComponent(p)}`;
    },
    [httpPort]
  );

  const reloadRecipes = useCallback(async () => {
    const list = await HopperService.getRecipes();
    const next = list || [];
    setRecipes(next);
    setStudioRecipeID((cur) => (cur && next.some((r) => r.schema.id === cur) ? cur : defaultRecipeID(next)));
  }, []);

  const reloadInbox = useCallback(async () => {
    const list = await HopperService.listInbox("all");
    setInboxItems(list || []);
  }, []);

  const reloadProjects = useCallback(async () => {
    const list = await HopperService.listProjects();
    setProjects(list || []);
  }, []);

  const reloadGallery = useCallback(async () => {
    const list = await HopperService.getGallery("all", "all", 200);
    setGallery(list || []);
  }, []);

  const reloadCatalog = useCallback(async (force = false) => {
    const snap = await HopperService.getCatalog(force);
    setCatalog(snap || { models: [], loras: [] });
  }, []);

  const refreshTelemetry = useCallback(async () => {
    const snap = await HopperService.refreshTelemetry();
    setTelemetry(snap);
  }, []);

  // Initial load & MyGo real-time event listeners
  useEffect(() => {
    HopperService.getConfig().then(setConfig).catch(() => {});
    HopperService.getConfigPath().then(setConfigPath).catch(() => {});
    HopperService.getTelemetry().then(setTelemetry).catch(() => {});
    HopperService.getQueue().then(setQueue).catch(() => {});
    reloadRecipes().catch(() => {});
    reloadInbox().catch(() => {});
    reloadProjects().catch(() => {});
    reloadGallery().catch(() => {});
    reloadCatalog(false).catch(() => {});

    const offTel = events.telemetry.on((snap) => {
      setTelemetry(snap);
      if (snap.gpu?.ok) {
        setVramHistory((h) => [...h.slice(-29), snap.gpu.used_pct]);
        setTempHistory((h) => [...h.slice(-29), snap.gpu.temp_c]);
      }
    });
    const offQueue = events.queue.on((q) => {
      setQueue(q);
      // Refresh inbox & projects when a job transitions to done
      if (!q.running && q.history.length > 0) {
        reloadInbox().catch(() => {});
        reloadProjects().catch(() => {});
        reloadGallery().catch(() => {});
      }
    });
    const offDrop = events.fileDrop.on((payload) => {
      const first = payload.paths?.[0];
      if (!first) return;
      const base = first.split(/[\\/]/).pop() || first;
      if (/\.(png|jpg|jpeg|webp)$/i.test(first)) {
        setStudioValues((prev) => ({ ...prev, input_image: first }));
        notify(`已接收拖入图片：${base}`);
      } else if (/\.(mp4|webm|mov|mkv)$/i.test(first)) {
        setStudioValues((prev) => ({ ...prev, input_video: first }));
        notify(`已接收拖入视频：${base}`);
      } else if (/\.(wav|mp3|flac|ogg|m4a)$/i.test(first)) {
        setStudioValues((prev) => ({ ...prev, ref_audio: first }));
        notify(`已接收拖入音频：${base}`);
      }
    });
    return () => {
      offTel();
      offQueue();
      offDrop();
    };
  }, [reloadRecipes, reloadInbox, reloadProjects, reloadGallery, reloadCatalog, notify]);

  const toggleTheme = () => {
    const next: ThemeMode = theme === "light" ? "dark" : "light";
    setTheme(next);
    document.documentElement.setAttribute("data-theme", next);
    try {
      localStorage.setItem("hopper-theme", next);
    } catch {
      // ignore
    }
  };

  const openInStudio = useCallback(
    (opts: {
      recipeID?: string;
      params?: Record<string, unknown>;
      inputImage?: string;
      projectSlug?: string;
      sourceAssetID?: string;
    }) => {
      if (opts.recipeID) setStudioRecipeID(opts.recipeID);
      const merged: Record<string, unknown> = { ...(opts.params || {}) };
      if (opts.inputImage) merged.input_image = opts.inputImage;
      setStudioValues(merged);
      if (opts.projectSlug !== undefined) setStudioProjectSlug(opts.projectSlug);
      setStudioSourceAssetID(opts.sourceAssetID || "");
      setTab("studio");
    },
    []
  );

  const attachLoraInStudio = useCallback(
    (lr: LoraEntry) => {
      const matched = findRecipeForLoraArch(recipes, lr.arch);
      const targetID = matched?.schema.id || studioRecipeID || defaultRecipeID(recipes);
      if (targetID) setStudioRecipeID(targetID);
      setStudioValues((prev) => {
        const cur = Array.isArray(prev.loras) ? [...prev.loras] : [];
        if (cur.length < 3) {
          cur.push({ name: lr.comfy_name, strength: lr.strength || 0.8 });
        }
        return { ...prev, loras: cur };
      });
      setTab("studio");
      notify(`已将 ${lr.name} 挂载至 ${matched?.schema.name || targetID}`);
    },
    [recipes, studioRecipeID, notify]
  );

  const pendingInboxCount = inboxItems.filter((i) => i.status === "pending").length;
  const gpu = telemetry?.gpu;
  const queueBadge = (queue.running ? 1 : 0) + (queue.pending?.length || 0);
  const meta = TAB_META[tab];

  return (
    <div className="app-shell">
      {/* Continuous Full-Height Left Sidebar */}
      <aside className="sidebar">
        <div>
          <div className="sidebar-brand">
            <HopperLogo size={20} />
            <span className="brand-wordmark">Hopper</span>
            <span className="brand-version num">v0.1.4</span>
          </div>

          <nav className="sidebar-nav">
            <div className="nav-group">
              <div className="nav-section-label">工作流</div>
              <div className="nav-list">
                <button
                  className={`nav-item ${tab === "inbox" ? "active" : ""}`}
                  onClick={() => {
                    setTab("inbox");
                    reloadInbox().catch(() => {});
                  }}
                >
                  <span className="nav-item-left">
                    <Inbox size={15} />
                    <span>收件箱</span>
                  </span>
                  {pendingInboxCount > 0 && (
                    <span className="nav-count alert num">{pendingInboxCount}</span>
                  )}
                </button>
                <button
                  className={`nav-item ${tab === "studio" ? "active" : ""}`}
                  onClick={() => setTab("studio")}
                >
                  <span className="nav-item-left">
                    <Sliders size={15} />
                    <span>创作台</span>
                  </span>
                  <span className="nav-count num">{recipes.length}</span>
                </button>
                <button
                  className={`nav-item ${tab === "projects" ? "active" : ""}`}
                  onClick={() => {
                    setTab("projects");
                    reloadProjects().catch(() => {});
                  }}
                >
                  <span className="nav-item-left">
                    <FolderKanban size={15} />
                    <span>项目与画廊</span>
                  </span>
                  <span className="nav-count num">{projects.length}</span>
                </button>
              </div>
            </div>

            <div className="nav-group">
              <div className="nav-section-label">资产与算力</div>
              <div className="nav-list">
                <button
                  className={`nav-item ${tab === "library" ? "active" : ""}`}
                  onClick={() => {
                    setTab("library");
                    reloadCatalog(false).catch(() => {});
                  }}
                >
                  <span className="nav-item-left">
                    <Layers size={15} />
                    <span>配方与 LoRA</span>
                  </span>
                  <span className="nav-count num">{catalog.loras?.length || 0}</span>
                </button>
                <button
                  className={`nav-item ${tab === "hardware" ? "active" : ""}`}
                  onClick={() => {
                    setTab("hardware");
                    refreshTelemetry().catch(() => {});
                  }}
                >
                  <span className="nav-item-left">
                    <Activity size={15} />
                    <span>算力与引擎</span>
                  </span>
                </button>
                <button
                  className={`nav-item ${tab === "settings" ? "active" : ""}`}
                  onClick={() => setTab("settings")}
                >
                  <span className="nav-item-left">
                    <Settings size={15} />
                    <span>设置</span>
                  </span>
                </button>
              </div>
            </div>
          </nav>
        </div>

        {/* Configurable Shortcuts Footer */}
        {(config?.shortcuts?.length ?? 0) > 0 && (
          <div className="sidebar-footer">
            <div className="nav-section-label" style={{ padding: "0 4px" }}>
              快捷入口
            </div>
            <div className="shortcut-grid">
              {config!.shortcuts.slice(0, 4).map((sc) => (
                <button
                  key={sc.key}
                  className="shortcut-link"
                  onClick={() => HopperService.launchShortcut(sc.key)}
                >
                  <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {sc.label}
                  </span>
                  <ArrowUpRight size={11} />
                </button>
              ))}
            </div>
          </div>
        )}
      </aside>

      {/* Main Workspace */}
      <div className="workspace-pane">
        <header className="topbar">
          <div className="topbar-left">
            <h1 className="topbar-title">{meta.title}</h1>
            <span className="topbar-meta">{meta.subtitle}</span>
          </div>

          <div className="topbar-actions">
            <button
              className="btn sm"
              onClick={() => setQueueOpen(true)}
              title="查看单卡任务队列"
            >
              <ListOrdered size={13} />
              <span>队列</span>
              {queueBadge > 0 && <span className="tag accent num">{queueBadge}</span>}
            </button>

            <button
              className="vram-chip num"
              onClick={() => setTab("hardware")}
              title="查看 GPU 算力状态"
            >
              <span
                className={`status-dot ${
                  !gpu?.ok ? "" : gpu.safe_for_heavy ? "ok" : "warn"
                }`}
              />
              <span>
                {gpu?.ok
                  ? `${gpu.used_mib} / ${gpu.total_mib} MiB · ${gpu.temp_c}°C`
                  : "GPU 待检"}
              </span>
            </button>

            <button
              className="btn sm"
              onClick={async () => {
                await HopperService.releaseVRAM("");
                await refreshTelemetry();
                notify("已释放空闲显存");
              }}
              title="一键释放显存"
            >
              <Trash2 size={13} />
              释放显存
            </button>

            <button
              className="btn icon-only"
              onClick={toggleTheme}
              title={theme === "light" ? "切换暗色 Carbon Ink" : "切换浅色 Silk"}
            >
              {theme === "light" ? <Moon size={14} /> : <Sun size={14} />}
            </button>
          </div>
        </header>

        <main className={`main-scroll ${tab === "inbox" || tab === "studio" ? "flush" : ""}`}>
          {tab === "inbox" && (
            <InboxView
              items={inboxItems}
              recipes={recipes}
              projects={projects}
              loras={catalog.loras || []}
              fileURL={fileURL}
              onRefresh={async () => {
                await reloadInbox();
                await reloadRecipes();
              }}
              onOpenInStudio={(opts) => openInStudio(opts)}
              onNotify={notify}
            />
          )}

          {tab === "studio" && (
            <StudioView
              recipes={recipes}
              config={config}
              projects={projects}
              loras={catalog.loras || []}
              queue={queue}
              selectedRecipeID={studioRecipeID}
              onSelectRecipe={(id) => {
                setStudioRecipeID(id);
                const target = recipes.find((r) => r.schema.id === id);
                if (target) {
                  const keepKeys = new Set(["prompt", "input_image", "input_video"]);
                  const allowed = new Set((target.schema.fields || []).map((f) => f.key));
                  setStudioValues((prev) => {
                    const next: Record<string, unknown> = {};
                    for (const k of keepKeys) {
                      if (allowed.has(k) && prev[k] !== undefined && prev[k] !== "") {
                        next[k] = prev[k];
                      }
                    }
                    return next;
                  });
                } else {
                  setStudioValues({});
                }
              }}
              values={studioValues}
              onChangeValues={setStudioValues}
              activeProjectSlug={studioProjectSlug}
              onSelectProject={setStudioProjectSlug}
              sourceAssetID={studioSourceAssetID}
              onClearSourceAsset={() => setStudioSourceAssetID("")}
              fileURL={fileURL}
              onReloadRecipes={reloadRecipes}
              onOpenLightbox={(path, title, kind) =>
                setLightbox({ path, title, kind })
              }
              lightboxOpen={!!lightbox}
              onNotify={notify}
            />
          )}

          {tab === "projects" && (
            <ProjectsView
              projects={projects}
              gallery={gallery}
              fileURL={fileURL}
              onRefreshProjects={reloadProjects}
              onRefreshGallery={reloadGallery}
              onOpenLightbox={setLightbox}
              onNotify={notify}
            />
          )}

          {tab === "library" && (
            <LibraryView
              recipes={recipes}
              catalog={catalog}
              fileURL={fileURL}
              onReloadRecipes={reloadRecipes}
              onRefreshCatalog={() => reloadCatalog(true)}
              onOpenRecipeInStudio={(id) => openInStudio({ recipeID: id })}
              onAttachLoraInStudio={attachLoraInStudio}
              onNotify={notify}
            />
          )}

          {tab === "hardware" && (
            <HardwareView
              telemetry={telemetry}
              vramHistory={vramHistory}
              tempHistory={tempHistory}
              onRefresh={refreshTelemetry}
              onGoSettings={() => setTab("settings")}
              onNotify={notify}
            />
          )}

          {tab === "settings" && (
            <SettingsView
              config={config}
              configPath={configPath}
              onSaved={(next) => {
                setConfig(next);
                reloadRecipes().catch(() => {});
                reloadCatalog(true).catch(() => {});
                reloadGallery().catch(() => {});
              }}
              onNotify={notify}
            />
          )}
        </main>
      </div>

      {/* Queue Slide-Over Drawer */}
      {queueOpen && (
        <div className="drawer-scrim" onClick={() => setQueueOpen(false)}>
          <div className="drawer-panel" onClick={(e) => e.stopPropagation()}>
            <div className="drawer-head">
              <span className="section-title">单卡 FIFO 任务队列</span>
              <button className="btn ghost icon-only" onClick={() => setQueueOpen(false)}>
                <X size={15} />
              </button>
            </div>
            <div className="drawer-body">
              {queue.running && (
                <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                    <span style={{ fontWeight: 600, fontSize: 13 }}>{queue.running.title}</span>
                    <button
                      className="btn danger sm"
                      onClick={() => HopperService.cancelJob(queue.running!.id)}
                    >
                      <Square size={11} />
                      中断
                    </button>
                  </div>
                  <div className="progress-track">
                    <div className="progress-fill" style={{ width: `${Math.max(5, queue.running.percent)}%` }} />
                  </div>
                  <div className="caption">{queue.running.stage}</div>
                </div>
              )}

              {queue.pending.length > 0 && (
                <div>
                  <div className="field-label">排队中 ({queue.pending.length})</div>
                  <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
                    {queue.pending.map((j) => (
                      <div key={j.id} className="panel" style={{ padding: "8px 12px", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                        <span style={{ fontSize: 12.5 }}>{j.title}</span>
                        <button
                          className="btn ghost sm"
                          onClick={() => HopperService.cancelJob(j.id)}
                        >
                          取消
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              <div>
                <div className="field-label">最近执行记录 ({queue.history.length})</div>
                {queue.history.length === 0 ? (
                  <div className="caption muted">暂无执行记录</div>
                ) : (
                  <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
                    {queue.history.slice(0, 15).map((h) => (
                      <div key={h.id} className="panel" style={{ padding: "8px 12px", display: "flex", flexDirection: "column", gap: 4 }}>
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                          <span style={{ fontSize: 12.5, fontWeight: 550 }}>{h.title}</span>
                          <span className={`tag ${h.status === "done" ? "ok" : h.status === "error" ? "danger" : ""}`}>
                            {h.status}
                          </span>
                        </div>
                        <div className="caption muted num">
                          {h.elapsed_sec ? `${h.elapsed_sec.toFixed(1)}s` : ""}
                          {h.error ? ` · ${h.error}` : ""}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* Flagship Lightbox */}
      {lightbox && (
        <LightboxModal
          target={lightbox}
          recipes={recipes}
          fileURL={fileURL}
          onClose={() => setLightbox(null)}
          onNavigateCandidate={(c) => {
            setLightbox((prev) =>
              prev ? { ...prev, path: c.path, title: c.title, asset: undefined } : null
            );
          }}
          onNavigateAsset={(nextAsset: Asset) => {
            setLightbox((prev) =>
              prev
                ? {
                    ...prev,
                    path: nextAsset.path,
                    title: nextAsset.title,
                    kind: nextAsset.kind,
                    starred: nextAsset.starred,
                    asset: nextAsset,
                  }
                : null
            );
          }}
          onToggleStar={async (p, asset) => {
            if (lightbox.projectSlug && asset) {
              const updated = await HopperService.updateProjectAsset(
                lightbox.projectSlug,
                asset.id,
                asset.stage,
                !asset.starred,
                asset.note || ""
              );
              await reloadProjects();
              return updated.starred;
            }
            const next = await HopperService.toggleFavorite(p);
            await reloadGallery();
            return next;
          }}
          onUpdateStage={async (slug, asset, nextStage) => {
            await HopperService.updateProjectAsset(
              slug,
              asset.id,
              nextStage,
              asset.starred,
              asset.note || ""
            );
            await reloadProjects();
            notify(`已移至「${nextStage}」阶段`);
          }}
          onDelete={async (p, slug, assetID) => {
            if (slug && assetID) {
              await HopperService.removeProjectAsset(slug, assetID);
              await reloadProjects();
              notify("已从项目分镜板移除（原文件未删）");
            } else {
              await HopperService.moveToRecycleBin(p);
              await reloadGallery();
              notify("已安全移入 Windows 回收站");
            }
          }}
          onSendToStudio={(opts) => openInStudio(opts)}
          onNotify={notify}
        />
      )}

      {/* Toast */}
      {toast && <div className="toast-bar">{toast}</div>}
    </div>
  );
};
