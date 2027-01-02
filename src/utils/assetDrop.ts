const ASSET_EXT_RE = /\.(safetensors|gguf|sft|pth|pt|json)$/i;
const IMAGE_EXT_RE = /\.(png|jpg|jpeg|webp)$/i;
const VIDEO_EXT_RE = /\.(mp4|webm|mov|mkv)$/i;
const AUDIO_EXT_RE = /\.(wav|mp3|flac|ogg|m4a)$/i;

export interface PartitionedDrops {
  assets: string[];
  folders: string[];
  images: string[];
  videos: string[];
  audios: string[];
}

/**
 * Splits native OS file drop paths into importable AI assets (models/LoRAs/workflows),
 * extensionless folders (expanded on the Go side), and direct Studio media inputs.
 */
export function partitionDroppedPaths(paths: string[]): PartitionedDrops {
  const out: PartitionedDrops = {
    assets: [],
    folders: [],
    images: [],
    videos: [],
    audios: [],
  };
  for (const raw of paths || []) {
    const p = String(raw || "").trim();
    if (!p) continue;
    const base = p.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || "";
    if (ASSET_EXT_RE.test(p)) out.assets.push(p);
    else if (IMAGE_EXT_RE.test(p)) out.images.push(p);
    else if (VIDEO_EXT_RE.test(p)) out.videos.push(p);
    else if (AUDIO_EXT_RE.test(p)) out.audios.push(p);
    else if (base && !/\.[a-z0-9]{1,12}$/i.test(base)) out.folders.push(p);
  }
  return out;
}

export function formatFileSize(sizeMB: number): string {
  if (!Number.isFinite(sizeMB) || sizeMB <= 0) return "< 0.1 MB";
  if (sizeMB >= 1024) return `${(sizeMB / 1024).toFixed(2)} GB`;
  return `${sizeMB.toFixed(1)} MB`;
}

export function kindLabel(kind: string, adapterFormat?: string): string {
  switch (kind) {
    case "checkpoint":
      return "完整底模";
    case "diffusion":
      return "扩散模型 (UNet / DiT)";
    case "lora":
      return adapterFormat ? `LoRA (${adapterFormat})` : "LoRA";
    case "vae":
      return "VAE 解码器";
    case "text_encoder":
      return "文本编码器";
    case "upscale":
      return "高清放大模型";
    case "workflow":
      return "ComfyUI 工作流";
    default:
      return "未识别文件";
  }
}

export function statusLabel(status: string): { text: string; tone: "ok" | "warn" | "danger" } {
  switch (status) {
    case "ready":
      return { text: "可直接导入", tone: "ok" };
    case "needs_deps":
      return { text: "缺少配套组件", tone: "warn" };
    default:
      return { text: "建议交给 AI 处理", tone: "warn" };
  }
}
