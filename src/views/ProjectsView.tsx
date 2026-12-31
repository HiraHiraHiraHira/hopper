import React, { useMemo, useState } from "react";
import {
  Film,
  FolderPlus,
  GitBranch,
  Image as ImageIcon,
  Music,
  Plus,
  Search,
  Star,
  Upload,
} from "lucide-react";
import {
  HopperService,
  type Asset,
  type GalleryItem,
  type Project,
} from "../mygo";
import type { LightboxTarget } from "../components/LightboxModal";

interface ProjectsViewProps {
  projects: Project[];
  gallery: GalleryItem[];
  fileURL: (p: string) => string;
  onRefreshProjects: () => Promise<void>;
  onRefreshGallery: () => Promise<void>;
  onOpenLightbox: (target: LightboxTarget) => void;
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

  const handleImportRef = async () => {
    if (!activeProject) {
      onNotify("请先创建一个项目");
      return;
    }
    try {
      const picked = await HopperService.pickMediaFile("image");
      if (!picked) return;
      await HopperService.addProjectAsset(activeProject.slug, {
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
                  placeholder="例如：秋冬电影感短片 · 01"
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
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
