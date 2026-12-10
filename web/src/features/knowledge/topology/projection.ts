/**
 * 分层拓扑的相机和投影（纯函数）。
 *
 * 世界坐标：x、z 在平面内，y 向上。三层各占一个平面，高度只表示层级。
 * 相机绕场景中心转：yaw 是水平转角，pitch 是俯角；flat 从 0 到 1 把视角推到正上方并去掉透视，
 * 三层叠成一张平面地图（俯视）。
 */
import type { TopoModel } from './layout';

export type TopoCamera = {
  yaw: number;
  pitch: number;
  /** 0 = 立体，1 = 俯视。 */
  flat: number;
  zoom: number;
  panX: number;
  panY: number;
};

export type LayerName = 'topic' | 'doc' | 'ent';

/** 层的上下次序：主题在上，实体在下。 */
export const LAYER_LEVEL: Record<LayerName, number> = { topic: 1, doc: 0, ent: -1 };

/** 相邻两层的垂直间距上限（世界单位）：全库视图用它。 */
export const LAYER_GAP = 390;
/** 层间距下限：范围很小（下钻到只有几个簇）时也不让三层贴在一起。 */
export const LAYER_GAP_MIN = 170;

/**
 * 按平面大小定层间距。间距固定的话，下钻到小目录时三张小平面摞得又高又窄，
 * 适应视图只能按高度缩，平面在画布上只剩一小块。
 */
export function layerGapFor(pw: number, pd: number): number {
  return Math.round(Math.max(LAYER_GAP_MIN, Math.min(LAYER_GAP, Math.max(pw, pd) * 0.46)));
}

export const PITCH_MIN = 0.24;
export const PITCH_MAX = 1.25;
export const ZOOM_MIN = 0.3;
export const ZOOM_MAX = 5;

const FOCAL = 2600;

export function defaultCamera(): TopoCamera {
  return { yaw: -0.4, pitch: 0.5, flat: 0, zoom: 1, panX: 0, panY: 0 };
}

export const layerY = (level: number, gap: number = LAYER_GAP): number => level * gap;

export type Projected = { x: number; y: number; s: number };

/**
 * 一帧里用的投影器：相机的三角函数只算一次，几千个点共用。
 * 热循环用 into（结果写进数组，不产生对象）；零散的点用 point。
 */
export type Projector = {
  /** 把一个点投到屏幕，结果写进 out[o]、out[o+1]、out[o+2]（屏幕 x、屏幕 y、缩放）。 */
  into(out: Float32Array, o: number, x: number, y: number, z: number): void;
  point(x: number, y: number, z: number): Projected;
};

export function makeProjector(cam: TopoCamera, vw: number, vh: number): Projector {
  const f = cam.flat;
  const yaw = cam.yaw * (1 - f);
  const pitch = cam.pitch + (Math.PI / 2 - cam.pitch) * f;
  const cy = Math.cos(yaw);
  const sy = Math.sin(yaw);
  const cp = Math.cos(pitch);
  const sp = Math.sin(pitch);
  // 俯视时去掉透视，否则高处的层更大，三层对不齐。
  const persp = 1 - f;
  const zoom = cam.zoom;
  const ox = vw / 2 + cam.panX;
  const oy = vh / 2 + cam.panY;
  return {
    into(out, o, x, y, z) {
      const x1 = x * cy - z * sy;
      const z1 = x * sy + z * cy;
      const s = (FOCAL / (FOCAL - (y * sp + z1 * cp) * persp)) * zoom;
      out[o] = ox + x1 * s;
      out[o + 1] = oy - (y * cp - z1 * sp) * s;
      out[o + 2] = s;
    },
    point(x, y, z) {
      const x1 = x * cy - z * sy;
      const z1 = x * sy + z * cy;
      const s = (FOCAL / (FOCAL - (y * sp + z1 * cp) * persp)) * zoom;
      return { x: ox + x1 * s, y: oy - (y * cp - z1 * sp) * s, s };
    },
  };
}

export function project(cam: TopoCamera, vw: number, vh: number, x: number, y: number, z: number): Projected {
  return makeProjector(cam, vw, vh).point(x, y, z);
}

/** 平面在屏幕上被压扁的比例（圆在平面上画成椭圆时的短轴 / 长轴）。 */
export function planeSquash(cam: TopoCamera): number {
  return Math.sin(cam.pitch + (Math.PI / 2 - cam.pitch) * cam.flat);
}

export type Insets = { top: number; bottom: number; side: number };

/** 让可见的层正好落进画布（避开上方工具条和下方对话框），返回新的相机。 */
export function fitCamera(
  model: Pick<TopoModel, 'pw' | 'pd'> & { gap?: number },
  cam: TopoCamera,
  vw: number,
  vh: number,
  layers: Record<LayerName, boolean>,
  insets: Insets,
): TopoCamera {
  const base: TopoCamera = { ...cam, zoom: 1, panX: 0, panY: 0 };
  if (vw <= 0 || vh <= 0) return base;
  const pts: Projected[] = [];
  (Object.keys(LAYER_LEVEL) as LayerName[]).forEach((name) => {
    if (!layers[name]) return;
    const y = layerY(LAYER_LEVEL[name], model.gap);
    for (const [a, b] of [
      [-1, -1],
      [1, -1],
      [1, 1],
      [-1, 1],
    ]) {
      pts.push(project(base, vw, vh, (a * model.pw) / 2, y, (b * model.pd) / 2));
    }
  });
  if (!pts.length) return base;
  const x0 = Math.min(...pts.map((p) => p.x));
  const x1 = Math.max(...pts.map((p) => p.x));
  const y0 = Math.min(...pts.map((p) => p.y));
  const y1 = Math.max(...pts.map((p) => p.y));
  const availW = Math.max(40, vw - insets.side * 2);
  const availH = Math.max(40, vh - insets.top - insets.bottom - 24);
  const zoom = Math.max(
    ZOOM_MIN,
    Math.min(ZOOM_MAX, Math.min(availW / Math.max(1, x1 - x0), availH / Math.max(1, y1 - y0))),
  );
  return {
    ...base,
    zoom,
    panX: -((x0 + x1) / 2 - vw / 2) * zoom,
    panY: -((y0 + y1) / 2 - vh / 2) * zoom + (insets.top - insets.bottom) / 2 + 6,
  };
}

/** 以屏幕上一点为中心缩放（滚轮）。 */
export function zoomAt(cam: TopoCamera, vw: number, vh: number, sx: number, sy: number, factor: number): TopoCamera {
  const zoom = Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, cam.zoom * factor));
  const f = zoom / cam.zoom;
  const mx = sx - vw / 2;
  const my = sy - vh / 2;
  return { ...cam, zoom, panX: mx - (mx - cam.panX) * f, panY: my - (my - cam.panY) * f };
}

export function clampPitch(p: number): number {
  return Math.max(PITCH_MIN, Math.min(PITCH_MAX, p));
}
