<!--
  Pure presentation: Span 瀑布图（APM 风）。
  顶部时间标尺（5 刻度 + 网格线）；行 = 名称列（depth 缩进 + 状态点）+ 轨道（bar 按状态着色，
  运行中为斜纹动画并延伸至轴尾）+ 等宽时长。点击行选中（与 Span 树联动）。
-->
<template>
  <div class="span-wf">
    <div v-if="!rows.length" class="span-wf__empty column items-center q-pa-lg">
      <q-icon name="waterfall_chart" size="32px" class="q-mb-xs" />
      <span class="text-caption">{{ t('monitorPage.traces.spanTreeEmpty') }}</span>
    </div>

    <template v-else>
      <div class="span-wf__ruler">
        <span class="span-wf__ruler-spacer" />
        <span class="span-wf__ruler-track">
          <span
            v-for="tick in rulerTicks"
            :key="tick.pct"
            class="span-wf__ruler-tick"
            :style="{ left: `${tick.pct}%` }"
          >
            <span class="span-wf__ruler-label text-mono">{{ tick.label }}</span>
          </span>
        </span>
        <span class="span-wf__duration-spacer" />
      </div>

      <div class="span-wf__rows">
        <div
          v-for="node in rows"
          :key="node.id"
          class="span-wf__row"
          :class="{ 'span-wf__row--selected': node.id === selectedId }"
          role="button"
          tabindex="0"
          :aria-pressed="node.id === selectedId"
          @click="emit('select', node.id)"
          @keydown.enter.prevent="emit('select', node.id)"
          @keydown.space.prevent="emit('select', node.id)"
        >
          <div class="span-wf__name-cell row items-center no-wrap">
            <span class="span-wf__indent" :style="{ width: `${node.depth * indentPx}px` }" />
            <span class="span-wf__dot" :class="`span-wf__dot--${node.tone}`" />
            <span class="ellipsis" :title="node.name">{{ node.name }}</span>
          </div>
          <div class="span-wf__track">
            <div class="span-wf__bar" :class="`span-wf__bar--${node.tone}`" :style="barStyle(node)">
              <q-tooltip class="text-body2">
                {{ node.name }} · +{{ formatSpanDuration(node.startMs) }} · {{ durationLabel(node) }}
              </q-tooltip>
            </div>
          </div>
          <div class="span-wf__duration text-mono">{{ durationLabel(node) }}</div>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import {
  flattenSpanTree,
  formatSpanDuration,
  normalizeTraceSpans,
  spanTimelineMaxEnd,
  type TraceSpanNode,
} from '../../features/monitor/spans';

const { t } = useI18n();

const indentPx = 14;

const props = defineProps<{
  spans: unknown[];
  /** 与 Span 树联动的选中 span id */
  selectedId?: string;
}>();

const emit = defineEmits<{
  select: [id: string];
}>();

const tree = computed(() => normalizeTraceSpans(props.spans));
/** 瀑布图恒为全展开视图 */
const rows = computed(() => flattenSpanTree(tree.value, new Set()));
const maxEnd = computed(() => spanTimelineMaxEnd(tree.value));

const rulerTicks = computed(() =>
  [0, 25, 50, 75, 100].map((pct) => ({
    pct,
    label: formatSpanDuration((maxEnd.value * pct) / 100),
  })),
);

function barStyle(node: TraceSpanNode): Record<string, string> {
  const offsetPct = Math.min(100, (node.startMs / maxEnd.value) * 100);
  const isOpen = node.tone === 'running' || node.durationMs <= 0;
  const widthPct = isOpen
    ? Math.max(1.5, 100 - offsetPct)
    : Math.max(1.5, Math.min(100 - offsetPct, (node.durationMs / maxEnd.value) * 100));
  return { left: `${offsetPct}%`, width: `${widthPct}%` };
}

function durationLabel(node: TraceSpanNode): string {
  if (node.tone === 'running') return t('monitorPage.traces.status.running');
  return node.durationMs > 0 ? formatSpanDuration(node.durationMs) : '-';
}
</script>

<style scoped>
.span-wf {
  display: flex;
  flex-direction: column;
}

.span-wf__empty {
  color: var(--nt-text-2);
}

