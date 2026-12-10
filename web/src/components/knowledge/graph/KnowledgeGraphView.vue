<template>
  <div class="kbv-graph" :class="{ 'kbv-graph--full': fullscreen, 'kbv-graph--ctl-open': ctlOpen }">
    <!-- 左：看图的控件 -->
    <aside class="kbv-panel kbv-graph__ctl" :aria-label="t('kbView.graph.controls')">
      <div class="kbv-panel__scroll">
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.graph.view') }}</h4>
          <div class="kbv-seg kbv-seg--fill" role="tablist">
            <button
              v-for="m in MODES"
              :key="m.key"
              type="button"
              role="tab"
              :aria-selected="g.mode.value === m.key"
              :class="{ 'kbv-seg__on': g.mode.value === m.key }"
              @click="g.setMode(m.key)"
            >
              <q-icon :name="m.icon" size="14px" />{{ t(`kbView.graph.mode.${m.key}`) }}
            </button>
          </div>
        </section>

        <section class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.graph.scope') }}</h4>
          <q-btn-dropdown
            flat
            dense
            no-caps
            class="kbv-pick"
            icon="folder_open"
            :label="g.scope.value || t('kbView.graph.scopeAll')"
          >
            <q-list dense class="kbv-menu">
              <q-item v-close-popup clickable :active="!g.scope.value" @click="g.setScope('')">
                <q-item-section>{{ t('kbView.graph.scopeAll') }}</q-item-section>
              </q-item>
              <q-item
                v-for="p in projectOptions"
                :key="p.name"
                v-close-popup
                clickable
                :active="g.scope.value === p.name"
                @click="g.setScope(p.name)"
              >
                <q-item-section>{{ p.name }}</q-item-section>
                <q-item-section side
                  ><span class="kbv-num">{{ p.count }}</span></q-item-section
                >
              </q-item>
            </q-list>
          </q-btn-dropdown>
        </section>

        <section v-if="g.mode.value === 'layer'" class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.graph.layers') }}<AppHintTip :text="t('kbView.graph.layersTip')" /></h4>
          <div v-for="l in layerRows" :key="l.key" class="kbv-row">
            <q-toggle
              dense
              size="sm"
              :model-value="g.layers[l.key]"
              :disable="l.key === 'ent' && degraded"
              @update:model-value="(v: boolean) => (g.layers[l.key] = v)"
            >
              <span class="kbv-row__label">
                <span v-if="l.key === 'ent'" class="kbv-dia" />
                <span v-else class="kbv-dot" :class="`kbv-dot--${l.key}`" />
                {{ t(`kbView.graph.layer.${l.key}`) }}
              </span>
            </q-toggle>
            <span class="kbv-num kbv-row__n">{{ l.count }}</span>
          </div>
        </section>

        <section class="kbv-sec">
          <h4 class="kbv-sec__t">
            {{ t('kbView.graph.relations') }}<AppHintTip :text="t('kbView.graph.relationsTip')" />
          </h4>
          <div v-for="r in relRows" :key="r.key" class="kbv-row">
            <q-toggle
              dense
              size="sm"
              :model-value="g.rel[r.key]"
              :disable="r.key === 'mention' && degraded"
              :label="t(`kbView.graph.rel.${r.key}`)"
              @update:model-value="(v: boolean) => (g.rel[r.key] = v)"
            />
            <span class="kbv-num kbv-row__n">{{ r.count }}</span>
          </div>
        </section>

        <section class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.graph.color') }}</h4>
          <div class="kbv-seg kbv-seg--fill" role="tablist">
            <button
              v-for="c in COLORS"
              :key="c"
              type="button"
              role="tab"
              :aria-selected="g.color.value === c"
              :class="{ 'kbv-seg__on': g.color.value === c }"
              @click="g.setColor(c)"
            >
              {{ t(`kbView.graph.colorMode.${c}`) }}
            </button>
          </div>
          <div class="kbv-legend">
            <template v-if="g.color.value === 'heat'">
              <div class="kbv-grad" />
              <div class="kbv-legend__ends">
                <span>{{ t('kbView.graph.heatLow') }}</span
                ><span>{{ t('kbView.graph.heatHigh') }}</span>
              </div>
            </template>
            <button
              v-for="item in g.legend.value"
              v-else
              :key="item.group"
              type="button"
              class="kbv-legend__row"
              :class="{ 'kbv-legend__row--off': g.hidden.value.has(item.group) }"
              :aria-pressed="!g.hidden.value.has(item.group)"
              @click="g.toggleGroup(item.group)"
            >
              <span v-if="g.color.value === 'health' && item.group === 'nolink'" class="kbv-ring" />
              <span v-else class="kbv-dot" :style="{ background: legendColor(item.group) }" />
              <span class="ellipsis">{{ legendLabel(item.group) }}</span>
              <span class="kbv-num kbv-row__n">{{ item.count }}</span>
            </button>
          </div>
        </section>

        <section class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.graph.display') }}</h4>
          <div class="kbv-row">
            <q-toggle v-model="g.labels.value" dense size="sm" :label="t('kbView.graph.labels')" />
          </div>
        </section>
      </div>
    </aside>

    <!-- 中：画布 -->
    <div ref="stageEl" class="kbv-panel kbv-graph__stage">
      <TopologyCanvas
        ref="canvasRef"
        :model="g.model.value"
        :mode="g.mode.value"
        :layers="g.layers"
        :rel="g.rel"
        :color="g.color.value"
        :hidden="g.hidden.value"
        :labels="g.labels.value"
        :flat="g.flat.value"
        :sel="g.sel.value"
        :center="g.center.value"
        :hops="g.hops.value"
        :trace="g.trace.value"
        :titles="titles"
        :label="t('kbView.graph.canvasAria')"
        @select="g.select"
        @open="onOpen"
        @drill="g.drill"
        @hover="onHover"
        @context="onContext"
        @truncated="(n: number) => (netTruncated = n)"
      />

      <!-- 悬停卡片：不用点就能扫一眼这个对象的关键数字。只跟鼠标，不拦点击；键盘用户看右侧检视。 -->
      <div v-if="card" class="kbv-graph__card" :style="card.style" aria-hidden="true">
        <div class="kbv-graph__card-t">
          <span v-if="card.kind === 'e'" class="kbv-dia" />
          <span class="ellipsis">{{ card.title }}</span>
        </div>
        <div v-if="card.sub" class="kbv-graph__card-s kbv-num ellipsis">{{ card.sub }}</div>
        <div v-if="card.chips.length" class="kbv-chips">
          <span v-for="c in card.chips" :key="c.label" class="kbv-chip kbv-chip--static">
            <span v-if="c.color" class="kbv-dot" :style="{ background: c.color }" />{{ c.label }}
          </span>
        </div>
        <div class="kbv-graph__card-m">
          <span v-for="m in card.metrics" :key="m.k"
            ><b class="kbv-num">{{ m.v }}</b
            >{{ m.k }}</span
          >
        </div>
        <div class="kbv-graph__card-h">{{ card.hint }}</div>
      </div>

      <!-- 目录位置：下钻以后在这里一级一级往回走 -->
      <nav
        v-if="g.scope.value && g.mode.value === 'layer'"
        class="kbv-graph__crumbs"
        :aria-label="t('kbView.graph.crumbAria')"
      >
        <q-btn
          flat
          dense
          round
          size="xs"
          icon="arrow_upward"
          :aria-label="t('kbView.graph.upLevel')"
          data-test="graph-up"
          @click="g.up()"
        >
          <q-tooltip>{{ t('kbView.graph.upLevel') }}</q-tooltip>
        </q-btn>
        <button type="button" class="kbv-graph__crumb" @click="g.setScope('')">
          {{ t('kbView.graph.scopeAll') }}
        </button>
        <template v-for="(c, i) in crumbs" :key="c.prefix">
          <q-icon name="chevron_right" size="14px" class="kbv-graph__crumb-sep" />
          <b v-if="i === crumbs.length - 1" class="kbv-graph__crumb-cur ellipsis">{{ c.name }}</b>
          <button v-else type="button" class="kbv-graph__crumb ellipsis" @click="g.drill(c.prefix)">
            {{ c.name }}
          </button>
        </template>
      </nav>

      <div class="kbv-graph__find">
        <q-input
          v-model="findQ"
          dense
          outlined
          clearable
          :placeholder="t('kbView.graph.find')"
          :aria-label="t('kbView.graph.find')"
          @keyup.esc="findQ = ''"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>
        <div v-if="findQ && findQ.trim()" class="kbv-graph__find-res" role="listbox">
          <button
            v-for="r in findResults"
            :key="r.key"
            type="button"
            class="kbv-li"
            role="option"
            @click="onFindPick(r.key)"
          >
            <span v-if="r.key[0] === 'e'" class="kbv-dia" />
            <q-icon v-else name="description" size="14px" />
            <span class="kbv-li__name ellipsis">{{ r.label }}</span>
            <span v-if="r.hint" class="kbv-li__dir ellipsis">{{ r.hint }}</span>
          </button>
          <div v-if="!findResults.length" class="kbv-note">{{ t('kbView.graph.findEmpty') }}</div>
        </div>
      </div>

      <div v-if="g.trace.value" class="kbv-graph__trace" role="status">
        <q-icon name="route" size="16px" />
        <span class="ellipsis">{{ t('kbView.graph.traceChip', { q: g.trace.value.query }) }}</span>
        <q-btn
          flat
          dense
          round
          size="xs"
          icon="close"
          :aria-label="t('kbView.graph.traceClose')"
          @click="g.playTrace(null)"
        />
      </div>

      <div class="kbv-graph__tools" role="toolbar" :aria-label="t('kbView.graph.tools')">
        <!-- 窄屏：左栏的看图选项收起来了，从这里打开 -->
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="tune"
          class="kbv-narrow-only"
          :class="{ 'kbv-on': ctlOpen }"
          :aria-label="t('kbView.graph.controls')"
          :aria-expanded="ctlOpen"
          data-test="graph-ctl-toggle"
          @click="ctlOpen = !ctlOpen"
        >
          <q-tooltip>{{ t('kbView.graph.controls') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="fit_screen"
          :aria-label="t('kbView.graph.fit')"
          @click="canvasRef?.fit()"
        >
          <q-tooltip>{{ t('kbView.graph.fit') }}</q-tooltip>
        </q-btn>
        <q-btn
          v-if="g.mode.value === 'layer'"
          flat
          dense
          round
          size="sm"
          icon="layers"
          :class="{ 'kbv-on': g.flat.value }"
          :aria-label="t('kbView.graph.flat')"
          :aria-pressed="g.flat.value"
          @click="g.flat.value = !g.flat.value"
        >
          <q-tooltip>{{ t('kbView.graph.flatTip') }}</q-tooltip>
        </q-btn>
        <q-btn
          v-else
          flat
          dense
          round
          size="sm"
          :aria-label="t('kbView.graph.hops')"
          @click="g.hops.value = g.hops.value === 1 ? 2 : 1"
        >
          <span class="kbv-num">{{ g.hops.value }}</span>
          <q-tooltip>{{ t('kbView.graph.hopsTip') }}</q-tooltip>
        </q-btn>
        <q-btn flat dense round size="sm" icon="route" :aria-label="t('kbView.graph.trace')" @click="$emit('go-hit')">
          <q-tooltip>{{ t('kbView.graph.traceTip') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          size="sm"
          class="kbv-wide-only"
          :icon="fullscreen ? 'fullscreen_exit' : 'fullscreen'"
          :aria-label="t('kbView.graph.fullscreen')"
          @click="toggleFullscreen"
        >
          <q-tooltip>{{ t('kbView.graph.fullscreen') }}</q-tooltip>
        </q-btn>
        <AppHintTip :text="t('kbView.graph.help')" :label="t('kbView.graph.helpLabel')" />
      </div>

      <div v-if="g.loading.value && !g.model.value" class="kbv-graph__state" aria-live="polite">
        <q-spinner-dots size="28px" />
        <span>{{ t('kbView.graph.loading') }}</span>
      </div>
      <div v-else-if="g.error.value" class="kbv-graph__state kbv-graph__state--err" role="alert">
        <q-icon name="cloud_off" size="20px" />
        <span>{{ g.error.value }}</span>
        <q-btn flat dense no-caps icon="refresh" :label="t('kbView.common.retry')" @click="g.load()" />
      </div>
      <div v-else-if="g.model.value && !g.model.value.docs.length" class="kbv-graph__state">
        <q-icon name="hub" size="20px" />
        <span>{{ t('kbView.graph.empty') }}</span>
      </div>
      <q-linear-progress v-if="g.loading.value && g.model.value" indeterminate class="kbv-graph__busy" />
      <div v-if="g.mode.value === 'net' && netTruncated > 0" class="kbv-graph__foot">
        {{ t('kbView.graph.netTruncated', { n: netTruncated }) }}
      </div>
      <div v-else-if="degraded" class="kbv-graph__foot">{{ t('kbView.graph.degradedShort') }}</div>
    </div>

    <!-- 右：检视 -->
    <aside class="kbv-panel kbv-graph__insp" :aria-label="t('kbView.graph.inspector')">
      <div class="kbv-panel__scroll">
        <GraphInspector
          :model="g.model.value"
          :totals="g.topo.value?.totals ?? null"
          :sel="g.sel.value"
          :trace="g.trace.value"
          :scope="g.scope.value"
          :color="g.color.value"
          :degraded="degraded"
          @select="onInspectorSelect"
          @drill="g.drill"
          @open="onOpen"
          @expand-net="onExpandNet"
          @expand-cluster="g.expandCluster"
          @open-dir="(p: string) => $emit('open-dir', p)"
          @go-gov="(s: string) => $emit('go-gov', s)"
          @go-hit="$emit('go-hit')"
          @ask="$emit('ask')"
        />
      </div>
    </aside>

    <AppContextMenu
      :visible="ctx.visible"
      :x="ctx.x"
      :y="ctx.y"
      :items="ctxItems"
      :title="ctx.title"
      @close="ctx.visible = false"
      @select="onCtxSelect"
    />
  </div>
</template>

<script setup lang="ts">
// 图谱视图（2026-12-08 界面重设计）：左控件、中画布、右检视。
// 状态和取数在 useKnowledgeTopology；本组件只做装配。
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppContextMenu, { type AppContextMenuItem } from '../../common/AppContextMenu.vue';
import AppHintTip from '../../common/AppHintTip.vue';
import TopologyCanvas from './TopologyCanvas.vue';
import GraphInspector from './GraphInspector.vue';
import {
  useKnowledgeTopology,
  type GraphMode,
  type TraceState,
} from '../../../features/knowledge/topology/useKnowledgeTopology';
import { nodeLabel, typeSlot, type TopoColorMode } from '../../../features/knowledge/topology/draw';
import { TYPE_SLOT_TOKENS } from '../../../features/knowledge/topology/palette';
import type { LayerName } from '../../../features/knowledge/topology/projection';
import { nodeRef } from '../../../features/knowledge/topology/layout';
import {
  clusterProject,
  parseNodeKey,
  scopeCrumbs,
  type DocHealth,
  type NodeKey,
} from '../../../features/knowledge/topology/types';
import { docTypeLabelKey, entityTypeLabelKey, statusLabelKey } from '../../../features/knowledge/kbViewUi';
import type { KnowledgeDocument } from '../../../features/knowledge/types';

const props = defineProps<{
  collectionId: string;
  /** 当前库的文档列表：搜索定位用（图上只载入了一部分文档）。 */
  documents: KnowledgeDocument[];
  friendlyError?: (e: unknown) => string;
}>();

const emit = defineEmits<{
  'open-doc': [payload: { docId: string; relPath: string }];
  'open-dir': [prefix: string];
  'go-gov': [section: string];
  'go-hit': [];
  ask: [];
  reembed: [docId: string];
}>();

const { t, te } = useI18n();

const MODES: { key: GraphMode; icon: string }[] = [
  { key: 'layer', icon: 'layers' },
  { key: 'net', icon: 'hub' },
];
const COLORS: TopoColorMode[] = ['type', 'health', 'heat'];

const g = useKnowledgeTopology({ collectionId: toRef(props, 'collectionId'), friendlyError: props.friendlyError });
const canvasRef = ref<{ fit: () => void; focus: (key: NodeKey) => void } | null>(null);
const stageEl = ref<HTMLElement | null>(null);
const netTruncated = ref(0);

const degraded = computed(() => !!g.topo.value?.degraded);
const num = (n: number | undefined | null) => (n == null || n < 0 ? '—' : n.toLocaleString('en-US'));

const titles = computed(() => {
  const m = g.model.value;
  const tt = g.topo.value?.totals;
  return {
    topic: t('kbView.graph.planeTopic', { n: m?.clusters.length ?? 0 }),
    doc: t('kbView.graph.planeDoc', { a: m?.docs.length ?? 0, b: num(tt?.docs) }),
    ent: t('kbView.graph.planeEnt', { a: m?.ents.length ?? 0, b: num(tt?.entities) }),
    self: t('kbView.graph.selfCluster'),
    root: t('kbView.graph.rootCluster'),
  };
});

const crumbs = computed(() => scopeCrumbs(g.scope.value));

const layerRows = computed<{ key: LayerName; count: string }[]>(() => {
  const m = g.model.value;
  const tt = g.topo.value?.totals;
  return [
    { key: 'topic', count: t('kbView.graph.clusterCount', { n: m?.clusters.length ?? 0 }) },
    { key: 'doc', count: `${m?.docs.length ?? 0} / ${num(tt?.docs)}` },
    { key: 'ent', count: `${m?.ents.length ?? 0} / ${num(tt?.entities)}` },
  ];
});

const relRows = computed<{ key: 'explicit' | 'mention' | 'semantic'; count: string }[]>(() => {
  const tt = g.topo.value?.totals;
  return [
    { key: 'explicit', count: num(tt?.explicit) },
    { key: 'mention', count: num(tt?.mentions) },
    { key: 'semantic', count: num(tt?.semantic) },
  ];
});

// 范围下拉的项目清单：取全库视图下的簇（限定范围后簇只剩一个项目，不能再用它算）。
const projectOptions = ref<{ name: string; count: number }[]>([]);
watch(
  () => g.topo.value,
  (topo) => {
    if (!topo || g.scope.value) return;
    const m = new Map<string, number>();
    for (const c of topo.clusters) {
      const p = clusterProject(c.key);
      if (p) m.set(p, (m.get(p) ?? 0) + c.doc_count);
    }
    projectOptions.value = [...m.entries()].map(([name, count]) => ({ name, count })).sort((a, b) => b.count - a.count);
  },
  { immediate: true },
);

// ───────── 图例 ─────────
const HEALTH_TOKEN: Record<DocHealth, string> = {
  ok: '--nt-info',
  nolink: '--nt-text-3',
  big: '--nt-warn',
  error: '--nt-danger',
};

function legendColor(group: string): string {
  if (g.color.value === 'health') return `var(${HEALTH_TOKEN[group as DocHealth] ?? '--nt-text-3'})`;
  const i = typeSlot(group, TYPE_SLOT_TOKENS.length);
  return i < 0 ? 'var(--nt-text-3)' : `var(${TYPE_SLOT_TOKENS[i]})`;
}

function legendLabel(group: string): string {
  if (g.color.value === 'health') return t(`kbView.graph.health.${group}`);
  const k = docTypeLabelKey(group);
  return te(k) ? t(k) : group;
}

// ───────── 搜索定位 ─────────
const findQ = ref('');
const findResults = computed<{ key: NodeKey; label: string; hint: string }[]>(() => {
  const q = (findQ.value || '').trim().toLowerCase();
  if (!q) return [];
  const out: { key: NodeKey; label: string; hint: string }[] = [];
  for (const d of props.documents) {
    const rel = d.rel_path || d.source || '';
    const name = rel.slice(rel.lastIndexOf('/') + 1);
    if (!name.toLowerCase().includes(q)) continue;
    const dir = rel.includes('/') ? rel.slice(0, rel.lastIndexOf('/')) : '';
    out.push({ key: `d:${d.id}`, label: name, hint: dir.slice(dir.lastIndexOf('/') + 1) });
    if (out.length >= 7) break;
  }
  const m = g.model.value;
  if (m) {
    let n = 0;
    for (const e of m.ents) {
      if (!e.name.toLowerCase().includes(q)) continue;
      out.push({ key: `e:${e.id}`, label: e.name, hint: t('kbView.graph.findEntityHint', { n: e.doc_count }) });
      if (++n >= 4) break;
    }
  }
  return out;
});

/** 定位以后让镜头跟过去：等新数据和重新适应都落到画布上再动。 */
async function focusSoon(key: NodeKey) {
  await nextTick();
  canvasRef.value?.focus(key);
}

function onFindPick(key: NodeKey) {
  findQ.value = '';
  void g.locate(key).then(() => focusSoon(key));
}

// ───────── 跳转 ─────────
function relPathOf(docId: string): string {
  const m = g.model.value;
  const i = m?.docIndex.get(docId);
  if (m && i != null) return m.docs[i].rel_path;
  return props.documents.find((d) => d.id === docId)?.rel_path ?? '';
}

function onOpen(docId: string) {
  emit('open-doc', { docId, relPath: relPathOf(docId) });
}

function onExpandNet(key: NodeKey) {
  g.center.value = key;
  g.sel.value = key;
  g.setMode('net');
}

function onInspectorSelect(key: NodeKey) {
  g.select(key);
  void focusSoon(key);
}

// ───────── 悬停卡片 ─────────
const hoverAt = ref<{ key: NodeKey; x: number; y: number } | null>(null);
function onHover(p: { key: NodeKey; x: number; y: number } | null) {
  hoverAt.value = p;
}

type HoverCard = {
  kind: 'd' | 'e' | 'c';
  title: string;
  sub: string;
  chips: { label: string; color?: string }[];
  metrics: { k: string; v: string }[];
  hint: string;
  style: Record<string, string>;
};

const card = computed<HoverCard | null>(() => {
  const h = hoverAt.value;
  const m = g.model.value;
  if (!h || !m || ctx.visible) return null;
  const ref = nodeRef(m, h.key);
  if (!ref) return null;
  // 靠右、靠下时卡片翻到另一侧，不伸出画布。
  const el = stageEl.value;
  const flipX = !!el && h.x > el.clientWidth - 270;
  const flipY = !!el && h.y > el.clientHeight - 170;
  const style = {
    left: `${Math.round(h.x)}px`,
    top: `${Math.round(h.y)}px`,
    transform: `translate(${flipX ? 'calc(-100% - 14px)' : '14px'}, ${flipY ? 'calc(-100% - 14px)' : '14px'})`,
  };
  if (ref.kind === 'd') {
    const d = m.docs[ref.i];
    const dir = d.rel_path.includes('/') ? d.rel_path.slice(0, d.rel_path.lastIndexOf('/')) : '';
    const chips: HoverCard['chips'] = [];
    if (d.doc_type) chips.push({ label: typeLabel(d.doc_type), color: legendTypeColor(d.doc_type) });
    const sk = statusLabelKey(d.status);
    chips.push({
      label: te(sk) ? t(sk) : d.status,
      color:
        d.status === 'error' ? 'var(--nt-danger)' : d.status === 'indexed' ? 'var(--nt-success)' : 'var(--nt-warn)',
    });
    return {
      kind: 'd',
      title: d.name,
      sub: dir || '/',
      chips,
      metrics: [
        { k: t('kbView.graph.mChunks'), v: num(d.chunk_count) },
        { k: t('kbView.graph.mIn'), v: num(d.in) },
        { k: t('kbView.graph.mOut'), v: num(d.out) },
        { k: t('kbView.graph.mEntities'), v: num(d.entities) },
      ],
      hint: t('kbView.graph.cardDocHint'),
      style,
    };
  }
  if (ref.kind === 'e') {
    const e = m.ents[ref.i];
    const tk = entityTypeLabelKey(e.type);
    return {
      kind: 'e',
      title: e.name,
      sub: t('kbView.graph.entityKind', { type: te(tk) ? t(tk) : e.type }),
      chips: [],
      metrics: [
        { k: t('kbView.graph.mAppears'), v: num(e.doc_count) },
        { k: t('kbView.graph.mOnGraph'), v: num(m.entDocs[ref.i].length) },
      ],
      hint: t('kbView.graph.cardEntHint'),
      style,
    };
  }
  const c = m.clusters[ref.i];
  const failed = c.docs.reduce((n, i) => n + (m.docs[i].health === 'error' ? 1 : 0), 0);
  const canDrill = !!c.key && c.key !== g.scope.value;
  return {
    kind: 'c',
    title: c.key || t('kbView.graph.rootCluster'),
    sub: t('kbView.graph.clusterKind'),
    chips: failed ? [{ label: t('kbView.graph.cardFailed', { n: failed }), color: 'var(--nt-danger)' }] : [],
    metrics: [
      { k: t('kbView.graph.mDocs'), v: num(c.n) },
      { k: t('kbView.graph.mLoaded'), v: num(c.docs.length) },
    ],
    hint: canDrill
      ? t('kbView.graph.cardClusterHint')
      : c.n > c.docs.length
        ? t('kbView.graph.cardClusterMoreHint')
        : t('kbView.graph.cardClusterLeafHint'),
    style,
  };
});

function typeLabel(docType: string): string {
  const k = docTypeLabelKey(docType);
  return te(k) ? t(k) : docType;
}
function legendTypeColor(docType: string): string {
  const i = typeSlot(docType, TYPE_SLOT_TOKENS.length);
  return i < 0 ? 'var(--nt-text-3)' : `var(${TYPE_SLOT_TOKENS[i]})`;
}

// ───────── 右键菜单 ─────────
const ctx = reactive({ visible: false, x: 0, y: 0, key: '' as NodeKey, title: '' });
const ctxItems = computed<AppContextMenuItem[]>(() => {
  const p = parseNodeKey(ctx.key);
  if (!p) return [];
  const items: AppContextMenuItem[] = [];
  if (p.kind === 'd') items.push({ key: 'open', label: t('kbView.graph.ctxOpen'), icon: 'visibility' });
  if (p.kind !== 'c') items.push({ key: 'net', label: t('kbView.graph.ctxNet'), icon: 'hub' });
  if (p.kind === 'c') {
    if (p.id && p.id !== g.scope.value) {
      items.push({ key: 'drill', label: t('kbView.graph.ctxDrill'), icon: 'subdirectory_arrow_right' });
    }
    items.push({ key: 'dir', label: t('kbView.graph.openDir'), icon: 'table_rows' });
    items.push({ key: 'expand', label: t('kbView.graph.ctxExpand'), icon: 'unfold_more' });
  }
  items.push({ key: 'ask', label: t('kbView.graph.ask'), icon: 'chat_bubble_outline' });
  if (p.kind === 'd')
    items.push({ key: 'reembed', label: t('kbView.graph.ctxReembed'), icon: 'psychology', dividerBefore: true });
  return items;
});

function onContext(payload: { key: NodeKey; x: number; y: number }) {
  const m = g.model.value;
  ctx.key = payload.key;
  ctx.x = payload.x;
  ctx.y = payload.y;
  ctx.title = m ? nodeLabel(m, payload.key) : '';
  ctx.visible = true;
  hoverAt.value = null;
  g.select(payload.key);
}

function onCtxSelect(key: string) {
  ctx.visible = false;
  const p = parseNodeKey(ctx.key);
  if (!p) return;
  if (key === 'open') onOpen(p.id);
  else if (key === 'net') onExpandNet(ctx.key);
  else if (key === 'drill') g.drill(p.id);
  else if (key === 'dir') emit('open-dir', p.id);
  else if (key === 'expand') g.expandCluster(p.id);
  else if (key === 'ask') emit('ask');
  else if (key === 'reembed') emit('reembed', p.id);
}

// ───────── 全屏 / Esc ─────────
const fullscreen = ref(false);
/** 窄屏下看图选项浮层开没开（宽屏时左栏常驻，这个值不起作用）。 */
const ctlOpen = ref(false);
function toggleFullscreen() {
  fullscreen.value = !fullscreen.value;
}

function onKeydown(e: KeyboardEvent) {
  if (e.defaultPrevented) return;
  if (e.key === 'Backspace') {
    // 下钻以后按 Backspace 回上一级；正在输入、有菜单弹窗、图谱不在前台时不管。
    const el = e.target as HTMLElement | null;
    const typing = !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable);
    const shown = !!stageEl.value && stageEl.value.offsetParent !== null;
    if (
      g.scope.value &&
      g.mode.value === 'layer' &&
      shown &&
      !typing &&
      !document.querySelector('.q-menu, .q-dialog')
    ) {
      g.up();
      e.preventDefault();
    }
    return;
  }
  if (e.key !== 'Escape') return;
  if (ctx.visible) return; // 菜单自己先消费 Esc
  if (ctlOpen.value && !document.querySelector('.q-menu, .q-dialog')) {
    ctlOpen.value = false;
    e.preventDefault();
    return;
  }
  if (fullscreen.value) {
    fullscreen.value = false;
    e.preventDefault();
    return;
  }
  // 图谱视图在前台时 Esc 取消选中；正在输入、或有菜单 / 弹窗开着时不抢（它们自己要用 Esc）。
  const target = e.target as HTMLElement | null;
  const typing = !!target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable);
  const shown = !!stageEl.value && stageEl.value.offsetParent !== null;
  const overlay = !!document.querySelector('.q-menu, .q-dialog');
  if (g.sel.value && shown && !typing && !overlay) {
    g.select(null);
    e.preventDefault();
  }
}
onMounted(() => window.addEventListener('keydown', onKeydown));
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown));

/** 从别的视图跳过来定位一个对象。 */
function locate(key: NodeKey) {
  return g.locate(key).then(() => focusSoon(key));
}
/** 回放一次检索的命中路径。 */
function playTrace(trace: TraceState | null) {
  return g.playTrace(trace);
}
function reload() {
  return g.load();
}

defineExpose({ locate, playTrace, reload });
</script>
