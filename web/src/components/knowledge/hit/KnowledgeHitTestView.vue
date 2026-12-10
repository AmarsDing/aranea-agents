<!-- 检索测试视图（2026-12-08 界面重设计）：原来的检索排查弹框搬成一页。
     同一个问题并行跑向量 / 词法 / 混合三种方式（走后端 DebugKnowledgeSearch，不落 access_log，
     排序和线上链路一致），切换方式只是换着看，不重新请求。 -->
<template>
  <div class="kbv-hit" :class="{ 'kbv-hit--cases-open': casesOpen }">
    <!-- 左：保存的用例 -->
    <aside class="kbv-panel kbv-hit__cases">
      <div class="kbv-panel__head">
        <span class="kbv-panel__title">{{ t('kbView.hit.cases') }}</span>
        <span class="kbv-panel__count kbv-num">{{ cases.length }}</span>
        <span class="kbv-panel__sp" />
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="add"
          :disable="!hit.query.value.trim()"
          :aria-label="t('kbView.hit.saveCase')"
          @click="openSave"
        >
          <q-tooltip>{{ t('kbView.hit.saveCase') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="upload"
          :aria-label="t('kbView.hit.importCase')"
          @click="fileInput?.click()"
        >
          <q-tooltip>{{ t('kbView.hit.importCase') }}</q-tooltip>
        </q-btn>
        <input ref="fileInput" type="file" accept=".json,application/json" class="hidden" @change="onImportFile" />
      </div>
      <div class="kbv-panel__scroll kbv-hit__caselist">
        <div
          v-for="c in cases"
          :key="c.id"
          class="kbv-hit__case"
          :class="{ 'kbv-hit__case--on': c.id === selectedCaseId }"
          role="button"
          tabindex="0"
          @click="pickCase(c.id)"
          @keydown.enter.self="pickCase(c.id)"
          @contextmenu.prevent="pickCase(c.id)"
        >
          <div class="kbv-hit__case-name">{{ c.name }}</div>
          <div class="kbv-hit__case-q ellipsis">{{ c.query }}</div>
          <div class="kbv-hit__case-meta">
            <span v-if="c.runs.length" class="kbv-num"
              >{{ shortAt(c.runs[0].at) }} · {{ c.runs[0].durationMs }} ms</span
            >
            <span v-else>{{ t('kbView.hit.caseNeverRun') }}</span>
            <span class="kbv-panel__sp" />
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="download"
              :aria-label="t('kbView.hit.exportCase')"
              @click.stop="exportCase(c.id)"
            />
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="delete_outline"
              :aria-label="t('kbView.hit.deleteCase')"
              @click.stop="removeCase(c.id)"
            />
          </div>
        </div>
        <div v-if="!cases.length" class="kbv-note kbv-hit__nocase">{{ t('kbView.hit.noCases') }}</div>
        <div v-if="importError" class="kbv-alert" role="alert">
          {{ t('kbView.hit.importBad', { msg: importError }) }}
        </div>
      </div>
    </aside>

    <!-- 中：问题、方式、结果 -->
    <div class="kbv-panel kbv-hit__main">
      <div class="kbv-hit__qbar">
        <!-- 窄屏：左栏的用例收起来了，从这里打开 -->
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="bookmarks"
          class="kbv-narrow-only"
          :class="{ 'kbv-on': casesOpen }"
          :aria-label="t('kbView.hit.cases')"
          :aria-expanded="casesOpen"
          data-test="hit-cases-toggle"
          @click="casesOpen = !casesOpen"
        >
          <q-tooltip>{{ t('kbView.hit.cases') }}</q-tooltip>
        </q-btn>
        <q-input
          v-model="hit.query.value"
          dense
          outlined
          clearable
          class="kbv-hit__q"
          :placeholder="t('kbView.hit.queryPh')"
          :aria-label="t('kbView.hit.query')"
          @keyup.enter="runAll"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>
        <div class="kbv-seg" role="tablist" :aria-label="t('kbView.hit.strategy')">
          <button
            v-for="s in STRATEGIES"
            :key="s"
            type="button"
            role="tab"
            :aria-selected="strategy === s"
            :class="{ 'kbv-seg__on': strategy === s }"
            :data-test="`hit-strategy-${s}`"
            @click="strategy = s"
          >
            {{ t(`kbView.hit.strategies.${s}`) }}
          </button>
        </div>
        <q-select
          v-model="hit.topK.value"
          dense
          outlined
          emit-value
          map-options
          class="kbv-hit__topk"
          :options="TOPK_OPTIONS"
          :aria-label="t('kbView.hit.topK')"
        >
          <q-tooltip>{{ t('kbView.hit.topK') }}</q-tooltip>
        </q-select>
        <q-toggle v-model="hit.useRerank.value" dense size="sm" :label="t('kbView.hit.rerank')" />
        <q-select
          v-model="hit.queryPrefix.value"
          dense
          outlined
          emit-value
          map-options
          class="kbv-hit__scope"
          :options="scopeOptions"
          :aria-label="t('kbView.hit.scope')"
        >
          <template #prepend><q-icon name="folder_open" size="16px" /></template>
        </q-select>
        <q-btn
          unelevated
          dense
          no-caps
          color="primary"
          icon="play_arrow"
          class="kbv-hit__run"
          :label="t('kbView.hit.run')"
          :loading="hit.running.value"
          :disable="!collectionId || !hit.query.value.trim()"
          data-test="hit-run"
          @click="runAll"
        />
      </div>

      <div class="kbv-hit__sum" aria-live="polite">
        <template v-if="current && !current.loading && current.result">
          <span
            >{{ t('kbView.hit.executed') }} <b>{{ modeLabel(current.result.mode_used) }}</b></span
          >
          <span
            >{{ t('kbView.hit.rerank') }}
            <b>{{ current.result.reranked ? t('kbView.hit.rerankOn') : t('kbView.hit.rerankOff') }}</b></span
          >
          <span
            ><b class="kbv-num">{{ current.elapsed_ms }}</b> ms</span
          >
          <span
            >{{ t('kbView.hit.returned') }} <b class="kbv-num">{{ rows.length }}</b></span
          >
        </template>
        <span v-else-if="!hit.runs.value.length" class="kbv-hit__tip">
          <q-icon name="science" size="14px" />{{ t('kbView.hit.noLogHint') }}
        </span>
        <span class="kbv-panel__sp" />
        <q-btn
          v-if="rows.length"
          flat
          dense
          no-caps
          size="sm"
          icon="layers"
          :label="t('kbView.hit.showPath')"
          data-test="hit-trace"
          @click="emitTrace"
        />
      </div>

      <div class="kbv-tblwrap">
        <q-linear-progress v-if="current?.loading" indeterminate />
        <div v-if="current?.error" class="kbv-alert" role="alert">
          <q-icon name="error_outline" size="16px" />{{ t('kbView.hit.failed', { msg: current.error }) }}
        </div>
        <table v-else-if="rows.length" class="kbv-tbl kbv-tbl--hit" data-test="hit-table">
          <thead>
            <tr>
              <th class="kbv-tbl__rank">#</th>
              <th class="kbv-tbl__name">{{ t('kbView.hit.col.doc') }}</th>
              <th class="kbv-tbl__r kbv-tbl__score">{{ t('kbView.hit.col.dense') }}</th>
              <th class="kbv-tbl__r kbv-tbl__score">{{ t('kbView.hit.col.sparse') }}</th>
              <th class="kbv-tbl__r kbv-tbl__score">{{ t('kbView.hit.col.final') }}</th>
              <th class="kbv-tbl__r kbv-tbl__delta">
                {{ t('kbView.hit.col.shift') }}
                <q-tooltip>{{ t('kbView.hit.shiftTip') }}</q-tooltip>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(r, i) in rows"
              :key="r.chunk.id"
              class="kbv-tbl__row"
              :class="{ 'kbv-tbl__row--sel': i === selIndex }"
              tabindex="0"
              @click="selIndex = i"
              @keydown.enter.self="selIndex = i"
            >
              <td class="kbv-tbl__rank">
                <span class="kbv-rank">{{ i + 1 }}</span>
              </td>
              <td class="kbv-tbl__name">
                <div class="kbv-tbl__namewrap kbv-tbl__namewrap--snip">
                  <q-icon name="description" size="16px" />
                  <span class="kbv-tbl__n ellipsis" :title="r.name">{{ r.name }}</span>
                  <span class="kbv-tbl__d ellipsis">#{{ r.chunk.chunk_index }} · {{ r.snippet }}</span>
                </div>
              </td>
              <td class="kbv-tbl__r">
                <ScoreBar v-if="r.chunk.dense_score" :value="r.chunk.dense_score" tone="dense" />
                <span v-else class="kbv-muted">—</span>
              </td>
              <td class="kbv-tbl__r">
                <ScoreBar v-if="r.chunk.sparse_score" :value="r.chunk.sparse_score" tone="sparse" />
                <span v-else class="kbv-muted">—</span>
              </td>
              <td class="kbv-tbl__r"><ScoreBar :value="r.chunk.score" tone="final" /></td>
              <td class="kbv-tbl__r kbv-num">
                <span v-if="r.shift > 0" class="kbv-up">↑{{ r.shift }}</span>
                <span v-else-if="r.shift < 0" class="kbv-down">↓{{ -r.shift }}</span>
                <span v-else class="kbv-muted">—</span>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-else-if="current && !current.loading" class="kbv-empty">{{ t('kbView.hit.noHits') }}</div>
        <div v-else-if="!hit.runs.value.length" class="kbv-empty">{{ t('kbView.hit.empty') }}</div>
      </div>
    </div>

    <!-- 右：选中的那一段 -->
    <aside class="kbv-panel kbv-hit__detail">
      <div v-if="selRow" class="kbv-panel__scroll">
        <div class="kbv-insp__head">
          <div class="kbv-insp__kicker">{{ t('kbView.hit.chunkOf', { n: selRow.chunk.chunk_index }) }}</div>
          <h3 class="kbv-insp__title">{{ selRow.name }}</h3>
          <div class="kbv-insp__path kbv-num">{{ selRow.dir || '/' }}</div>
          <dl class="kbv-kv kbv-kv--scores">
            <template v-if="selRow.chunk.dense_score">
              <dt>{{ t('kbView.hit.col.dense') }}</dt>
              <dd><ScoreBar :value="selRow.chunk.dense_score" tone="dense" /></dd>
            </template>
            <template v-if="selRow.chunk.sparse_score">
              <dt>{{ t('kbView.hit.col.sparse') }}</dt>
              <dd><ScoreBar :value="selRow.chunk.sparse_score" tone="sparse" /></dd>
            </template>
            <template v-if="selRow.chunk.rerank_score">
              <dt>{{ t('kbView.hit.rerankScore') }}</dt>
              <dd><ScoreBar :value="selRow.chunk.rerank_score" tone="final" /></dd>
            </template>
            <dt>{{ t('kbView.hit.col.final') }}</dt>
            <dd><ScoreBar :value="selRow.chunk.score" tone="final" /></dd>
          </dl>
          <div class="kbv-insp__acts">
            <q-btn
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              icon="visibility"
              :label="t('kbView.hit.openDoc')"
              :disable="!selRow.chunk.doc_id"
              @click="$emit('open-doc', { docId: selRow.chunk.doc_id, line: firstLine(selRow.chunk.content) })"
            />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="view_agenda"
              :label="t('kbView.hit.openChunks')"
              :disable="!selRow.chunk.doc_id"
              @click="$emit('open-chunks', selRow.chunk.doc_id)"
            />
          </div>
        </div>
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">
            {{ t('kbView.hit.chunkText')
            }}<span class="kbv-sec__n kbv-num">{{ t('kbView.hit.chars', { n: selRow.chunk.content.length }) }}</span>
          </h4>
          <!-- eslint-disable-next-line vue/no-v-html -- 内容先整体转义，只插入 <mark> -->
          <pre class="kbv-hit__text" v-html="markedContent" />
        </section>
        <section class="kbv-sec">
          <h4 class="kbv-sec__t">
            <span class="kbv-dia" />{{ t('kbView.hit.sharedEntities')
            }}<AppHintTip :text="t('kbView.hit.sharedEntitiesTip')" />
            <span class="kbv-sec__n">{{ sharedEntities.length }}</span>
          </h4>
          <div v-if="sharedEntities.length" class="kbv-chips">
            <span v-for="e in sharedEntities" :key="e.id" class="kbv-chip kbv-chip--static"
              >{{ e.name }} <span class="kbv-num">{{ e.docs }}</span></span
            >
          </div>
          <div v-else class="kbv-note">{{ t('kbView.hit.noSharedEntities') }}</div>
        </section>
        <section v-if="compareRows.length" class="kbv-sec">
          <h4 class="kbv-sec__t">{{ t('kbView.hit.compare') }}<AppHintTip :text="t('kbView.hit.compareTip')" /></h4>
          <table class="kbv-tbl kbv-tbl--mini">
            <thead>
              <tr>
                <th>#</th>
                <th class="kbv-tbl__r">{{ shortAt(prevRun?.at) }}</th>
                <th class="kbv-tbl__r">{{ shortAt(latestRun?.at) }}</th>
                <th class="kbv-tbl__r">Δ</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in compareRows" :key="r.idx">
                <td class="kbv-muted">{{ compareLabel(r.idx) }}</td>
                <td class="kbv-tbl__r kbv-num">{{ fmtMaybe(r.prev) }}</td>
                <td class="kbv-tbl__r kbv-num">{{ fmtMaybe(r.latest) }}</td>
                <td class="kbv-tbl__r kbv-num" :class="deltaClass(r)">{{ deltaText(r) }}</td>
              </tr>
            </tbody>
          </table>
        </section>
      </div>
      <div v-else class="kbv-empty">{{ t('kbView.hit.detailEmpty') }}</div>
    </aside>

    <AppDialog v-model="saveDialog" :title="t('kbView.hit.saveCase')" size="sm" persistent>
      <q-input
        v-model="saveName"
        dense
        outlined
        autofocus
        :label="t('kbView.hit.caseName')"
        @keyup.enter="confirmSave"
      />
      <template #actions>
        <q-btn flat no-caps :label="t('common.cancel')" @click="saveDialog = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('kbView.hit.saveCase')"
          :disable="!saveName.trim()"
          @click="confirmSave"
        />
      </template>
    </AppDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppDialog from '../../common/AppDialog.vue';
import AppHintTip from '../../common/AppHintTip.vue';
import ScoreBar from './ScoreBar.vue';
import { useKnowledgeHitTest, type HitTestStrategy } from '../../../features/knowledge/useKnowledgeHitTest';
import { useHitTestCases } from '../../../features/knowledge/useHitTestCases';
import { findMarks, queryTerms } from '../../../features/knowledge/searchHighlight';
import { uniqueHitDocs } from '../../../features/knowledge/hitTrace';
import { useHitSharedEntities } from '../../../features/knowledge/useGovernanceExtras';
import type { TraceState } from '../../../features/knowledge/topology/useKnowledgeTopology';
import type { KnowledgeChunk, KnowledgeDocument } from '../../../features/knowledge/types';

const props = defineProps<{
  collectionId: string;
  /** 当前库的文档：把命中分段的 doc_id 换成文件名，以及给「范围」下拉提供目录。 */
  documents: KnowledgeDocument[];
}>();

const emit = defineEmits<{
  /** 打开文档并定位到这段开头。 */
  'open-doc': [payload: { docId: string; line: string }];
  'open-chunks': [docId: string];
  /** 在图谱里回放这次检索的命中路径。 */
  trace: [trace: TraceState];
}>();

const { t } = useI18n();

// 显示顺序：混合在前（线上默认），再是两路单跑。
const STRATEGIES: HitTestStrategy[] = ['rrf', 'dense', 'sparse'];
const TOPK_OPTIONS = [5, 8, 10, 20, 30].map((n) => ({ label: `Top ${n}`, value: n }));

const hit = useKnowledgeHitTest();
const casesApi = useHitTestCases();
const strategy = ref<HitTestStrategy>('rrf');
const selIndex = ref(0);
/** 窄屏下用例浮层开没开（宽屏时左栏常驻，这个值不起作用）。 */
const casesOpen = ref(false);

const current = computed(() => hit.runs.value.find((r) => r.strategy === strategy.value) ?? null);

// ───────── 结果行 ─────────
const docById = computed(() => new Map(props.documents.map((d) => [d.id, d])));

type Row = { chunk: KnowledgeChunk; name: string; dir: string; snippet: string; shift: number };

const rows = computed<Row[]>(() => {
  const run = current.value;
  const chunks = run?.result?.chunks ?? [];
  return chunks.map((c, i) => {
    const doc = docById.value.get(c.doc_id);
    const rel = doc?.rel_path || doc?.source || c.doc_id || '—';
    const slash = rel.lastIndexOf('/');
    const pre = run ? hit.preRerankRank(run, c) : null;
    return {
      chunk: c,
      name: slash >= 0 ? rel.slice(slash + 1) : rel,
      dir: slash >= 0 ? rel.slice(0, slash) : '',
      snippet: c.content.replace(/\s+/g, ' ').trim().slice(0, 80),
      // 重排把它从第几名挪到了第几名：正数 = 上升。
      shift: pre == null ? 0 : pre - (i + 1),
    };
  });
});
const selRow = computed(() => rows.value[selIndex.value] ?? rows.value[0] ?? null);

watch([strategy, () => hit.runs.value], () => {
  selIndex.value = 0;
});

// ───────── 范围：目录下拉（能选就别让填） ─────────
const scopeOptions = computed(() => {
  const dirs = new Map<string, number>();
  for (const d of props.documents) {
    const segs = (d.rel_path || '').split('/');
    if (segs.length > 1) dirs.set(segs[0], (dirs.get(segs[0]) ?? 0) + 1);
    if (segs.length > 2) {
      const k = `${segs[0]}/${segs[1]}`;
      dirs.set(k, (dirs.get(k) ?? 0) + 1);
    }
  }
  const opts = [...dirs.entries()]
    .sort((a, b) => a[0].localeCompare(b[0]))
    .map(([k, n]) => ({ label: `${k}（${n}）`, value: k }));
  return [{ label: t('kbView.hit.scopeAll'), value: '' }, ...opts];
});

// ───────── 运行 ─────────
async function runAll() {
  // 运行中再按回车：hit.run 会直接返回并保留旧结果，这时不能再记一条运行记录。
  if (hit.running.value) return;
  await hit.run(props.collectionId);
  recordRun();
  void loadEntities();
}

function modeLabel(mode: string): string {
  if (mode === 'rrf' || mode === 'dense' || mode === 'sparse') return t(`kbView.hit.modeUsed.${mode}`);
  return mode || '—';
}

// ───────── 选中分段的正文（标出命中词） ─────────
function escapeHtml(s: string): string {
  return s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c] as string);
}
const markedContent = computed(() => {
  const text = selRow.value?.chunk.content ?? '';
  const marks = findMarks(text, queryTerms(hit.query.value || ''));
  let out = '';
  let at = 0;
  for (const m of marks) {
    if (m.start < at) continue;
    out += `${escapeHtml(text.slice(at, m.start))}<mark>${escapeHtml(text.slice(m.start, m.end))}</mark>`;
    at = m.end;
  }
  return out + escapeHtml(text.slice(at));
});