.span-wf__ruler {
  display: flex;
  align-items: flex-end;
  margin-bottom: var(--nt-space-1);
}

.span-wf__ruler-spacer {
  flex: 0 0 300px;
}

.span-wf__ruler-track {
  position: relative;
  flex: 1;
  height: 18px;
  border-bottom: 1px solid var(--nt-border-0);
}

.span-wf__ruler-tick {
  position: absolute;
  bottom: 0;
  height: 6px;
  border-left: 1px solid var(--nt-border-0);
}

.span-wf__ruler-label {
  position: absolute;
  bottom: 7px;
  left: 3px;
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
  white-space: nowrap;
}

.span-wf__duration-spacer {
  flex: 0 0 72px;
}

.span-wf__rows {
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-l);
  padding: var(--nt-space-2) 0;
  max-height: 52vh;
  overflow-y: auto;
  background: var(--nt-data-inset);
}

.span-wf__row {
  display: flex;
  align-items: center;
  min-height: 28px;
  padding: var(--nt-space-1) var(--nt-space-3) var(--nt-space-1) 0;
  border-radius: var(--nt-radius-s);
  cursor: pointer;
  gap: var(--nt-space-2);
}

.span-wf__row:hover {
  background: color-mix(in srgb, var(--nt-accent) 8%, transparent);
}

.span-wf__row:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.span-wf__row--selected,
.span-wf__row--selected:hover {
  background: color-mix(in srgb, var(--nt-accent) 16%, transparent);
  box-shadow: inset 2px 0 0 var(--nt-accent);
}

.span-wf__name-cell {
  flex: 0 0 300px;
  min-width: 0;
  font-size: var(--nt-fs-caption);
  padding-left: var(--nt-space-2);
}

.span-wf__indent {
  flex-shrink: 0;
}

.span-wf__dot {
  flex-shrink: 0;
  width: 7px;
  height: 7px;
  border-radius: var(--nt-radius-pill);
  margin-right: var(--nt-space-2);
  background: var(--nt-text-3);
}

.span-wf__dot--ok {
  background: var(--nt-success);
}

.span-wf__dot--error {
  background: var(--nt-danger);
}

.span-wf__dot--warn {
  background: var(--nt-warn);
}

.span-wf__dot--running {
  background: var(--nt-accent);
  animation: span-wf-pulse 1.4s ease-in-out infinite;
}

@keyframes span-wf-pulse {
  0%,
  100% {
    opacity: 100%;
  }

  50% {
    opacity: 40%;
  }
}

.span-wf__track {
  position: relative;
  flex: 1;
  height: 14px;
  border-radius: var(--nt-radius-s);
  background-image: linear-gradient(to right, var(--nt-border-0) 1px, transparent 1px);
  background-size: 25% 100%;
}

.span-wf__bar {
  position: absolute;
  top: 2px;
  height: 10px;
  border-radius: var(--nt-radius-s);
  background: var(--nt-info);
  min-width: 4px;
}

.span-wf__bar--ok {
  background: color-mix(in srgb, var(--nt-success) 80%, transparent);
}

.span-wf__bar--error {
  background: color-mix(in srgb, var(--nt-danger) 85%, transparent);
}

.span-wf__bar--warn {
  background: color-mix(in srgb, var(--nt-warn) 85%, transparent);
}

.span-wf__bar--idle {
  background: color-mix(in srgb, var(--nt-info) 70%, transparent);
}

.span-wf__bar--running {
  background: repeating-linear-gradient(
    45deg,
    var(--nt-accent),
    var(--nt-accent) 6px,
    color-mix(in srgb, var(--nt-accent) 40%, transparent) 6px,
    color-mix(in srgb, var(--nt-accent) 40%, transparent) 12px
  );
  animation: span-wf-slide 1.2s linear infinite;
}

@keyframes span-wf-slide {
  to {
    background-position: 17px 0;
  }
}

.span-wf__duration {
  flex: 0 0 72px;
  text-align: right;
  font-size: var(--nt-fs-micro);
  font-variant-numeric: tabular-nums;
  color: var(--nt-text-2);
}

.text-mono {
  font-family: var(--nt-font-mono);
}

@media (width <= 900px) {
  .span-wf__ruler-spacer,
  .span-wf__name-cell {
    flex-basis: 180px;
  }
}
</style>
