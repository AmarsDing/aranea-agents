// Container: approved — 记忆库：筛选行 + 列表（按类型分组）/ 时间线 / 图谱三种显示 + 右侧详情栏；列表状态来自页面的
useMemoryLibrary。
<template>
  <section class="mem-view mem-lib-view" :aria-label="t('memoryPage.views.library')">
    <div class="mem-fbar">
      <template v-if="display === 'list'">
        <div class="cap-seg" role="group" :aria-label="t('memoryPage.library.statusLabel')">
          <button
            v-for="s in LIBRARY_STATUSES"
            :key="s"
            type="button"
            :aria-pressed="library.status === s"
            @click="library.status = s"
          >
            {{ t(`memoryPage.status.${statusKey(s)}`) }}
            <span v-if="statusCount(s) !== null" class="mem-num mem-seg-n">{{ statusCount(s) }}</span>
          </button>
        </div>
        <q-select
          v-model="library.kind"
          class="mem-fsel"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="kindOptions"
          :prefix="t('memoryPage.library.kindLabel')"
          :aria-label="t('memoryPage.library.kindLabel')"
        />
        <q-select
          v-model="library.owner"
          class="mem-fsel"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="ownerOptions"
          :prefix="t('memoryPage.library.ownerLabel')"
          :aria-label="t('memoryPage.library.ownerLabel')"
        />
      </template>
      <span class="mem-fbar__sp" />
      <q-btn
        v-if="display === 'list' && library.duplicates.length"
        flat
        dense
        no-caps
        size="sm"
        icon="call_merge"
        :label="t('memoryPage.library.duplicates', { n: library.duplicates.length })"
        @click="openMerge(-1)"
      />
      <span v-if="display === 'list'" class="mem-fbar__count mem-num">
        {{ t('memoryPage.library.shown', { shown: library.rows.length, total: library.total }) }}
      </span>
      <div class="cap-seg" role="group" :aria-label="t('memoryPage.library.displayLabel')">
        <button
          v-for="d in DISPLAYS"
          :key="d.value"
          type="button"
          :aria-pressed="display === d.value"
          :aria-label="t(`memoryPage.library.display.${d.value}`)"
          @click="page.libraryDisplay = d.value"
        >
          <q-icon :name="d.icon" size="16px" aria-hidden="true" />
          <q-tooltip>{{ t(`memoryPage.library.display.${d.value}`) }}</q-tooltip>
        </button>
      </div>
    </div>

    <!-- 列表 + 详情 -->
    <div v-if="display === 'list'" class="mem-lib">
      <article class="mem-card mem-card--list">
        <div class="mem-lhead" aria-hidden="true">
          <span>{{ t('memoryPage.library.colContent') }}</span>
          <span>{{ t('memoryPage.library.colOwner') }}</span>
          <span>{{ t('memoryPage.library.colUsed') }}</span>
          <span>{{ t('memoryPage.library.colConfidence') }}</span>
          <span>{{ t('memoryPage.library.colRecorded') }}</span>
        </div>
        <div
          ref="listRef"
          class="mem-card__b"
          role="listbox"
          tabindex="0"
          :aria-label="t('memoryPage.views.library')"
          :aria-activedescendant="library.selectedId ? `mem-row-${library.selectedId}` : undefined"
          @keydown="onListKey"
        >
          <p v-if="library.error" class="mem-inline-error" role="alert">
            {{ t('memoryPage.common.loadFailed', { msg: library.error }) }}
          </p>
          <div v-else-if="library.loading && !library.rows.length" class="mem-skeleton">
            <q-skeleton v-for="n in 8" :key="n" type="text" />
          </div>
          <p v-else-if="!library.rows.length" class="mem-empty mem-empty--center">
            {{
              library.status === 'active' && !library.kind && !library.owner && !library.keyword
                ? t('memoryPage.library.emptyAll')
                : t('memoryPage.library.empty')
            }}
          </p>
          <template v-for="g in groups" :key="g.key">
            <div class="mem-lg__h">
              <span class="mem-dot" :class="`mem-dot--${kindTone(g.key)}`" aria-hidden="true" />
              {{ t(`memoryPage.kind.${g.key}`) }}
              <span class="mem-num">{{ g.items.length }}</span>
            </div>
            <div
              v-for="f in g.items"
              :id="`mem-row-${f.id}`"
              :key="f.id"
              class="mem-row"
              :class="{ 'mem-row--on': f.id === library.selectedId }"
              role="option"
              :aria-selected="f.id === library.selectedId"
              @click="library.select(f.id)"
            >
              <span class="mem-row__x">
                <span class="mem-row__text">{{ f.statement }}</span>
                <small v-if="pendingByTarget.get(f.id)" class="mem-row__flag">
                  {{ t('memoryPage.profile.pendingFlag', { n: pendingByTarget.get(f.id) }) }}
                </small>
                <small v-else-if="dupSize(f.id)" class="mem-row__flag mem-row__flag--dup">
                  {{ t('memoryPage.library.sameThing', { n: dupSize(f.id) }) }}
                </small>
              </span>
              <span class="mem-row__c">{{ t(`memoryPage.owner.${ownerKey(f.scope_type)}`) }}</span>
              <span class="mem-row__n mem-num" :class="{ 'mem-row__n--0': !f.injected_count }">{{
                f.injected_count
              }}</span>
              <span class="mem-row__n mem-num">{{ formatScore(f.confidence) }}</span>
              <span class="mem-row__n mem-num">{{ formatDay(f.created_at) }}</span>
              <q-menu context-menu touch-position>
                <q-list dense class="mem-ctx-menu">
                  <q-item v-close-popup clickable :disable="f.status !== 'active'" @click="page.openRefine(f)">
                    <q-item-section>{{ t('memoryPage.library.rowMenu.refine') }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="copyText(f.statement)">
                    <q-item-section>{{ t('memoryPage.library.rowMenu.copy') }}</q-item-section>
                  </q-item>
                  <q-separator />
                  <q-item
                    v-close-popup
                    clickable
                    class="mem-ctx-menu__danger"
                    :disable="f.status !== 'active'"
                    @click="page.forget(f)"
                  >
                    <q-item-section>{{ t('memoryPage.library.rowMenu.forget') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </div>
          </template>
          <div v-if="library.hasMore" class="mem-more">
            <q-btn
              flat
              dense
              no-caps
              :loading="library.loadingMore"
              :label="
                t('memoryPage.library.loadMore', {
                  n: Math.min(LIBRARY_PAGE_SIZE, library.total - library.rows.length),
                })
              "
              @click="library.loadMore()"
            />
          </div>
        </div>
      </article>

      <MemoryFactDetail
        :fact="library.selected"
        :pending-count="library.selected ? (pendingByTarget.get(library.selected.id) ?? 0) : 0"
        :acting="library.acting"
        :duplicate-count="library.selected ? Math.max(0, dupSize(library.selected.id) - 1) : 0"
        @step="library.step($event)"
        @open-merge="library.selected && openMerge(library.duplicateGroupOf.get(library.selected.id) ?? -1)"
        @review="(action) => library.selected && page.review(library.selected, action)"
        @refine="library.selected && page.openRefine(library.selected)"
        @forget="library.selected && page.forget(library.selected)"
        @open-pending="page.openPending($event)"
        @open-fact="page.openFact($event)"
      />
    </div>

    <!-- 时间线：情景 -->
    <div v-else-if="display === 'timeline'" class="mem-lib-alt">
      <MemoryEpisodeTimeline :agent-id="agentId" :session-id="null" />
    </div>

    <!-- 图谱：实体太少时不画空画布 -->
    <div v-else class="mem-lib-alt">
      <div v-if="graphTooSmall && !forceGraph" class="mem-card mem-card--auto mem-empty mem-empty--center">
        <p>{{ t('memoryPage.library.graphTooSmall', { entities: entityCount, relations: relationCount }) }}</p>
        <q-btn outline no-caps size="sm" :label="t('memoryPage.library.graphShowAnyway')" @click="forceGraph = true" />
      </div>
      <UnifiedMemoryGraph v-else :agent-id="agentId" @open-in-browse="onGraphNode" />
    </div>

    <MemoryMergeDialog v-model:open="mergeOpen" :focus="mergeFocus" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { copyToClipboard, useQuasar } from 'quasar';
import type { UnifiedGraphNode } from '../types';
import { useMemoryPageContext } from '../memoryPageContext';
import type { MemoryLibraryDisplay } from '../memoryCenterTabs';
import { LIBRARY_KINDS, LIBRARY_OWNERS, LIBRARY_PAGE_SIZE, LIBRARY_STATUSES } from '../composables/useMemoryLibrary';
import { kindKey, kindTone, ownerKey, statusKey } from '../memoryLabels';
import { groupFactsByKind, groupPendings } from '../memoryOverviewModel';
import { formatDay, formatScore } from '../memoryFormat';
import MemoryFactDetail from './MemoryFactDetail.vue';
import MemoryMergeDialog from './MemoryMergeDialog.vue';
import MemoryEpisodeTimeline from '../browse/MemoryEpisodeTimeline.vue';
import UnifiedMemoryGraph from '../graph/UnifiedMemoryGraph.vue';

const page = useMemoryPageContext();
const library = page.library;

const display = computed(() => page.libraryDisplay);
const agentId = computed(() => page.selectedAgentId);
const l4 = computed(() => page.overview.overview?.layers.find((l) => l.layer === 'L4'));
const entityCount = computed(() => l4.value?.item_count ?? 0);
const relationCount = computed(() => {
  try {
    return Number((JSON.parse(l4.value?.headline_json || '{}') as { relation_count?: number }).relation_count ?? 0);
  } catch {
    return 0;
  }
});

const { t } = useI18n();
const $q = useQuasar();

const DISPLAYS: Array<{ value: MemoryLibraryDisplay; icon: string }> = [
  { value: 'list', icon: 'view_list' },
  { value: 'timeline', icon: 'schedule' },
  { value: 'graph', icon: 'hub' },
];

const groups = computed(() => groupFactsByKind(library.rows));
const pendingByTarget = computed(
  () => new Map(groupPendings(page.overview.pendings).map((g) => [g.targetId, g.items.length] as const)),
);

const kindOptions = computed(() => [
  { value: '', label: t('memoryPage.library.all') },
  ...LIBRARY_KINDS.map((k) => ({ value: k as string, label: t(`memoryPage.kind.${kindKey(k)}`) })),
]);
const ownerOptions = computed(() => [
  { value: '', label: t('memoryPage.library.all') },
  ...LIBRARY_OWNERS.map((o) => ({ value: o as string, label: t(`memoryPage.owner.${ownerKey(o)}`) })),
]);

function statusCount(s: string): number | null {
  if (s === 'active') return library.activeCount;
  if (s === 'archived') return library.archivedCount;
  return null;
}

const listRef = ref<HTMLElement | null>(null);

function onListKey(e: KeyboardEvent) {
  if (e.key === 'ArrowDown' || e.key === 'j') {
    e.preventDefault();
    library.step(1);
  } else if (e.key === 'ArrowUp' || e.key === 'k') {
    e.preventDefault();
    library.step(-1);
  } else if ((e.key === 'e' || e.key === 'E') && library.selected) {
    e.preventDefault();
    page.openRefine(library.selected);
  }
}

// 选中项滚进视野
watch(
  () => library.selectedId,
  (id) => {
    if (!id) return;
    requestAnimationFrame(() => document.getElementById(`mem-row-${id}`)?.scrollIntoView({ block: 'nearest' }));
  },
);

// ——— 疑似重复 ———
const mergeOpen = ref(false);
const mergeFocus = ref(-1);
function openMerge(index: number) {
  mergeFocus.value = index;
  mergeOpen.value = true;
}
/** 这条所在重复组的条数（不在组里为 0） */
function dupSize(id: string): number {
  const i = library.duplicateGroupOf.get(id);
  return i === undefined ? 0 : (library.duplicates[i]?.fact_ids.length ?? 0);
}

const forceGraph = ref(false);
const graphTooSmall = computed(() => entityCount.value < 5);
watch(
  () => page.selectedAgentId,
  () => {
    forceGraph.value = false;
  },
);

// 图谱节点「在记忆浏览中打开」：事实 → 列表按全文搜；情景 → 时间线
function onGraphNode(node: UnifiedGraphNode) {
  if (node.kind === 'episode') {
    page.libraryDisplay = 'timeline';
    return;
  }
  if (node.kind !== 'fact') return;
  let statement: string;
  try {
    const meta = JSON.parse(node.meta_json || '{}') as { statement?: unknown };
    statement = typeof meta.statement === 'string' ? meta.statement : '';
  } catch {
    statement = '';
  }
  library.status = 'active';
  library.keyword = statement || node.label;
  page.libraryDisplay = 'list';
}

async function copyText(text: string) {
  try {
    await copyToClipboard(text);
    $q.notify({ type: 'positive', message: t('memoryPage.library.rowMenu.copied'), timeout: 1200 });
  } catch {
    /* 剪贴板不可用时静默 */
  }
}
</script>
