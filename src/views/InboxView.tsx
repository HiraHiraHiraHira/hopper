import React, { useEffect, useMemo, useState } from "react";
import {
  Archive,
  ArrowUpRight,
  Bot,
  Check,
  Copy,
  FileCode2,
  Inbox as InboxIcon,
  Play,
  Plus,
  Trash2,
  User,
} from "lucide-react";
import {
  HopperService,
  type Item,
  type LoraEntry,
  type Project,
  type Recipe,
} from "../mygo";
import type { ContextMenuItem } from "../components/ContextMenu";
import { DynamicForm } from "../components/DynamicForm";

interface InboxViewProps {
  items: Item[];
  recipes: Recipe[];
  projects: Project[];
  loras: LoraEntry[];
  fileURL: (p: string) => string;
  onRefresh: () => Promise<void>;
  onOpenInStudio: (opts: {
    recipeID?: string;
    params?: Record<string, unknown>;
    projectSlug?: string;
  }) => void;
  onOpenContextMenu: (e: React.MouseEvent, items: ContextMenuItem[]) => void;
  onNotify: (msg: string) => void;
}

const STATUS_LABELS: Record<string, { label: string; tone: string }> = {
  pending: { label: "待你拍板", tone: "accent" },
  running: { label: "生成中", tone: "warn" },
  done: { label: "已完成", tone: "ok" },
  dismissed: { label: "已归档", tone: "" },
};

