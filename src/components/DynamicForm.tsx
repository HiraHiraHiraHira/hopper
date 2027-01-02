import React, { useEffect, useMemo, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  File as FileIcon,
  Film,
  Image as ImageIcon,
  Music,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import {
  HopperService,
  type FieldSpec,
  type LoraEntry,
  type Schema,
} from "../mygo";
import {
  ASPECT_RATIOS,
  currentRatioLabel,
  fitAspectRatio,
  matchAspectRatio,
} from "../utils/aspectRatio";
import { mergeDynamicOptions } from "../utils/fieldOptions";

export interface StackedLoRA {
  name: string;
  strength: number;
}

interface DynamicFormProps {
  schema: Schema;
  values: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  loras: LoraEntry[];
  dynamicOptions?: Record<string, string[]>;
  onRefreshOptions?: () => void;
  fileURL: (p: string) => string;
  onNotify?: (msg: string) => void;
}

function parseLoras(val: unknown): StackedLoRA[] {
  if (!val) return [];
  if (Array.isArray(val)) {
    return val
      .map((item) => {
        if (typeof item === "string") {
          const idx = item.lastIndexOf(":");
          if (idx > 1) {
            const num = parseFloat(item.slice(idx + 1));
            if (!Number.isNaN(num)) {
              return { name: item.slice(0, idx).trim(), strength: num };
            }
          }
          return { name: item.trim(), strength: 0.8 };
        }
        if (item && typeof item === "object") {
          const rec = item as Record<string, unknown>;
          return {
            name: String(rec.name ?? ""),
            strength: Number(rec.strength ?? 0.8),
          };
        }
        return { name: "", strength: 0.8 };
      })
      .filter((x) => x.name);
  }
  if (typeof val === "string" && val.trim()) {
    return val
      .split(",")
      .map((p) => p.trim())
      .filter(Boolean)
      .map((p) => {
        const idx = p.lastIndexOf(":");
        if (idx > 1) {
          const num = parseFloat(p.slice(idx + 1));
          if (!Number.isNaN(num)) {
            return { name: p.slice(0, idx).trim(), strength: num };
          }
        }
        return { name: p, strength: 0.8 };
      });
  }
  return [];
}

export const DynamicForm: React.FC<DynamicFormProps> = ({
  schema,
  values,
  onChange,
  loras,
  dynamicOptions,
  onRefreshOptions,
  fileURL,
  onNotify,
}) => {
  const [showAdvanced, setShowAdvanced] = useState(
    () => new URLSearchParams(window.location.search).get("advanced") === "1"
  );
  const [polishingKey, setPolishingKey] = useState<string | null>(null);
  const [loraPickerOpen, setLoraPickerOpen] = useState(false);
  const [loraSearch, setLoraSearch] = useState("");
  const [manualKeys, setManualKeys] = useState<Record<string, boolean>>({});

  const { basicFields, advancedFields } = useMemo(() => {
    const basic: FieldSpec[] = [];
    const adv: FieldSpec[] = [];
    for (const f of schema.fields || []) {
      if (f.advanced) adv.push(f);
      else basic.push(f);
    }
    return { basicFields: basic, advancedFields: adv };
  }, [schema]);

  // Auto-expand advanced section when an explicit non-default override (e.g. imported checkpoint) is passed in
  useEffect(() => {
    const hasAdvOverride = advancedFields.some((f) => {
      const v = values[f.key];
      return v !== undefined && v !== "" && v !== f.default;
    });
    if (hasAdvOverride) {
      setShowAdvanced(true);
    }
  }, [schema.id, values, advancedFields]);

  useEffect(() => {
    setManualKeys({});
  }, [schema.id]);

  const setField = (key: string, val: unknown) => {
    onChange({ ...values, [key]: val });
  };

  const handlePolish = async (key: string) => {
    const current = String(values[key] ?? "").trim();
    if (!current) {
      onNotify?.("请先输入简短画面描述");
      return;
    }
    setPolishingKey(key);
    try {
      const style =
        schema.arch?.toLowerCase().includes("noob") ||
        schema.arch?.toLowerCase().includes("anima")
          ? "anime"
          : schema.arch?.toLowerCase().includes("moss")
          ? "chinese"
          : "default";
      const refined = await HopperService.polishPrompt(current, style);
      setField(key, refined);
      onNotify?.("已完成本地提示词润色");
    } catch (e) {
      onNotify?.(String(e));
    } finally {
      setPolishingKey(null);
    }
  };

  const renderField = (f: FieldSpec) => {
    const val = values[f.key] ?? f.default ?? "";

    if (f.type === "textarea") {
      const canPolish = f.key === "prompt";
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>
              {f.label}
              {f.required ? " *" : ""}
            </span>
            {canPolish && (
              <button
                type="button"
                className="btn ghost sm"
                disabled={polishingKey === f.key}
                onClick={() => handlePolish(f.key)}
              >
                <Sparkles size={12} />
                {polishingKey === f.key ? "润色中..." : "本地润色"}
              </button>
            )}
          </div>
          <textarea
            className="textarea selectable"
            value={String(val ?? "")}
            placeholder={f.placeholder || ""}
            onChange={(e) => setField(f.key, e.target.value)}
          />
          {f.description && <div className="caption muted" style={{ marginTop: 4 }}>{f.description}</div>}
        </div>
      );
    }

    if (f.type === "image") {
      const imgPath = String(val ?? "");
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>
              {f.label}
              {f.required ? " *" : ""}
            </span>
            {imgPath && (
              <button
                type="button"
                className="btn ghost sm"
                onClick={() => setField(f.key, "")}
              >
                清除
              </button>
            )}
          </div>
          <div
            className="image-drop-box"
            role="button"
            tabIndex={0}
            onClick={async () => {
              try {
                const picked = await HopperService.pickMediaFile("image");
                if (picked) setField(f.key, picked);
              } catch {
                // user cancelled
              }
            }}
            onKeyDown={async (e) => {
              if (e.key === "Enter" || e.key === " ") {
                const picked = await HopperService.pickMediaFile("image");
                if (picked) setField(f.key, picked);
              }
            }}
          >
            {imgPath ? (
              <img
                className="image-drop-thumb"
                src={fileURL(imgPath)}
                alt="input"
              />
            ) : (
              <div
                className="image-drop-thumb"
                style={{ display: "flex", alignItems: "center", justifyContent: "center" }}
              >
                <ImageIcon size={20} color="var(--text-tertiary)" />
              </div>
            )}
            <div style={{ minWidth: 0, flex: 1 }}>
              <div style={{ fontSize: 13, fontWeight: 500, color: "var(--text-primary)" }}>
                {imgPath ? imgPath.split(/[\\/]/).pop() : "点击选择图片，或直接拖入窗口"}
              </div>
              <div className="caption muted code-text" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                {imgPath || "支持 PNG / JPG / WebP"}
              </div>
            </div>
            <Upload size={15} color="var(--text-tertiary)" />
          </div>
        </div>
      );
    }

    if (f.type === "video" || f.type === "audio" || f.type === "file") {
      const mediaPath = String(val ?? "");
      const pickKind = f.type === "file" ? "all" : f.type;
      const hint =
        f.type === "video"
          ? "支持 MP4 / WebM / MOV / MKV"
          : f.type === "audio"
          ? "支持 WAV / MP3 / FLAC / OGG"
          : "选择本地文件";
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>
              {f.label}
              {f.required ? " *" : ""}
            </span>
            {mediaPath && (
              <button
                type="button"
                className="btn ghost sm"
                onClick={() => setField(f.key, "")}
              >
                清除
              </button>
            )}
          </div>
          <div
            className="image-drop-box"
            role="button"
            tabIndex={0}
            onClick={async () => {
              try {
                const picked = await HopperService.pickMediaFile(pickKind);
                if (picked) setField(f.key, picked);
              } catch {
                // user cancelled
              }
            }}
            onKeyDown={async (e) => {
              if (e.key === "Enter" || e.key === " ") {
                const picked = await HopperService.pickMediaFile(pickKind);
                if (picked) setField(f.key, picked);
              }
            }}
          >
            <div
              className="image-drop-thumb"
              style={{ display: "flex", alignItems: "center", justifyContent: "center" }}
            >
              {f.type === "video" ? (
                <Film size={20} color="var(--text-tertiary)" />
              ) : f.type === "audio" ? (
                <Music size={20} color="var(--text-tertiary)" />
              ) : (
                <FileIcon size={20} color="var(--text-tertiary)" />
              )}
            </div>
            <div style={{ minWidth: 0, flex: 1 }}>
              <div style={{ fontSize: 13, fontWeight: 500, color: "var(--text-primary)" }}>
                {mediaPath ? mediaPath.split(/[\\/]/).pop() : `点击选择${f.type === "video" ? "视频" : f.type === "audio" ? "音频" : "文件"}`}
              </div>
              <div className="caption muted code-text" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                {mediaPath || hint}
              </div>
            </div>
            <Upload size={15} color="var(--text-tertiary)" />
          </div>
        </div>
      );
    }

    if (f.type === "lora_stack") {
      const activeList = parseLoras(val);
      const hint = (f.arch_hint || schema.arch || "").toLowerCase();
      const filteredLoras = loras.filter((lr) => {
        const matchesSearch =
          !loraSearch.trim() ||
          `${lr.name} ${lr.arch} ${lr.summary ?? ""}`
            .toLowerCase()
            .includes(loraSearch.trim().toLowerCase());
        if (!matchesSearch) return false;
        if (!loraSearch.trim() && hint) {
          return lr.arch.toLowerCase().includes(hint.split(" ")[0]) || lr.arch === "Other";
        }
        return true;
      });

      const addLora = (lr: LoraEntry) => {
        if (activeList.length >= 3) {
          onNotify?.("最多同时叠挂 3 个 LoRA");
          return;
        }
        if (activeList.some((x) => x.name === lr.comfy_name)) return;
        const next = [...activeList, { name: lr.comfy_name, strength: lr.strength || 0.8 }];
        setField(f.key, next);
        setLoraPickerOpen(false);
      };

      return (
        <div key={f.key}>
          <div className="field-label">
            <span>{f.label}</span>
            <button
              type="button"
              className="btn sm"
              disabled={activeList.length >= 3}
              onClick={() => setLoraPickerOpen((o) => !o)}
            >
              <Plus size={12} />
              添加 LoRA
            </button>
          </div>

          {activeList.length > 0 && (
            <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 8 }}>
              {activeList.map((item, idx) => (
                <div key={item.name + idx} className="lora-stack-item">
                  <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
                    <span className="code-text" style={{ fontSize: 12, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                      {item.name}
                    </span>
                    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                      <span className="num caption">{item.strength.toFixed(2)}</span>
                      <button
                        type="button"
                        className="btn ghost icon-only"
                        onClick={() => {
                          const next = activeList.filter((_, i) => i !== idx);
                          setField(f.key, next);
                        }}
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </div>
                  <input
                    type="range"
                    className="range-input"
                    min={0.1}
                    max={1.5}
                    step={0.05}
                    value={item.strength}
                    onChange={(e) => {
                      const next = activeList.map((x, i) =>
                        i === idx ? { ...x, strength: parseFloat(e.target.value) } : x
                      );
                      setField(f.key, next);
                    }}
                  />
                </div>
              ))}
            </div>
          )}

          {loraPickerOpen && (
            <div className="panel panel-pad" style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              <input
                className="input"
                placeholder={`搜索本地 LoRA（推荐架构：${f.arch_hint || schema.arch || "全部"}）...`}
                value={loraSearch}
                onChange={(e) => setLoraSearch(e.target.value)}
              />
              <div style={{ maxHeight: 168, overflowY: "auto", display: "flex", flexDirection: "column", gap: 4 }}>
                {filteredLoras.slice(0, 24).map((lr) => (
                  <button
                    key={lr.path}
                    type="button"
                    className="list-row"
                    style={{ padding: "6px 8px" }}
                    onClick={() => addLora(lr)}
                  >
                    <div className="list-row-title" style={{ fontSize: 12.5 }}>
                      <span>{lr.name}</span>
                      <span className="tag">{lr.arch}</span>
                    </div>
                  </button>
                ))}
                {filteredLoras.length === 0 && (
                  <div className="caption muted" style={{ padding: 8 }}>
                    未匹配到 LoRA，请先在「设置」中配置模型目录，或清空关键词查看全部。
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      );
    }

    if (f.type === "slider") {
      const numVal = Number(val ?? f.default ?? 1);
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>{f.label}</span>
            <span className="num">{numVal.toFixed(2)}</span>
          </div>
          <input
            type="range"
            className="range-input"
            min={f.min ?? 0}
            max={f.max ?? 10}
            step={f.step ?? 0.1}
            value={numVal}
            onChange={(e) => setField(f.key, parseFloat(e.target.value))}
          />
        </div>
      );
    }

    if (f.type === "select") {
      const merged = mergeDynamicOptions(f, dynamicOptions?.[f.key], val);
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>{f.label}</span>
            {onRefreshOptions && f.node_id && (
              <button
                type="button"
                className="btn ghost sm"
                onClick={onRefreshOptions}
                title="从 ComfyUI 刷新可选列表"
              >
                <RefreshCw size={11} />
                刷新
              </button>
            )}
          </div>
          <select
            className="select"
            value={String(val ?? "")}
            onChange={(e) => setField(f.key, e.target.value)}
          >
            {merged.options.map((opt) => (
              <option key={opt} value={opt}>
                {opt}
              </option>
            ))}
          </select>
        </div>
      );
    }

    if (f.type === "boolean") {
      return (
        <label
          key={f.key}
          style={{ display: "flex", alignItems: "center", justifyContent: "space-between", cursor: "pointer" }}
        >
          <span style={{ fontSize: 13 }}>{f.label}</span>
          <input
            type="checkbox"
            checked={Boolean(val)}
            onChange={(e) => setField(f.key, e.target.checked)}
          />
        </label>
      );
    }

    if (f.type === "integer" || f.type === "number") {
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>{f.label}</span>
            {f.align_to ? <span className="caption muted">×{f.align_to}</span> : null}
          </div>
          <input
            type="number"
            className="input num"
            min={f.min}
            max={f.max}
            step={f.step ?? (f.type === "integer" ? 1 : 0.1)}
            value={val === "" || val === undefined ? "" : Number(val)}
            onChange={(e) => {
              const raw = e.target.value;
              if (raw === "") setField(f.key, "");
              else setField(f.key, f.type === "integer" ? parseInt(raw, 10) : parseFloat(raw));
            }}
          />
        </div>
      );
    }

    const mergedStringOpts = mergeDynamicOptions(f, dynamicOptions?.[f.key], val);
    const useDynamicSelect =
      mergedStringOpts.hasDynamicOptions && !manualKeys[f.key];

    if (useDynamicSelect) {
      return (
        <div key={f.key}>
          <div className="field-label">
            <span>{f.label}</span>
            <div style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
              {onRefreshOptions && (
                <button
                  type="button"
                  className="btn ghost sm"
                  onClick={onRefreshOptions}
                  title="刷新 ComfyUI 已安装模型列表"
                >
                  <RefreshCw size={11} />
                </button>
              )}
              <button
                type="button"
                className="btn ghost sm"
                onClick={() => setManualKeys((prev) => ({ ...prev, [f.key]: true }))}
              >
                手填
              </button>
            </div>
          </div>
          <select
            className="select code-text"
            value={String(val ?? "").trim()}
            onChange={(e) => setField(f.key, e.target.value)}
          >
            {String(val ?? "").trim() === "" && (
              <option value="">— 请选择 —</option>
            )}
            {mergedStringOpts.options.map((opt) => (
              <option key={opt} value={opt}>
                {mergedStringOpts.isCustomValue && opt === String(val ?? "").trim()
                  ? `${opt}（未在当前列表）`
                  : opt}
              </option>
            ))}
          </select>
        </div>
      );
    }

    return (
      <div key={f.key}>
        <div className="field-label">
          <span>{f.label}</span>
          {mergedStringOpts.hasDynamicOptions && (
            <button
              type="button"
              className="btn ghost sm"
              onClick={() => setManualKeys((prev) => ({ ...prev, [f.key]: false }))}
            >
              切回列表 ({mergedStringOpts.options.length})
            </button>
          )}
        </div>
        <input
          className="input selectable code-text"
          value={String(val ?? "")}
          placeholder={f.placeholder || ""}
          onChange={(e) => setField(f.key, e.target.value)}
        />
      </div>
    );
  };

  // 画幅快捷：纯文字行，安静高亮；当前比例不在档位内时只标注不假装选中
  const renderAspectRow = (wf: FieldSpec, hf: FieldSpec) => {
    const curW = Number(values[wf.key] ?? wf.default ?? 0);
    const curH = Number(values[hf.key] ?? hf.default ?? 0);
    const active = matchAspectRatio(curW, curH);
    const current = currentRatioLabel(curW, curH);
    const align = wf.align_to || hf.align_to || 16;
    return (
      <div>
        <div className="field-label">
          <span>画幅</span>
          {current && !active ? (
            <span className="caption muted">当前 {current}</span>
          ) : null}
        </div>
        <div className="aspect-row" role="group" aria-label="画幅比例">
          {ASPECT_RATIOS.map((r) => (
            <button
              key={r.label}
              type="button"
              className={`aspect-opt${active === r.label ? " active" : ""}`}
              aria-pressed={active === r.label}
              onClick={() => {
                const out = fitAspectRatio(curW, curH, r, align, wf, hf);
                if (out) onChange({ ...values, [wf.key]: out.width, [hf.key]: out.height });
              }}
            >
              {r.label}
            </button>
          ))}
        </div>
      </div>
    );
  };

  // Group paired width/height integers cleanly into a 2-column row
  const renderFieldList = (fields: FieldSpec[]) => {
    const out: React.ReactNode[] = [];
    for (let i = 0; i < fields.length; i++) {
      const cur = fields[i];
      const next = fields[i + 1];
      if (cur.key === "width" && next?.key === "height") {
        out.push(
          <React.Fragment key={cur.key + "_" + next.key}>
            {renderAspectRow(cur, next)}
            <div className="form-grid-2">
              {renderField(cur)}
              {renderField(next)}
            </div>
          </React.Fragment>
        );
        i++;
      } else if (
        cur.type === "integer" && next?.type === "integer" && cur.key !== "seed" && next.key !== "seed"
      ) {
        out.push(
          <div key={cur.key + "_" + next.key} className="form-grid-2">
            {renderField(cur)}
            {renderField(next)}
          </div>
        );
        i++;
      } else {
        out.push(renderField(cur));
      }
    }
    return out;
  };

  return (
    <div className="form-stack">
      {renderFieldList(basicFields)}

      {advancedFields.length > 0 && (
        <div>
          <button
            type="button"
            className="advanced-toggle"
            onClick={() => setShowAdvanced((s) => !s)}
          >
            <span style={{ display: "inline-flex", alignItems: "center", gap: 6 }}>
              {showAdvanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
              高级参数（{advancedFields.length}）
            </span>
            <span className="caption muted">{showAdvanced ? "收起" : "展开"}</span>
          </button>
          {showAdvanced && (
            <div className="form-stack" style={{ marginTop: 12 }}>
              {renderFieldList(advancedFields)}
            </div>
          )}
        </div>
      )}
    </div>
  );
};
