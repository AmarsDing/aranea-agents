/**
 * useKnowledgeTopology：图谱视图的状态和取数（组件不直接调接口）。
 *
 * - 取数：按库 + 目录范围拉一次分层拓扑；展开某个簇、定位某篇文档时带上 expand / include 重拉。
 * - 看图的状态：视图（分层拓扑 / 关系网）、层开关、关系开关、着色、图例隐藏、标签、选中、检索路径。
 */
import { computed, reactive, ref, shallowRef, watch, type Ref } from 'vue';
import { getCollectionTopology } from './api';
import { buildTopoModel, type TopoModel } from './layout';
import { docGroup, type TopoColorMode } from './draw';
import type { LayerName } from './projection';
import { parseNodeKey, type CollectionTopology, type NodeKey } from './types';

export type GraphMode = 'layer' | 'net';

export type TraceState = {
  query: string;
  hits: { docId: string; score: number }[];
  entityIds: number[];
  /** 实体名（id → 名字）。这些实体不一定在图上，检视面板靠它显示名字。 */
  entityNames?: Record<number, string>;
};

const PREF_KEY = 'kb-graph-prefs';

type Prefs = { color: TopoColorMode; labels: boolean; flat: boolean };

function loadPrefs(): Prefs {
  const def: Prefs = { color: 'type', labels: true, flat: false };
  try {
    const raw = localStorage.getItem(PREF_KEY);
    if (!raw) return def;
    const p = JSON.parse(raw) as Partial<Prefs>;
    return {
      color: p.color === 'health' || p.color === 'heat' ? p.color : 'type',
      labels: p.labels !== false,
      flat: p.flat === true,
    };
  } catch {
    return def;
  }
}