export const InboxView: React.FC<InboxViewProps> = ({
  items,
  recipes,
  projects,
  loras,
  fileURL,
  onRefresh,
  onOpenInStudio,
  onOpenContextMenu,
  onNotify,
}) => {
  const [filter, setFilter] = useState<"pending" | "all">("pending");
  const [selectedID, setSelectedID] = useState<string>("");
  const [editParams, setEditParams] = useState<Record<string, unknown>>({});
  const [editProject, setEditProject] = useState<string>("");
  const [busy, setBusy] = useState(false);
  const [checkedIDs, setCheckedIDs] = useState<string[]>([]);
  const [newOpen, setNewOpen] = useState(false);
  const [newTitle, setNewTitle] = useState("");
  const [newRecipeID, setNewRecipeID] = useState(recipes[0]?.schema.id || "");
  const [newPrompt, setNewPrompt] = useState("");
  const [newNote, setNewNote] = useState("");
  const [newProject, setNewProject] = useState("");
  const [dynamicOptions, setDynamicOptions] = useState<Record<string, string[]>>({});

  useEffect(() => {
    if (!newOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setNewOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [newOpen]);

  useEffect(() => {
    if (!newRecipeID && recipes.length > 0) {
      setNewRecipeID(recipes[0].schema.id);
    }
  }, [recipes, newRecipeID]);

  const visibleItems = useMemo(() => {
    if (filter === "all") return items;
    return items.filter((it) => it.status === "pending" || it.status === "running");
  }, [items, filter]);

  const pendingVisible = useMemo(
    () => visibleItems.filter((it) => it.status === "pending"),
    [visibleItems]
  );

  const validChecked = useMemo(() => {
    const pendingSet = new Set(pendingVisible.map((it) => it.id));
    return checkedIDs.filter((id) => pendingSet.has(id));
  }, [checkedIDs, pendingVisible]);

  const toggleChecked = (id: string) => {
    setCheckedIDs((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
    );
  };

  const toggleSelectAllPending = () => {
    if (validChecked.length === pendingVisible.length && pendingVisible.length > 0) {
      setCheckedIDs([]);
    } else {
      setCheckedIDs(pendingVisible.map((it) => it.id));
    }
  };

  const handleBatchApprove = async () => {
    if (validChecked.length === 0) return;
    setBusy(true);
    try {
      const res = await HopperService.approveInboxBatch(validChecked);
      const okCount = Number((res as Record<string, unknown>)?.approved || 0);
      const failCount = Number((res as Record<string, unknown>)?.failed || 0);
      setCheckedIDs([]);
      await onRefresh();
      onNotify(
        failCount > 0
          ? `已批量放行 ${okCount} 项，${failCount} 项失败`
          : `已按单卡队列顺序批量放行 ${okCount} 项`
      );
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  };

  const handleBatchDismiss = async () => {
    if (validChecked.length === 0) return;
    setBusy(true);
    try {
      const cnt = await HopperService.dismissInboxBatch(validChecked);
      setCheckedIDs([]);
      await onRefresh();
      onNotify(`已批量归档 ${cnt} 项`);
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  };

  const selected = useMemo(() => {
    return visibleItems.find((x) => x.id === selectedID) || visibleItems[0] || null;
  }, [visibleItems, selectedID]);

  useEffect(() => {
    if (selected) {
      setSelectedID(selected.id);
      setEditParams(selected.params || {});
      setEditProject(selected.project_slug || "");
    }
  }, [selected?.id]);

  const activeRecipe = useMemo(() => {
    if (!selected?.recipe_id) return null;
    return recipes.find((r) => r.schema.id === selected.recipe_id) || null;
  }, [selected, recipes]);

  useEffect(() => {
    if (!activeRecipe) {
      setDynamicOptions({});
      return;
    }
    let cancelled = false;
    HopperService.getRecipeFieldOptions(activeRecipe.schema.id, false)
      .then((opts) => {
        if (!cancelled) setDynamicOptions(opts || {});
      })
      .catch(() => {
        if (!cancelled) setDynamicOptions({});
      });
    return () => {
      cancelled = true;
    };
  }, [activeRecipe?.schema.id]);

  const handleApprove = async () => {
    if (!selected) return;
    setBusy(true);
    try {
      if (selected.kind === "draft") {
        await HopperService.updateInboxParams(selected.id, editParams, editProject);
      }
      await HopperService.approveInboxItem(selected.id);
      onNotify(
        selected.kind === "recipe_proposal"
          ? `已采纳配方：${selected.proposed_schema?.name || selected.recipe_id}`
          : `已放行生成：${selected.title}`
      );
      await onRefresh();
    } catch (e) {
      onNotify(String(e));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateDraft = async () => {
    if (!newTitle.trim()) {
      onNotify("请输入草稿标题");
      return;
    }
    try {
      const created = await HopperService.pushInboxDraft({
        id: "",
        kind: "draft",
        status: "pending",
        title: newTitle.trim(),
        from: "human",
        note: newNote.trim(),
        recipe_id: newRecipeID,
        project_slug: newProject,
        params: newPrompt.trim() ? { prompt: newPrompt.trim() } : {},
        created_at: "",
        updated_at: "",
      });
      setNewOpen(false);
      setNewTitle("");
      setNewPrompt("");
      setNewNote("");
      setSelectedID(created.id);
      await onRefresh();
      onNotify("已保存草稿至收件箱");
    } catch (e) {
      onNotify(String(e));
    }
  };

  return (
    <div className="split-view">
      {/* Left List */}
      <div className="split-list-col">
        <div className="split-list-head">
          <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
            <div className="segmented">
              <button
                className={`seg-btn ${filter === "pending" ? "active" : ""}`}
                onClick={() => setFilter("pending")}
              >
                待审 ({items.filter((i) => i.status === "pending" || i.status === "running").length})
              </button>
              <button
                className={`seg-btn ${filter === "all" ? "active" : ""}`}
                onClick={() => setFilter("all")}
              >
                全部 ({items.length})
              </button>
            </div>
            <button className="btn sm" onClick={() => setNewOpen(true)}>
              <Plus size={13} />
              新建
            </button>
          </div>
          <div className="caption muted">
            AI Agent 通过 <span className="code-text">hopper draft</span> 或 MCP 推送的草稿与新配方提案均在此交接。
          </div>
          {pendingVisible.length > 0 && (
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 6, paddingTop: 4 }}>
              <label style={{ display: "inline-flex", alignItems: "center", gap: 6, fontSize: 12, cursor: "pointer", color: "var(--text-secondary)" }}>
                <input
                  type="checkbox"
                  checked={validChecked.length > 0 && validChecked.length === pendingVisible.length}
                  onChange={toggleSelectAllPending}
                />
                <span>
                  {validChecked.length > 0
                    ? `已选 ${validChecked.length} / ${pendingVisible.length}`
                    : `全选待审 (${pendingVisible.length})`}
                </span>
              </label>
              {validChecked.length > 0 && (
                <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
                  <button
                    className="btn sm"
                    disabled={busy}
                    onClick={handleBatchApprove}
                  >
                    <Play size={11} />
                    批量放行 ({validChecked.length})
                  </button>
                  <button
                    className="btn ghost sm"
                    disabled={busy}
                    onClick={handleBatchDismiss}
                    title="批量归档所选"
                  >
                    <Archive size={12} />
                  </button>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="split-list-body">
          {visibleItems.map((it) => {
            const st = STATUS_LABELS[it.status] || { label: it.status, tone: "" };
            const isAgent = it.from.startsWith("agent");
            const isPending = it.status === "pending";
            const isChecked = validChecked.includes(it.id);
            return (
              <div
                key={it.id}
                className={`list-row ${selected?.id === it.id ? "active" : ""}`}
                role="button"
                tabIndex={0}
                onClick={() => setSelectedID(it.id)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") setSelectedID(it.id);
                }}
                onContextMenu={(e) => {
                  const menuItems: ContextMenuItem[] = [];
                  if (it.status === "pending") {
                    menuItems.push({
                      label: it.kind === "recipe_proposal" ? "采纳此配方" : "放行生成",
                      icon: it.kind === "recipe_proposal" ? <Check size={13} /> : <Play size={13} />,
                      onSelect: async () => {
                        await HopperService.approveInboxItem(it.id);
                        await onRefresh();
                        onNotify(it.kind === "recipe_proposal" ? "已采纳配方" : `已放行生成：${it.title}`);
                      },
                    });
                    if (it.kind === "draft") {
                      menuItems.push({
                        label: "在创作台打开",
                        icon: <ArrowUpRight size={13} />,
                        onSelect: () =>
                          onOpenInStudio({
                            recipeID: it.recipe_id,
                            params: it.params || {},
                            projectSlug: it.project_slug,
                          }),
                      });
                    }
                    menuItems.push({
                      label: "归档",
                      icon: <Archive size={13} />,
                      onSelect: async () => {
                        await HopperService.dismissInboxItem(it.id);
                        await onRefresh();
                        onNotify("已归档");
                      },
                    });
                  }
                  menuItems.push(
                    {
                      label: "复制标题",
                      icon: <Copy size={13} />,
                      onSelect: () => {
                        navigator.clipboard.writeText(it.title).catch(() => {});
                        onNotify("已复制标题");
                      },
                    },
                    { kind: "separator" },
                    {
                      label: "删除条目",
                      icon: <Trash2 size={13} />,
                      danger: true,
                      onSelect: async () => {
                        await HopperService.deleteInboxItem(it.id);
                        await onRefresh();
                        onNotify("已移除条目");
                      },
                    }
                  );
                  onOpenContextMenu(e, menuItems);
                }}
              >
                <div className="list-row-title">
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 8, minWidth: 0, overflow: "hidden" }}>
                    {isPending && (
                      <input
                        type="checkbox"
                        checked={isChecked}
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => toggleChecked(it.id)}
                        aria-label={`选择 ${it.title}`}
                      />
                    )}
                    <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                      {it.title}
                    </span>
                  </span>
                  <span className={`tag ${st.tone}`}>{st.label}</span>
                </div>
                <div className="list-row-meta">
                  <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                    {isAgent ? <Bot size={11} /> : <User size={11} />}
                    <span className="code-text">{it.from}</span>
                  </span>
                  {it.recipe_id && <span className="code-text">· {it.recipe_id}</span>}
                  {it.kind === "recipe_proposal" && <span className="tag">新工作流</span>}
                </div>
              </div>
            );
          })}
          {visibleItems.length === 0 && (
            <div className="empty-state" style={{ padding: "48px 16px" }}>
              <InboxIcon size={24} />
              <div style={{ fontSize: 13.5, fontWeight: 500, color: "var(--text-primary)" }}>
                收件箱已清空
              </div>
              <div className="caption muted">
                让你的 Agent 调用 <span className="code-text">hopper_push_draft</span>，或点击上方「新建」存入灵感。
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Right Detail Inspector */}
      <div className="split-detail-col">
        {!selected ? (
          <div className="empty-state">
            <InboxIcon size={28} />
            <div style={{ fontSize: 14, fontWeight: 550, color: "var(--text-primary)" }}>
              选择左侧条目查看详情并决定是否放行
            </div>
            <div className="caption muted" style={{ maxWidth: 420 }}>
              智能体只负责起草参数与工作流，不会自己开跑；你看过、点头之后，才会真正执行。
            </div>
          </div>
        ) : (
          <div style={{ maxWidth: 740, display: "flex", flexDirection: "column", gap: 20 }}>
            {/* Header */}
            <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", gap: 16 }}>
              <div>
                <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 6 }}>
                  <span className={`tag ${(STATUS_LABELS[selected.status] || {}).tone || ""}`}>
                    {(STATUS_LABELS[selected.status] || { label: selected.status }).label}
                  </span>
                  <span className="tag code-text">{selected.from}</span>
                  {selected.recipe_id && <span className="tag code-text">{selected.recipe_id}</span>}
                </div>
                <h2 style={{ fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>
                  {selected.title}
                </h2>
              </div>

              <div style={{ display: "flex", alignItems: "center", gap: 8, flexShrink: 0 }}>
                {selected.status === "pending" && (
                  <>
                    <button
                      className="btn primary"
                      disabled={busy}
                      onClick={handleApprove}
                    >
                      {selected.kind === "recipe_proposal" ? <Check size={14} /> : <Play size={14} />}
                      {busy
                        ? "提交中..."
                        : selected.kind === "recipe_proposal"
                        ? "采纳此配方"
                        : "放行生成"}
                    </button>
                    {selected.kind === "draft" && (
                      <button
                        className="btn"
                        onClick={() =>
                          onOpenInStudio({
                            recipeID: selected.recipe_id,
                            params: editParams,
                            projectSlug: editProject,
                          })
                        }
                      >
                        <ArrowUpRight size={14} />
                        在创作台打开
                      </button>
                    )}
                    <button
                      className="btn ghost"
                      title="归档"
                      onClick={async () => {
                        await HopperService.dismissInboxItem(selected.id);
                        await onRefresh();
                        onNotify("已归档");
                      }}
                    >
                      <Archive size={14} />
                    </button>
                  </>
                )}
                <button
                  className="btn ghost"
                  title="删除"
                  onClick={async () => {
                    await HopperService.deleteInboxItem(selected.id);
                    await onRefresh();
                    onNotify("已移除条目");
                  }}
                >
                  <Trash2 size={14} />
                </button>
              </div>
            </div>

            {selected.note && (
              <div className="panel panel-pad" style={{ background: "var(--bg-subtle)" }}>
                <div className="caption" style={{ color: "var(--text-primary)", lineHeight: 1.6 }}>
                  {selected.note}
                </div>
              </div>
            )}

            {selected.error && (
              <div className="panel panel-pad" style={{ borderColor: "var(--danger-border)", background: "var(--danger-soft)", color: "var(--danger-text)", fontSize: 13 }}>
                上次执行报错：{selected.error}
              </div>
            )}

            {/* Recipe Proposal Inspector */}
            {selected.kind === "recipe_proposal" && selected.proposed_schema ? (
              <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 14 }}>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <FileCode2 size={16} />
                  <span className="section-title">
                    提议新增配方：{selected.proposed_schema.name} ({selected.proposed_schema.id})
                  </span>
                </div>
                <div className="caption">
                  分类：{selected.proposed_schema.category} · 架构：{selected.proposed_schema.arch || "自定义"} · 暴露参数：
                  {selected.proposed_schema.fields?.length || 0} 项 · 节点数：
                  {Object.keys(selected.proposed_workflow || {}).length}
                </div>
                <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
                  {(selected.proposed_schema.fields || []).map((f) => (
                    <span key={f.key} className="tag code-text">
                      {f.key}: {f.type}
                    </span>
                  ))}
                </div>
                <pre className="code-block" style={{ maxHeight: 260 }}>
                  {JSON.stringify(selected.proposed_schema, null, 2)}
                </pre>
              </div>
            ) : (
              /* Draft Parameter Inspector */
              <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 16 }}>
                <div className="form-grid-2">
                  <div>
                    <div className="field-label">归档项目（自动记录血缘）</div>
                    <select
                      className="select"
                      value={editProject}
                      onChange={(e) => setEditProject(e.target.value)}
                    >
                      <option value="">仅保存到默认输出目录</option>
                      {projects.map((p) => (
                        <option key={p.slug} value={p.slug}>
                          {p.name} ({p.slug})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <div className="field-label">配方引擎</div>
                    <input
                      className="input code-text"
                      value={activeRecipe ? `${activeRecipe.schema.name} (${activeRecipe.schema.id})` : selected.recipe_id || ""}
                      readOnly
                    />
                  </div>
                </div>

                {activeRecipe ? (
                  <DynamicForm
                    schema={activeRecipe.schema}
                    values={editParams}
                    onChange={setEditParams}
                    loras={loras}
                    dynamicOptions={dynamicOptions}
                    fileURL={fileURL}
                    onNotify={onNotify}
                  />
                ) : (
                  <pre className="code-block">{JSON.stringify(editParams, null, 2)}</pre>
                )}
              </div>
            )}

            {/* Completed Outputs */}
            {selected.output_paths && selected.output_paths.length > 0 && (
              <div>
                <div className="field-label">已产出成图</div>
                <div className="media-grid">
                  {selected.output_paths.map((p) => (
                    <div key={p} className="media-card" onClick={() => HopperService.openPath(p)}>
                      <div className="media-thumb-wrap">
                        <img src={fileURL(p)} alt={p} />
                      </div>
                      <div className="media-card-body">
                        <div className="media-card-title">{p.split(/[\\/]/).pop()}</div>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </div>

      {/* Create Human Draft Modal */}
      {newOpen && (
        <div className="modal-scrim" onClick={() => setNewOpen(false)}>
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="modal-head">
              <span className="section-title">新建待审草稿</span>
              <button className="btn ghost sm" onClick={() => setNewOpen(false)}>
                关闭
              </button>
            </div>
            <div className="modal-body">
              <div>
                <div className="field-label">草稿标题 *</div>
                <input
                  className="input"
                  placeholder="例如：秋冬画册封面 · 暖窗光构图"
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                />
              </div>
              <div className="form-grid-2">
                <div>
                  <div className="field-label">使用配方</div>
                  <select
                    className="select"
                    value={newRecipeID}
                    onChange={(e) => setNewRecipeID(e.target.value)}
                  >
                    {recipes.map((r) => (
                      <option key={r.schema.id} value={r.schema.id}>
                        {r.schema.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <div className="field-label">归档项目（可选）</div>
                  <select
                    className="select"
                    value={newProject}
                    onChange={(e) => setNewProject(e.target.value)}
                  >
                    <option value="">暂不绑定项目</option>
                    {projects.map((p) => (
                      <option key={p.slug} value={p.slug}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div>
                <div className="field-label">初始提示词</div>
                <textarea
                  className="textarea selectable"
                  placeholder="写下镜头构想或主体描述..."
                  value={newPrompt}
                  onChange={(e) => setNewPrompt(e.target.value)}
                />
              </div>
              <div>
                <div className="field-label">备注（可选）</div>
                <input
                  className="input"
                  placeholder="说明为何要尝试这组参数..."
                  value={newNote}
                  onChange={(e) => setNewNote(e.target.value)}
                />
              </div>
            </div>
            <div className="modal-foot">
              <button className="btn" onClick={() => setNewOpen(false)}>
                取消
              </button>
              <button className="btn primary" onClick={handleCreateDraft}>
                存入收件箱
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
