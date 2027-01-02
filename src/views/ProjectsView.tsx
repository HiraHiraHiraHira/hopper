import React, { useEffect, useMemo, useState } from "react";
import {
  Copy,
  Eye,
  Film,
  FolderOpen,
  FolderPlus,
  GitBranch,
  Image as ImageIcon,
  Music,
  Pencil,
  Plus,
  Search,
  Star,
  Trash2,
  Upload,
} from "lucide-react";
import {
  HopperService,
  type Asset,
  type GalleryItem,
  type Project,
} from "../mygo";
import type { ContextMenuItem } from "../components/ContextMenu";
import type { LightboxTarget } from "../components/LightboxModal";

interface ProjectsViewProps {
  projects: Project[];
  gallery: GalleryItem[];
  fileURL: (p: string) => string;
  onRefreshProjects: () => Promise<void>;
  onRefreshGallery: () => Promise<void>;
  onOpenLightbox: (target: LightboxTarget) => void;
  onOpenContextMenu: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onRequestRenameProject: (project: Project) => void;
  onNotify: (msg: string) => void;
}

const STAGE_LABEL: Record<string, string> = {
  reference: "参考图",
  draft: "草稿",
  selected: "入选",
  final: "定稿",
};

export const ProjectsView: React.FC<ProjectsViewProps> = ({
  projects,
  gallery,
  fileURL,
  onRefreshProjects,
  onRefreshGallery,
  onOpenLightbox,
  onOpenContextMenu,
  onRequestRenameProject,
  onNotify,
}) => {
  const [subMode, setSubMode] = useState<"projects" | "gallery">("projects");
  const [activeSlug, setActiveSlug] = useState<string>(projects[0]?.slug || "");
  const [stageFilter, setStageFilter] = useState<string>("all");
  const [galleryRoot, setGalleryRoot] = useState<string>("all");
  const [galleryKind, setGalleryKind] = useState<string>("all");
  const [onlyStarred, setOnlyStarred] = useState(false);
  const [search, setSearch] = useState("");
  const [createOpen, setCreateOpen] = useState(false);
  const [newName, setNewName] = useState("");
  const [newDesc, setNewDesc] = useState("");

  useEffect(() => {
    if (!createOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setCreateOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [createOpen]);

  const activeProject = useMemo(() => {
    return projects.find((p) => p.slug === activeSlug) || projects[0] || null;
  }, [projects, activeSlug]);

  const projectAssets = useMemo(() => {
    if (!activeProject) return [];
    return (activeProject.assets || []).filter((a) => {
      if (stageFilter !== "all" && a.stage !== stageFilter) return false;
      if (search.trim()) {
        const q = search.trim().toLowerCase();
        return `${a.title} ${a.recipe_id || ""} ${a.note || ""}`.toLowerCase().includes(q);
      }
      return true;
    });
  }, [activeProject, stageFilter, search]);

  const roots = useMemo(() => {
    const set = new Set<string>();
    for (const g of gallery) set.add(g.root);
    return Array.from(set);
  }, [gallery]);

  const filteredGallery = useMemo(() => {
    return gallery.filter((g) => {
      if (galleryRoot !== "all" && g.root !== galleryRoot) return false;
      if (galleryKind !== "all" && g.kind !== galleryKind) return false;
      if (onlyStarred && !g.starred) return false;
      if (search.trim() && !g.name.toLowerCase().includes(search.trim().toLowerCase())) {
        return false;
      }
      return true;
    });
  }, [gallery, galleryRoot, galleryKind, onlyStarred, search]);

  const handleCreateProject = async () => {
    if (!newName.trim()) {
      onNotify("请输入项目名称");
      return;
    }
    const slug =
      newName
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/^-|-$/g, "") || `proj-${Date.now().toString(36)}`;
    try {
      const created = await HopperService.createProject(slug, newName.trim(), newDesc.trim());
      setCreateOpen(false);
      setNewName("");
      setNewDesc("");
      setActiveSlug(created.slug);
      await onRefreshProjects();
      onNotify(`已创建项目：${created.name}`);
    } catch (e) {
      onNotify(String(e));
    }
  };

  const handleImportRefFor = async (targetSlug?: string) => {
    const slug = targetSlug || activeProject?.slug;
    if (!slug) {
      onNotify("请先创建一个项目");
      return;
    }
    try {
      const picked = await HopperService.pickMediaFile("image");
      if (!picked) return;
      await HopperService.addProjectAsset(slug, {
        id: "",
        kind: "reference",
        path: picked,
        title: picked.split(/[\\/]/).pop() || "参考图",
        stage: "reference",
        created_by: "import",
        starred: false,
        created_at: "",
      });
      await onRefreshProjects();
      onNotify("已导入参考图到当前项目");
    } catch (e) {
      onNotify(String(e));
    }
  };

  const handleImportRef = () => {
    void handleImportRefFor();
  };

  const compareCandidatesProject = useMemo(
    () =>
      (activeProject?.assets || [])
        .filter((a) => a.kind === "image" || a.kind === "reference")
        .map((a) => ({ path: a.path, title: a.title })),
    [activeProject]
  );

  const compareCandidatesGallery = useMemo(
    () =>
      filteredGallery
        .filter((g) => g.kind === "image")
        .slice(0, 40)
        .map((g) => ({ path: g.path, title: g.name })),
    [filteredGallery]
  );

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 20 }}>
      {/* Toolbar */}
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
        <div className="segmented">
          <button
            className={`seg-btn ${subMode === "projects" ? "active" : ""}`}
            onClick={() => setSubMode("projects")}
          >
            项目分镜板 ({projects.length})
          </button>
          <button
            className={`seg-btn ${subMode === "gallery" ? "active" : ""}`}
            onClick={() => {
              setSubMode("gallery");
              onRefreshGallery();
            }}
          >
            全部作品画廊 ({gallery.length})
          </button>
        </div>

        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <div style={{ position: "relative", width: 220 }}>
            <Search size={13} style={{ position: "absolute", left: 10, top: 10, color: "var(--text-tertiary)" }} />
            <input
              className="input"
              style={{ paddingLeft: 30, height: 32 }}
              placeholder="搜索标题、配方..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          {subMode === "projects" && (
            <>
              <button className="btn sm" onClick={handleImportRef}>
                <Upload size={13} />
                导入参考图
              </button>
              <button className="btn primary sm" onClick={() => setCreateOpen(true)}>
                <Plus size={13} />
                新建项目
              </button>
            </>
          )}
        </div>
      </div>

      {subMode === "projects" ? (
        <>
          {/* Project Switcher & Stage Filters */}
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
            <div className="pill-row">
              {projects.map((p) => (
                <button
                  key={p.slug}
                  className={`filter-pill ${activeProject?.slug === p.slug ? "active" : ""}`}
                  onClick={() => setActiveSlug(p.slug)}
                  onContextMenu={(e) =>
                    onOpenContextMenu(e, [
                      {
                        label: "重命名 / 编辑说明",
                        icon: <Pencil size={13} />,
                        onSelect: () => onRequestRenameProject(p),
                      },
                      {
                        label: "导入参考图到此项目",
                        icon: <Upload size={13} />,
                        onSelect: () => {
                          setActiveSlug(p.slug);
                          void handleImportRefFor(p.slug);
                        },
                      },
                      {
                        label: "在资源管理器中定位项目文件",
                        icon: <FolderOpen size={13} />,
                        onSelect: async () => {
                          const fp = await HopperService.getProjectFilePath(p.slug);
                          if (fp) await HopperService.revealInExplorer(fp);
                        },
                      },
                      { kind: "separator" },
                      {
                        label: "删除项目（不删原图）",
                        icon: <Trash2 size={13} />,
                        danger: true,
                        onSelect: async () => {
                          await HopperService.deleteProject(p.slug);
                          await onRefreshProjects();
                          onNotify(`已删除项目「${p.name}」（原始媒体文件未删除）`);
                        },
                      },
                    ])
                  }
                >
                  {p.name} · {p.assets?.length || 0}
                </button>
              ))}
            </div>
            {activeProject && (
              <div className="pill-row">
                {["all", "reference", "draft", "selected", "final"].map((st) => (
                  <button
                    key={st}
                    className={`filter-pill ${stageFilter === st ? "active" : ""}`}
                    onClick={() => setStageFilter(st)}
                  >
                    {st === "all" ? "全部阶段" : STAGE_LABEL[st]}
                  </button>
                ))}
              </div>
            )}
          </div>

          {!activeProject ? (
            <div className="panel empty-state">
              <FolderPlus size={28} />
              <div style={{ fontSize: 14, fontWeight: 550, color: "var(--text-primary)" }}>
                还没有创作项目
              </div>
              <div className="caption muted">
                新建项目后，你可以按「参考图 → 草稿 → 入选 → 定稿」整理成片并自动追踪血缘。
              </div>
              <button className="btn primary sm" onClick={() => setCreateOpen(true)}>
                <Plus size={13} />
                新建第一个项目
              </button>
            </div>
          ) : projectAssets.length === 0 ? (
            <div className="panel empty-state">
              <ImageIcon size={26} />
              <div style={{ fontSize: 14, fontWeight: 550, color: "var(--text-primary)" }}>
                {activeProject.name} 暂无资产
              </div>
              <div className="caption muted">
                点击「导入参考图」，或在「创作台 / 收件箱」生成时选择归档到此项目。
              </div>
            </div>
          ) : (
            <div className="media-grid">
              {projectAssets.map((a: Asset) => (
                <div
                  key={a.id}
                  className="media-card"
                  onClick={() =>
                    onOpenLightbox({
                      path: a.path,
                      title: a.title,
                      kind: a.kind,
                      starred: a.starred,
                      projectSlug: activeProject.slug,
                      asset: a,
                      compareCandidates: compareCandidatesProject,
                    })
                  }
                  onContextMenu={(e) =>
                    onOpenContextMenu(e, [
                      {
                        label: "在灯箱中查看",
                        icon: <Eye size={13} />,
                        onSelect: () =>
                          onOpenLightbox({
                            path: a.path,
                            title: a.title,
                            kind: a.kind,
                            starred: a.starred,
                            projectSlug: activeProject.slug,
                            asset: a,
                            compareCandidates: compareCandidatesProject,
                          }),
                      },
                      {
                        label: a.starred ? "取消精选" : "标为精选",
                        icon: <Star size={13} />,
                        onSelect: async () => {
                          await HopperService.updateProjectAsset(
                            activeProject.slug,
                            a.id,
                            a.stage,
                            !a.starred,
                            a.note || ""
                          );
                          await onRefreshProjects();
                          onNotify(a.starred ? "已取消精选" : "已标为精选");
                        },
                      },
                      { kind: "separator" },
                      { kind: "header", label: "分镜阶段" },
                      ...(["reference", "draft", "selected", "final"] as const).map((st) => ({
                        label: STAGE_LABEL[st],
                        active: a.stage === st,
                        onSelect: async () => {
                          await HopperService.updateProjectAsset(
                            activeProject.slug,
                            a.id,
                            st,
                            a.starred,
                            a.note || ""
                          );
                          await onRefreshProjects();
                          onNotify(`已移至「${STAGE_LABEL[st]}」`);
                        },
                      })),
                      { kind: "separator" },
                      {
                        label: "在资源管理器中显示",
                        icon: <FolderOpen size={13} />,
                        onSelect: () => HopperService.revealInExplorer(a.path),
                      },
                      {
                        label: "复制文件路径",
                        icon: <Copy size={13} />,
                        onSelect: () => {
                          navigator.clipboard.writeText(a.path).catch(() => {});
                          onNotify("已复制文件路径");
                        },
                      },
                      { kind: "separator" },
                      {
                        label: "从分镜板移除（不删原图）",
                        icon: <Trash2 size={13} />,
                        danger: true,
                        onSelect: async () => {
                          await HopperService.removeProjectAsset(activeProject.slug, a.id);
                          await onRefreshProjects();
                          onNotify("已从分镜板移除（原文件未删）");
                        },
                      },
                    ])
                  }
                >
                  <div className="media-thumb-wrap">
                    {a.kind === "video" ? (
                      <video src={fileURL(a.path)} muted preload="metadata" />
                    ) : a.kind === "audio" ? (
                      <Music size={28} color="var(--text-tertiary)" />
                    ) : (
                      <img src={fileURL(a.path)} alt={a.title} loading="lazy" />
                    )}
                    <div className="media-overlay-top">
                      <span className="media-pill">{STAGE_LABEL[a.stage] || a.stage}</span>
                      {a.source_asset_id && (
                        <span className="media-pill" style={{ display: "inline-flex", alignItems: "center", gap: 3 }}>
                          <GitBranch size={10} />
                          血缘
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="media-card-body">
                    <div className="media-card-title">{a.title}</div>
                    <div className="media-card-meta">
                      <span className="code-text">{a.recipe_id || a.created_by || "asset"}</span>
                      {a.starred && <Star size={12} fill="currentColor" color="var(--text-primary)" />}
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </>
      ) : (
        /* Unified Gallery across configured GalleryRoots */
        <>
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, flexWrap: "wrap" }}>
            <div className="pill-row">
              <button
                className={`filter-pill ${galleryRoot === "all" ? "active" : ""}`}
                onClick={() => setGalleryRoot("all")}
              >
                全部目录
              </button>
              {roots.map((r) => (
                <button
                  key={r}
                  className={`filter-pill ${galleryRoot === r ? "active" : ""}`}
                  onClick={() => setGalleryRoot(r)}
                >
                  {r}
                </button>
              ))}
            </div>
            <div className="pill-row">
              {["all", "image", "video", "audio"].map((k) => (
                <button
                  key={k}
                  className={`filter-pill ${galleryKind === k ? "active" : ""}`}
                  onClick={() => setGalleryKind(k)}
                >
                  {k === "all" ? "全部类型" : k === "image" ? "图像" : k === "video" ? "视频" : "音频"}
                </button>
              ))}
              <button
                className={`filter-pill ${onlyStarred ? "active" : ""}`}
                onClick={() => setOnlyStarred((s) => !s)}
              >
                仅看精选
              </button>
            </div>
          </div>

          <div className="media-grid">
            {filteredGallery.map((g) => (
              <div
                key={g.path}
                className="media-card"
                onClick={() =>
                  onOpenLightbox({
                    path: g.path,
                    title: g.name,
                    kind: g.kind,
                    starred: g.starred,
                    compareCandidates: compareCandidatesGallery,
                  })
                }
                onContextMenu={(e) =>
                  onOpenContextMenu(e, [
                    {
                      label: "在灯箱中查看",
                      icon: <Eye size={13} />,
                      onSelect: () =>
                        onOpenLightbox({
                          path: g.path,
                          title: g.name,
                          kind: g.kind,
                          starred: g.starred,
                          compareCandidates: compareCandidatesGallery,
                        }),
                    },
                    {
                      label: g.starred ? "取消精选" : "标为精选",
                      icon: <Star size={13} />,
                      onSelect: async () => {
                        const next = await HopperService.toggleFavorite(g.path);
                        await onRefreshGallery();
                        onNotify(next ? "已标为精选" : "已取消精选");
                      },
                    },
                    {
                      label: "在资源管理器中显示",
                      icon: <FolderOpen size={13} />,
                      onSelect: () => HopperService.revealInExplorer(g.path),
                    },
                    {
                      label: "复制文件路径",
                      icon: <Copy size={13} />,
                      onSelect: () => {
                        navigator.clipboard.writeText(g.path).catch(() => {});
                        onNotify("已复制文件路径");
                      },
                    },
                    { kind: "separator" },
                    {
                      label: "移入系统回收站",
                      icon: <Trash2 size={13} />,
                      danger: true,
                      onSelect: async () => {
                        await HopperService.moveToRecycleBin(g.path);
                        await onRefreshGallery();
                        onNotify("已安全移入系统回收站");
                      },
                    },
                  ])
                }
              >
                <div className="media-thumb-wrap">
                  {g.kind === "video" ? (
                    <video src={fileURL(g.path)} muted preload="metadata" />
                  ) : g.kind === "audio" ? (
                    <Music size={28} color="var(--text-tertiary)" />
                  ) : (
                    <img src={fileURL(g.path)} alt={g.name} loading="lazy" />
                  )}
                  <div className="media-overlay-top">
                    <span className="media-pill">{g.root}</span>
                    {g.kind === "video" && (
                      <span className="media-pill">
                        <Film size={10} />
                      </span>
                    )}
                  </div>
                </div>
                <div className="media-card-body">
                  <div className="media-card-title">{g.name}</div>
                  <div className="media-card-meta num">
                    <span>{g.resolution || `${g.size_kb.toFixed(0)} KB`}</span>
                    {g.starred && <Star size={12} fill="currentColor" color="var(--text-primary)" />}
                  </div>
                </div>
              </div>
            ))}
          </div>
          {filteredGallery.length === 0 && (
            <div className="panel empty-state">
              <ImageIcon size={26} />
              <div className="caption muted">当前筛选条件下没有作品，可在「设置」中添加画廊目录。</div>
            </div>
          )}
        </>
      )}

      {/* Create Project Modal */}
      {createOpen && (
        <div className="modal-scrim" onClick={() => setCreateOpen(false)}>
          <div className="modal-card" style={{ width: 460 }} onClick={(e) => e.stopPropagation()}>
            <div className="modal-head">
              <span className="section-title">新建项目分镜板</span>
              <button className="btn ghost sm" onClick={() => setCreateOpen(false)}>
                关闭
              </button>
            </div>
            <div className="modal-body">
              <div>
                <div className="field-label">项目名称 *</div>
                <input
                  className="input"
                  autoFocus
                  placeholder="例如：秋冬电影感短片 · 01"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      void handleCreateProject();
                    }
                  }}
                />
              </div>
              <div>
                <div className="field-label">项目说明（可选）</div>
                <textarea
                  className="textarea"
                  placeholder="记录视觉基调、画幅比例或镜头目标..."
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                />
              </div>
            </div>
            <div className="modal-foot">
              <button className="btn" onClick={() => setCreateOpen(false)}>
                取消
              </button>
              <button className="btn primary" onClick={handleCreateProject}>
                创建项目
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
