import { describe, expect, it, vi } from 'vitest';
import {
  annotatedFilename,
  drawAnnotationShape,
  isImageFileRef,
  scaleStrokeWidth,
  type AnnotationShape,
} from '../imageAnnotator';

describe('imageAnnotator helpers', () => {
  it('detects image attachments by MIME type or extension', () => {
    expect(isImageFileRef({ name: 'image.png', mime_type: 'image/png' })).toBe(true);
    expect(isImageFileRef({ name: 'photo.WEBP' })).toBe(true);
    expect(isImageFileRef({ name: 'blob', mimeType: 'image/jpeg' })).toBe(true);
    expect(isImageFileRef({ name: 'report.pdf', mime_type: 'application/pdf' })).toBe(false);
    expect(isImageFileRef({ name: 'notes.md', mime_type: 'text/markdown' })).toBe(false);
  });

  it('scales stroke width proportionally to native image resolution', () => {
    expect(scaleStrokeWidth(6, 1000, 800)).toBe(6);
    expect(scaleStrokeWidth(6, 2000, 1200)).toBe(12);
    expect(scaleStrokeWidth(3, 400, 300)).toBeGreaterThanOrEqual(2);
  });

  it('normalizes annotated export filenames to .png', () => {
    expect(annotatedFilename('screenshot.jpg')).toBe('screenshot.png');
    expect(annotatedFilename('image')).toBe('image.png');
    expect(annotatedFilename('')).toBe('image.png');
  });

  it('draws pen, line, arrow, and rect shapes onto a 2D canvas context', () => {
    const ctx = {
      save: vi.fn(),
      restore: vi.fn(),
      beginPath: vi.fn(),
      moveTo: vi.fn(),
      lineTo: vi.fn(),
      quadraticCurveTo: vi.fn(),
      arc: vi.fn(),
      closePath: vi.fn(),
      stroke: vi.fn(),
      fill: vi.fn(),
      strokeRect: vi.fn(),
      strokeStyle: '',
      fillStyle: '',
      lineWidth: 1,
      lineCap: 'butt',
      lineJoin: 'miter',
    } as unknown as CanvasRenderingContext2D;

    const shapes: AnnotationShape[] = [
      {
        kind: 'pen',
        color: '#ff4d4f',
        width: 4,
        points: [
          { x: 10, y: 10 },
          { x: 20, y: 25 },
          { x: 40, y: 30 },
        ],
      },
      { kind: 'line', color: '#22d3ee', width: 5, x1: 0, y1: 0, x2: 100, y2: 50 },
      { kind: 'arrow', color: '#f5a623', width: 6, x1: 10, y1: 10, x2: 90, y2: 80 },
      { kind: 'rect', color: '#22c55e', width: 4, x1: 15, y1: 20, x2: 120, y2: 95 },
    ];

    for (const shape of shapes) {
      drawAnnotationShape(ctx, shape);
    }

    expect(ctx.stroke).toHaveBeenCalledTimes(3); // pen, line, arrow shaft
    expect(ctx.fill).toHaveBeenCalledTimes(1); // arrow head
    expect(ctx.strokeRect).toHaveBeenCalledWith(15, 20, 105, 75);
  });
});