function firstLine(content: string): string {
  return (content.split(/\r?\n/).find((l) => l.trim()) ?? '').trim().slice(0, 120);
}

// ───────── 命中的几篇共同提到的实体 ─────────
const {
  shared: sharedEntities,
  load: loadShared,
  clear: clearShared,
} = useHitSharedEntities(
  () => props.collectionId,
  computed(() => hit.query.value || ''),
);

function loadEntities() {
  return loadShared(uniqueHitDocs(current.value?.result?.chunks ?? []).map((d) => d.docId));
}
watch(strategy, () => void loadEntities());

function emitTrace() {
  const docs = uniqueHitDocs(current.value?.result?.chunks ?? []);
  if (!docs.length) return;
  emit('trace', {
    query: (hit.query.value || '').trim(),
    hits: docs,
    entityIds: sharedEntities.value.map((e) => e.id),
    entityNames: Object.fromEntries(sharedEntities.value.map((e) => [e.id, e.name])),
  });
}

// ───────── 用例 ─────────
const selectedCaseId = ref<string | null>(null);
const saveDialog = ref(false);
const saveName = ref('');
const importError = ref('');
const fileInput = ref<HTMLInputElement | null>(null);

const cases = computed(() => casesApi.listCases(props.collectionId));
const selectedCase = computed(() =>
  selectedCaseId.value ? casesApi.getCase(props.collectionId, selectedCaseId.value) : null,
);

