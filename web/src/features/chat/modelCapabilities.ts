import type { ChatAttachment } from '../../components/chat/types';

export type ChatModelDescriptor = {
  provider?: string;
  model?: string;
  metadata_json?: string;
  config_json?: string;
  capabilities?: {
    text?: boolean;
    vision?: boolean;
    image?: boolean;
    text_only?: boolean;
    file?: boolean;
    thinking?: boolean;
  };
};

export type ThinkingEffortOption = {
  label: string;
  value: string;
};

function parseJsonRecord(raw?: string): Record<string, unknown> {
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

/**
 * 判断模型是否支持思考强度配置（严格依据拉取的模型能力/元数据信息，不做无据猜测）。
 */
export function modelSupportsThinking(model: ChatModelDescriptor): boolean {
  if (model.capabilities?.thinking === true) return true;
  const meta = parseJsonRecord(model.metadata_json);
  const cfg = parseJsonRecord(model.config_json);
  if (meta.supports_thinking === true || cfg.supports_thinking === true) return true;
  if (meta.thinking === true || cfg.thinking === true) return true;
  const metaCaps = meta.capabilities;
  if (metaCaps && typeof metaCaps === 'object' && (metaCaps as Record<string, unknown>).thinking === true) {
    return true;
  }
  const efforts = meta.reasoning_efforts ?? meta.thinking_efforts ?? cfg.reasoning_efforts ?? cfg.thinking_efforts;
  if (Array.isArray(efforts) && efforts.length > 0) return true;
  return false;
}

const EFFORT_LABELS: Record<string, string> = {
  '': '自动',
  off: '关闭',
  low: '低',
  medium: '中',
  high: '高',
  max: '极深',
};

/**
 * 返回模型可选的思考强度档位：若拉取的元数据显式声明档位数组则按其呈现，
 * 否则按供应商支持的合法档位返回（与后端 biz.validReasoningEfforts 对齐）。
 */
export function thinkingEffortOptionsForModel(model: ChatModelDescriptor): ThinkingEffortOption[] {
  if (!modelSupportsThinking(model)) return [];
  const meta = parseJsonRecord(model.metadata_json);
  const cfg = parseJsonRecord(model.config_json);
  const rawEfforts = meta.reasoning_efforts ?? meta.thinking_efforts ?? cfg.reasoning_efforts ?? cfg.thinking_efforts;
  if (Array.isArray(rawEfforts) && rawEfforts.length > 0) {
    const allowed = rawEfforts
      .map((item) =>
        String(item ?? '')
          .trim()
          .toLowerCase(),
      )
      .filter((v) => v === 'off' || v === 'low' || v === 'medium' || v === 'high' || v === 'max');
    if (allowed.length > 0) {
      const unique = ['', ...new Set(allowed)];
      return unique.map((v) => ({ value: v, label: EFFORT_LABELS[v] ?? v }));
    }
  }
  const provider = (model.provider ?? '').trim().toLowerCase();
  const values = provider.includes('deepseek') ? ['', 'off', 'high', 'max'] : ['', 'off', 'low', 'medium', 'high'];
  return values.map((v) => ({ value: v, label: EFFORT_LABELS[v] ?? v }));
}

export function isLikelyImageAttachmentName(name: string): boolean {
  return /\.(png|jpe?g|gif|webp|bmp|svg|heic|heif)$/i.test(name || '');
}

export function modelSupportsImageInput(model: ChatModelDescriptor): boolean {
  if (model.capabilities && Object.keys(model.capabilities).length > 0) {
    return (
      (model.capabilities.vision === true || model.capabilities.image === true) && model.capabilities.text_only !== true
    );
  }
  const key = `${model.provider ?? ''} ${model.model ?? ''}`.toLowerCase();
  if (key.includes('deepseek')) {
    return false;
  }
  return true;
}

export function modelSupportsFileInput(model: ChatModelDescriptor): boolean {
  const caps = model.capabilities;
  if (caps && Object.keys(caps).length > 0) {
    // 平台对所有对话文本模型均支持通过产物上传 + 文档解析/工具读取方式处理文件附件；
    // capabilities.file 仅反映模型是否原生接受多模态 file part（数据库默认值为 false），
    // text_only 仅表示不支持图片（由 modelSupportsImageInput 单独限制），不应禁用文档上传。
    // 仅纯非文本且无文件/视觉能力的专用模型（如纯向量/纯音频模型）才禁用文件上传。
    if (caps.text === false && caps.file !== true && caps.vision !== true && caps.image !== true) {
      return false;
    }
  }
  return true;
}

/** Non-image file extensions for models that support files but not vision. */
const NON_IMAGE_EXTENSIONS =
  '.pdf,.txt,.doc,.docx,.csv,.xlsx,.md,.json,.xml,.html,.py,.js,.ts,.go,.java,.c,.cpp,.h,.rs,.rb,.php,.sh,.yaml,.yml,.toml,.ini,.cfg,.log,.sql,.r,.tex';

/**
 * Returns the `accept` attribute value for the file input element.
 * - Empty string → accept all types (model supports both files and images)
 * - Extension list → accept only non-image files (model supports files but not images)
 * - Empty string + button disabled → no files accepted (model does not support files)
 */
export function fileAcceptForModel(model: ChatModelDescriptor): string {
  if (!modelSupportsFileInput(model)) return '';
  if (!modelSupportsImageInput(model)) return NON_IMAGE_EXTENSIONS;
  return '';
}

export type AttachmentBlockReason = '' | 'ATTACHMENT_UNSUPPORTED' | 'IMAGE_UNSUPPORTED';

/**
 * Unified check: should the current attachments be blocked for this model?
 * Returns the reason string (empty = not blocked).
 */
export function shouldBlockAttachmentsForModel(
  model: ChatModelDescriptor,
  attachments: ChatAttachment[],
): AttachmentBlockReason {
  if (!modelSupportsFileInput(model) && attachments.length > 0) {
    return 'ATTACHMENT_UNSUPPORTED';
  }
  if (!modelSupportsImageInput(model) && attachments.some(isImageAttachment)) {
    return 'IMAGE_UNSUPPORTED';
  }
  return '';
}

/** @deprecated Use shouldBlockAttachmentsForModel instead. */
export function shouldBlockImageAttachmentsForModel(
  model: ChatModelDescriptor,
  attachments: ChatAttachment[],
): boolean {
  return shouldBlockAttachmentsForModel(model, attachments) === 'IMAGE_UNSUPPORTED';
}

function isImageAttachment(item: ChatAttachment): boolean {
  return item.mime_type?.toLowerCase().startsWith('image/') || isLikelyImageAttachmentName(item.name);
}

/** Check if a clipboard file (by type/name) is acceptable for the model. */
export function isClipboardFileAcceptableForModel(
  model: ChatModelDescriptor,
  file: { type?: string; name?: string },
): boolean {
  if (!modelSupportsFileInput(model)) return false;
  const isImage = file.type?.toLowerCase().startsWith('image/') || isLikelyImageAttachmentName(file.name ?? '');
  if (isImage && !modelSupportsImageInput(model)) return false;
  return true;
}
