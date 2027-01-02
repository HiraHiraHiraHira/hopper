import React, { useEffect, useState } from "react";
import { X } from "lucide-react";
import type { LoraEntry, Project, Recipe } from "../mygo";

interface RenameRecipeModalProps {
  recipe: Recipe | null;
  onClose: () => void;
  onSave: (id: string, name: string, description: string) => Promise<void>;
}

export const RenameRecipeModal: React.FC<RenameRecipeModalProps> = ({
  recipe,
  onClose,
  onSave,
}) => {
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!recipe) return;
    setName(recipe.schema.name || "");
    setDesc(recipe.schema.description || "");
  }, [recipe]);

  useEffect(() => {
    if (!recipe) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [recipe, saving, onClose]);

  if (!recipe) return null;

  const trimmed = name.trim();
  const isDirty =
    trimmed !== (recipe.schema.name || "").trim() ||
    desc.trim() !== (recipe.schema.description || "").trim();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!trimmed || !isDirty || saving) return;
    setSaving(true);
    try {
      await onSave(recipe.schema.id, trimmed, desc.trim());
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-scrim" onClick={() => !saving && onClose()}>
      <form
        className="modal-card"
        style={{ width: 460 }}
        onClick={(e) => e.stopPropagation()}
        onSubmit={handleSubmit}
      >
        <div className="modal-head">
          <span className="section-title">重命名配方</span>
          <button type="button" className="btn ghost icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="modal-body">
          <div>
            <div className="field-label">
              <span>显示名称 *</span>
              <span className="caption code-text muted">{recipe.schema.id}</span>
            </div>
            <input
              className="input selectable"
              autoFocus
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="输入新的配方名称"
            />
          </div>
          <div>
            <div className="field-label">说明（可选）</div>
            <textarea
              className="textarea selectable"
              style={{ minHeight: 76 }}
              value={desc}
              onChange={(e) => setDesc(e.target.value)}
              placeholder="简短记录适用场景或画风..."
            />
          </div>
          {recipe.source === "builtin" && !recipe.overrides_builtin && (
            <div className="caption muted">
              内置配方改名会以个人配置保存，升级 Hopper 不会丢失，右键随时可恢复内置默认。
            </div>
          )}
        </div>
        <div className="modal-foot">
          <button type="button" className="btn" disabled={saving} onClick={onClose}>
            取消
          </button>
          <button type="submit" className="btn primary" disabled={saving || !trimmed || !isDirty}>
            {saving ? "保存中..." : "保存"}
          </button>
        </div>
      </form>
    </div>
  );
};

interface EditLoraModalProps {
  lora: LoraEntry | null;
  onClose: () => void;
  onSave: (lora: LoraEntry, strength: number, triggers: string[], summary: string) => Promise<void>;
}

export const EditLoraModal: React.FC<EditLoraModalProps> = ({
  lora,
  onClose,
  onSave,
}) => {
  const [strength, setStrength] = useState("0.8");
  const [triggers, setTriggers] = useState("");
  const [summary, setSummary] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!lora) return;
    setStrength(String(lora.strength || 0.8));
    setTriggers((lora.triggers || []).join(", "));
    setSummary(lora.summary || "");
  }, [lora]);

  useEffect(() => {
    if (!lora) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [lora, saving, onClose]);

  if (!lora) return null;

  const parsedWeight = parseFloat(strength);
  const validWeight = Number.isFinite(parsedWeight) && parsedWeight > 0 && parsedWeight <= 2.5;
  const origTriggers = (lora.triggers || []).join(", ");
  const isDirty =
    Math.abs((parsedWeight || 0) - (lora.strength || 0.8)) > 0.001 ||
    triggers.trim() !== origTriggers.trim() ||
    summary.trim() !== (lora.summary || "").trim();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!validWeight || !isDirty || saving) return;
    setSaving(true);
    try {
      const list = triggers
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      await onSave(lora, parsedWeight, list, summary.trim());
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-scrim" onClick={() => !saving && onClose()}>
      <form
        className="modal-card"
        style={{ width: 480 }}
        onClick={(e) => e.stopPropagation()}
        onSubmit={handleSubmit}
      >
        <div className="modal-head">
          <span className="section-title">编辑 LoRA 元数据</span>
          <button type="button" className="btn ghost icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="modal-body">
          <div className="caption code-text muted" style={{ wordBreak: "break-all" }}>
            {lora.comfy_name} · {lora.arch}
          </div>
          <div className="form-grid-2">
            <div>
              <div className="field-label">推荐权重 (0.1 - 2.5)</div>
              <input
                type="number"
                step="0.05"
                min="0.1"
                max="2.5"
                className="input num"
                autoFocus
                value={strength}
                onChange={(e) => setStrength(e.target.value)}
              />
            </div>
            <div>
              <div className="field-label">触发词（逗号分隔）</div>
              <input
                className="input selectable"
                value={triggers}
                onChange={(e) => setTriggers(e.target.value)}
                placeholder="例如：ghiblistyle, warm light"
              />
            </div>
          </div>
          <div>
            <div className="field-label">风格备注</div>
            <textarea
              className="textarea selectable"
              style={{ minHeight: 72 }}
              value={summary}
              onChange={(e) => setSummary(e.target.value)}
              placeholder="记录画风特征、适配底模或权重建议..."
            />
          </div>
        </div>
        <div className="modal-foot">
          <button type="button" className="btn" disabled={saving} onClick={onClose}>
            取消
          </button>
          <button type="submit" className="btn primary" disabled={saving || !validWeight || !isDirty}>
            {saving ? "保存中..." : "保存"}
          </button>
        </div>
      </form>
    </div>
  );
};

interface RenameProjectModalProps {
  project: Project | null;
  onClose: () => void;
  onSave: (slug: string, name: string, desc: string) => Promise<void>;
}

export const RenameProjectModal: React.FC<RenameProjectModalProps> = ({
  project,
  onClose,
  onSave,
}) => {
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!project) return;
    setName(project.name || "");
    setDesc(project.description || "");
  }, [project]);

  useEffect(() => {
    if (!project) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [project, saving, onClose]);

  if (!project) return null;

  const trimmed = name.trim();
  const isDirty =
    trimmed !== (project.name || "").trim() ||
    desc.trim() !== (project.description || "").trim();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!trimmed || !isDirty || saving) return;
    setSaving(true);
    try {
      await onSave(project.slug, trimmed, desc.trim());
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-scrim" onClick={() => !saving && onClose()}>
      <form
        className="modal-card"
        style={{ width: 460 }}
        onClick={(e) => e.stopPropagation()}
        onSubmit={handleSubmit}
      >
        <div className="modal-head">
          <span className="section-title">重命名项目</span>
          <button type="button" className="btn ghost icon-only" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        <div className="modal-body">
          <div>
            <div className="field-label">
              <span>项目名称 *</span>
              <span className="caption code-text muted">{project.slug}</span>
            </div>
            <input
              className="input selectable"
              autoFocus
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div>
            <div className="field-label">项目说明（可选）</div>
            <textarea
              className="textarea selectable"
              style={{ minHeight: 72 }}
              value={desc}
              onChange={(e) => setDesc(e.target.value)}
            />
          </div>
        </div>
        <div className="modal-foot">
          <button type="button" className="btn" disabled={saving} onClick={onClose}>
            取消
          </button>
          <button type="submit" className="btn primary" disabled={saving || !trimmed || !isDirty}>
            {saving ? "保存中..." : "保存"}
          </button>
        </div>
      </form>
    </div>
  );
};