// 换库：用例按库存，旧库的选中和结果对新库没有意义。
watch(
  () => props.collectionId,
  () => {
    selectedCaseId.value = null;
    importError.value = '';
    clearShared();
    hit.clear();
  },
);

function pickCase(id: string) {
  const c = casesApi.getCase(props.collectionId, id);
  if (!c) return;
  selectedCaseId.value = id;
  hit.query.value = c.query;
  hit.topK.value = c.params.topK;
  hit.useRerank.value = c.params.useRerank;
  hit.queryPrefix.value = c.params.pathPrefix;
}

function openSave() {
  saveName.value = (hit.query.value || '').trim().slice(0, 24);
  saveDialog.value = true;
}

function confirmSave() {
  const name = saveName.value.trim();
  const query = (hit.query.value || '').trim();
  if (!name || !query) return;
  const c = casesApi.addCase(props.collectionId, {
    name,
    query,
    params: {
      topK: hit.topK.value > 0 ? hit.topK.value : 10,
      useRerank: hit.useRerank.value,
      pathPrefix: (hit.queryPrefix.value || '').trim(),
    },
  });
  selectedCaseId.value = c.id;
  saveDialog.value = false;
}

function removeCase(id: string) {
  casesApi.deleteCase(props.collectionId, id);
  if (selectedCaseId.value === id) selectedCaseId.value = null;
}