export function useKnowledgeTopology(input: { collectionId: Ref<string>; friendlyError?: (e: unknown) => string }) {
  const { collectionId } = input;
  const prefs = loadPrefs();

  const topo = shallowRef<CollectionTopology | null>(null);
  const model = computed<TopoModel | null>(() => (topo.value ? buildTopoModel(topo.value) : null));
  const loading = ref(false);
  const error = ref('');

  /** 目录范围（rel_path 前缀；空 = 全库）。 */
  const scope = ref('');
  const expand = ref<string[]>([]);
  const include = ref<string[]>([]);

  const mode = ref<GraphMode>('layer');
  const layers = reactive<Record<LayerName, boolean>>({ topic: true, doc: true, ent: true });
  const rel = reactive({ explicit: true, mention: true, semantic: false });
  const color = ref<TopoColorMode>(prefs.color);
  const hidden = ref<Set<string>>(new Set());
  const labels = ref(prefs.labels);
  const flat = ref(prefs.flat);
  const sel = ref<NodeKey | null>(null);
  /** 关系网的中心。 */
  const center = ref<NodeKey | null>(null);
  const hops = ref(2);
  const trace = ref<TraceState | null>(null);

  function savePrefs() {
    try {
      localStorage.setItem(PREF_KEY, JSON.stringify({ color: color.value, labels: labels.value, flat: flat.value }));
    } catch {
      /* 隐私模式下存不了就算了 */
    }
  }
  watch([color, labels, flat], savePrefs);

  let seq = 0;
  async function load(): Promise<void> {
    const id = collectionId.value;
    if (!id) {
      topo.value = null;
      return;
    }
    const mine = ++seq;
    loading.value = true;
    try {
      const res = await getCollectionTopology(id, {
        pathPrefix: scope.value || undefined,
        expand: expand.value,
        include: include.value,
      });
      if (mine !== seq) return; // 迟到的结果不覆盖新的
      topo.value = res;
      error.value = '';
      // 选中的对象不在新结果里了就取消选中。
      const m = model.value;
      if (m && sel.value && !hasKey(m, sel.value)) sel.value = null;
      if (m && center.value && !hasKey(m, center.value)) center.value = null;
    } catch (e) {
      if (mine !== seq) return;
      topo.value = null;
      error.value = input.friendlyError?.(e) || (e instanceof Error ? e.message : String(e));
    } finally {
      if (mine === seq) loading.value = false;
    }
  }

  function hasKey(m: TopoModel, key: NodeKey): boolean {
    const p = parseNodeKey(key);
    if (!p) return false;
    if (p.kind === 'd') return m.docIndex.has(p.id);
    if (p.kind === 'e') return m.entIndex.has(Number(p.id));
    return m.clusterIndex.has(p.id);
  }

  watch(
    collectionId,
    () => {
      scope.value = '';
      expand.value = [];
      include.value = [];
      sel.value = null;
      center.value = null;
      trace.value = null;
      hidden.value = new Set();
      void load();
    },
    { immediate: true },
  );

  function setScope(prefix: string) {
    const p = prefix.replace(/^\/+|\/+$/g, '');
    if (p === scope.value) return;
    scope.value = p;
    expand.value = [];
    void load();
  }

  /**
   * 进入一个目录（逐级下钻）：范围收到这个目录，后端按它的下一级子目录重新分簇。
   * 同时把「直接放在这一级的文件」那一簇展开——进到没有子目录的目录时，看到的就是它的全部文档。
   */
  function drill(key: string) {
    const p = key.replace(/^\/+|\/+$/g, '');
    if (!p || p === scope.value) return;
    scope.value = p;
    expand.value = [p];
    sel.value = null;
    void load();
  }

  /** 回到上一级目录；已经在全库就不动。 */
  function up() {
    if (!scope.value) return;
    const i = scope.value.lastIndexOf('/');
    const parent = i < 0 ? '' : scope.value.slice(0, i);
    scope.value = parent;
    expand.value = [];
    sel.value = null;
    void load();
  }

  /** 展开一个簇：把它的文档全部取回来。 */
  function expandCluster(key: string) {
    if (expand.value.includes(key)) return;
    expand.value = [...expand.value, key];
    void load();
  }

  /** 定位一个对象：文档不在当前结果里时带上它重拉一次，再选中。 */
  async function locate(key: NodeKey): Promise<void> {
    const p = parseNodeKey(key);
    if (!p) return;
    const m = model.value;
    if (p.kind === 'd' && (!m || !m.docIndex.has(p.id))) {
      if (!include.value.includes(p.id)) include.value = [...include.value.slice(-9), p.id];
      // 目标文档可能在当前目录范围之外：放宽到全库。
      scope.value = '';
      await load();
    }
    const now = model.value;
    if (now && hasKey(now, key)) {
      sel.value = key;
      if (mode.value === 'net') center.value = key;
      // 被图例隐藏的组里的文档：把那一组放出来，不然选中了也看不见。
      if (p.kind === 'd') {
        const i = now.docIndex.get(p.id);
        if (i != null) {
          const g = docGroup(color.value, now.docs[i]);
          if (hidden.value.has(g)) {
            const next = new Set(hidden.value);
            next.delete(g);
            hidden.value = next;
          }
        }
      }
    }
  }

  function setMode(m: GraphMode) {
    mode.value = m;
    if (m === 'net' && !center.value) {
      const s = sel.value;
      center.value = s && s[0] !== 'c' ? s : defaultCenter();
    }
  }

  /** 关系网默认以被引用最多的文档为中心。 */
  function defaultCenter(): NodeKey | null {
    const m = model.value;
    if (!m || !m.docs.length) return null;
    const best = m.docs.reduce((a, b) => (b.in + b.out > a.in + a.out ? b : a));
    return `d:${best.doc_id}`;
  }

  function setColor(c: TopoColorMode) {
    if (c === color.value) return;
    color.value = c;
    hidden.value = new Set(); // 图例换了一套，隐藏的组不再有意义
  }

  function toggleGroup(g: string) {
    const next = new Set(hidden.value);
    if (next.has(g)) next.delete(g);
    else next.add(g);
    hidden.value = next;
  }

  function select(key: NodeKey | null) {
    sel.value = key;
    if (mode.value === 'net' && key && key[0] !== 'c') center.value = key;
  }

  /** 回放一次检索：命中文档不在图上的带上它们重拉。 */
  async function playTrace(t: TraceState | null): Promise<void> {
    trace.value = t;
    sel.value = null;
    if (!t) return;
    mode.value = 'layer';
    const m = model.value;
    const missing = t.hits.map((h) => h.docId).filter((id) => !m || !m.docIndex.has(id));
    if (missing.length) {
      include.value = [...new Set([...include.value, ...missing])].slice(-24);
      scope.value = '';
      await load();
    }
  }

  /** 图例：当前着色下每一组有多少篇（只数已载入的）。 */
  const legend = computed<{ group: string; count: number }[]>(() => {
    const m = model.value;
    if (!m || color.value === 'heat') return [];
    const counts = new Map<string, number>();
    for (const d of m.docs) {
      const g = docGroup(color.value, d);
      counts.set(g, (counts.get(g) ?? 0) + 1);
    }
    if (color.value === 'health') {
      return ['ok', 'nolink', 'big', 'error'].map((g) => ({ group: g, count: counts.get(g) ?? 0 }));
    }
    return [...counts.entries()]
      .map(([group, count]) => ({ group, count }))
      .sort((a, b) => b.count - a.count || a.group.localeCompare(b.group));
  });

  return {
    topo,
    model,
    loading,
    error,
    load,
    scope,
    setScope,
    drill,
    up,
    expand,
    expandCluster,
    locate,
    mode,
    setMode,
    layers,
    rel,
    color,
    setColor,
    hidden,
    toggleGroup,
    legend,
    labels,
    flat,
    sel,
    select,
    center,
    hops,
    trace,
    playTrace,
  };
}

export type KnowledgeTopologyContext = ReturnType<typeof useKnowledgeTopology>;
