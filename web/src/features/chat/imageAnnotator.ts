/**
 * 聊天图片预览与类微信轻量标注工具（画笔线条 / 直线 / 箭头 / 方框）。
 * 坐标系以原图自然像素（naturalWidth × naturalHeight）为准，缩放不失真，导出保留原图分辨率。
 */

export type AnnotateTool = 'pen' | 'line' | 'arrow' | 'rect';

export interface AnnotatePoint {
  x: number;
  y: number;
}

export type AnnotationShape =
  | { kind: 'pen'; color: string; width: number; points: AnnotatePoint[] }
  | { kind: 'line'; color: string; width: number; x1: number; y1: number; x2: number; y2: number }
  | { kind: 'arrow'; color: string; width: number; x1: number; y1: number; x2: number; y2: number }
  | { kind: 'rect'; color: string; width: number; x1: number; y1: number; x2: number; y2: number };

export interface AnnotateColorOption {
  id: string;
  labelKey: string;
  fallback: string;
  hex: string;
}

export const ANNOTATION_COLORS: readonly AnnotateColorOption[] = [
  { id: 'red', labelKey: 'chat.imageAnnotate.colorRed', fallback: '红色', hex: '#ff4d4f' },
  { id: 'amber', labelKey: 'chat.imageAnnotate.colorAmber', fallback: '黄色', hex: '#f5a623' },
  { id: 'cyan', labelKey: 'chat.imageAnnotate.colorCyan', fallback: '蓝色', hex: '#22d3ee' },
  { id: 'green', labelKey: 'chat.imageAnnotate.colorGreen', fallback: '绿色', hex: '#22c55e' },
  { id: 'white', labelKey: 'chat.imageAnnotate.colorWhite', fallback: '白色', hex: '#ffffff' },
] as const;

export interface AnnotateWidthOption {
  id: 'sm' | 'md' | 'lg';
  labelKey: string;
  fallback: string;
  /** 基准像素宽度（相对于 1000px 参考边长缩放）。 */
  base: number;
  dotPx: number;
}

export const ANNOTATION_WIDTHS: readonly AnnotateWidthOption[] = [
  { id: 'sm', labelKey: 'chat.imageAnnotate.widthSm', fallback: '细', base: 3, dotPx: 6 },
  { id: 'md', labelKey: 'chat.imageAnnotate.widthMd', fallback: '中', base: 6, dotPx: 9 },
  { id: 'lg', labelKey: 'chat.imageAnnotate.widthLg', fallback: '粗', base: 11, dotPx: 12 },
] as const;

const IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg', 'avif']);

export function isImageFileRef(
  file: { name?: string; mime_type?: string; mimeType?: string } | null | undefined,
): boolean {
  if (!file) return false;
  const mime = (file.mime_type || file.mimeType || '').toLowerCase();
  if (mime.startsWith('image/')) return true;
  const ext = (file.name || '').split('.').pop()?.toLowerCase() ?? '';
  return IMAGE_EXTENSIONS.has(ext);
}

/** 按原图尺寸自适应笔触粗细，避免高清截图线条过细或小图线条过粗。 */
export function scaleStrokeWidth(base: number, naturalWidth: number, naturalHeight: number): number {
  const longest = Math.max(naturalWidth || 1000, naturalHeight || 1000);
  const ratio = Math.max(0.65, Math.min(3.5, longest / 1000));
  return Math.max(2, Math.round(base * ratio * 10) / 10);
}

export function drawAnnotationShape(ctx: CanvasRenderingContext2D, shape: AnnotationShape): void {
  ctx.save();
  ctx.strokeStyle = shape.color;
  ctx.fillStyle = shape.color;
  ctx.lineWidth = shape.width;
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';

  if (shape.kind === 'pen') {
    const pts = shape.points;
    if (pts.length === 0) {
      ctx.restore();
      return;
    }
    ctx.beginPath();
    if (pts.length === 1) {
      ctx.arc(pts[0].x, pts[0].y, shape.width / 2, 0, Math.PI * 2);
      ctx.fill();
    } else {
      ctx.moveTo(pts[0].x, pts[0].y);
      for (let i = 1; i < pts.length - 1; i++) {
        const midX = (pts[i].x + pts[i + 1].x) / 2;
        const midY = (pts[i].y + pts[i + 1].y) / 2;
        ctx.quadraticCurveTo(pts[i].x, pts[i].y, midX, midY);
      }
      const last = pts[pts.length - 1];
      ctx.lineTo(last.x, last.y);
      ctx.stroke();
    }
    ctx.restore();
    return;
  }

  if (shape.kind === 'line') {
    ctx.beginPath();
    ctx.moveTo(shape.x1, shape.y1);
    ctx.lineTo(shape.x2, shape.y2);
    ctx.stroke();
    ctx.restore();
    return;
  }

  if (shape.kind === 'arrow') {
    const dx = shape.x2 - shape.x1;
    const dy = shape.y2 - shape.y1;
    const len = Math.hypot(dx, dy);
    if (len < 1) {
      ctx.restore();
      return;
    }
    const angle = Math.atan2(dy, dx);
    const headLen = Math.max(shape.width * 3.4, Math.min(34, len * 0.35));
    const headAngle = Math.PI / 6.5;

    ctx.beginPath();
    ctx.moveTo(shape.x1, shape.y1);
    ctx.lineTo(shape.x2 - Math.cos(angle) * headLen * 0.55, shape.y2 - Math.sin(angle) * headLen * 0.55);
    ctx.stroke();

    ctx.beginPath();
    ctx.moveTo(shape.x2, shape.y2);
    ctx.lineTo(shape.x2 - headLen * Math.cos(angle - headAngle), shape.y2 - headLen * Math.sin(angle - headAngle));
    ctx.lineTo(shape.x2 - headLen * Math.cos(angle + headAngle), shape.y2 - headLen * Math.sin(angle + headAngle));
    ctx.closePath();
    ctx.fill();
    ctx.restore();
    return;
  }

  if (shape.kind === 'rect') {
    const x = Math.min(shape.x1, shape.x2);
    const y = Math.min(shape.y1, shape.y2);
    const w = Math.abs(shape.x2 - shape.x1);
    const h = Math.abs(shape.y2 - shape.y1);
    if (w >= 1 || h >= 1) {
      ctx.strokeRect(x, y, w, h);
    }
  }
  ctx.restore();
}

export function renderAnnotatedCanvas(img: HTMLImageElement, shapes: readonly AnnotationShape[]): HTMLCanvasElement {
  const width = img.naturalWidth || img.width || 1;
  const height = img.naturalHeight || img.height || 1;
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (ctx) {
    ctx.drawImage(img, 0, 0, width, height);
    for (const shape of shapes) {
      drawAnnotationShape(ctx, shape);
    }
  }
  return canvas;
}

export function exportAnnotatedPngBlob(img: HTMLImageElement, shapes: readonly AnnotationShape[]): Promise<Blob> {
  const canvas = renderAnnotatedCanvas(img, shapes);
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error('Failed to export annotated image'));
    }, 'image/png');
  });
}

export function annotatedFilename(originalName: string): string {
  const clean = (originalName || 'image.png').trim() || 'image.png';
  const dot = clean.lastIndexOf('.');
  if (dot <= 0) return `${clean}.png`;
  return `${clean.slice(0, dot)}.png`;
}