function exportCase(id: string) {
  const c = casesApi.getCase(props.collectionId, id);
  const json = casesApi.exportCase(props.collectionId, id);
  if (!c || !json) return;
  const url = URL.createObjectURL(new Blob([json], { type: 'application/json' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = `${c.name.replace(/[\\/:*?"<>|]/g, '_') || 'hit-test-case'}.json`;
  a.click();
  // 同一拍 revoke 在个别浏览器会截断下载，延到下一拍。
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

async function onImportFile(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  importError.value = '';
  try {
    const res = casesApi.importCase(props.collectionId, await file.text());
    if (!res.ok) {
      importError.value = res.error;
      return;
    }
    pickCase(res.case.id);
  } catch (e) {
    importError.value = e instanceof Error ? e.message : String(e);
  }
}

/** 三种方式跑完后，给选中的用例记一条运行记录（方式、是否重排、耗时、各方式前三名的分数）。 */
function recordRun() {
  const c = selectedCase.value;
  const list = hit.runs.value;
  if (!c || !list.length) return;
  const topScores: number[] = [];
  const modes = new Set<string>();
  let reranked = false;
  let durationMs = 0;
  let any = false;
  for (const row of list) {
    if (!row.result) continue;
    any = true;
    if (row.result.reranked) reranked = true;
    if (row.result.mode_used) modes.add(row.result.mode_used);
    durationMs = Math.max(durationMs, row.elapsed_ms);
    for (const ch of row.result.chunks.slice(0, 3)) topScores.push(Number(ch.score) || 0);
  }
  if (!any) return;
  casesApi.addRun(props.collectionId, c.id, {
    at: new Date().toISOString(),
    modeUsed: [...modes].join('/') || '?',
    reranked,
    durationMs,
    topScores,
  });
}

// ───────── 和上次比 ─────────
type CompareRow = { idx: number; prev: number | undefined; latest: number | undefined };

const latestRun = computed(() => selectedCase.value?.runs[0] ?? null);
const prevRun = computed(() => selectedCase.value?.runs[1] ?? null);
const compareRows = computed<CompareRow[]>(() => {
  const l = latestRun.value;
  const p = prevRun.value;
  if (!l || !p) return [];
  const n = Math.max(l.topScores.length, p.topScores.length);
  const out: CompareRow[] = [];
  for (let i = 0; i < n; i += 1) out.push({ idx: i, prev: p.topScores[i], latest: l.topScores[i] });
  return out;
});

/** 运行记录里的分数按 dense / sparse / rrf 各前三名平铺。 */
function compareLabel(idx: number): string {
  const s = (['dense', 'sparse', 'rrf'] as const)[Math.floor(idx / 3)] ?? 'rrf';
  return `${t(`kbView.hit.strategies.${s}`)} ${(idx % 3) + 1}`;
}
function scoreText(v: number): string {
  return (Number(v) || 0).toFixed(3);
}
function fmtMaybe(v: number | undefined): string {
  return v === undefined ? '—' : scoreText(v);
}
function delta(r: CompareRow): number | null {
  return r.prev === undefined || r.latest === undefined ? null : r.latest - r.prev;
}
function deltaText(r: CompareRow): string {
  const d = delta(r);
  if (d === null) return '—';
  if (d === 0) return '±0.000';
  return `${d > 0 ? '↑' : '↓'} ${Math.abs(d).toFixed(3)}`;
}
function deltaClass(r: CompareRow): string {
  const d = delta(r);
  if (d === null || d === 0) return 'kbv-muted';
  return d > 0 ? 'kbv-up' : 'kbv-down';
}
function shortAt(at: string | undefined): string {
  return at ? at.replace('T', ' ').slice(5, 16) : '—';
}
</script>
