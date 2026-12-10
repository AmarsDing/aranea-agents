<template>
  <!-- 治理视图里的四个子页（体检、收录、规约、编译）。原来是一个弹框的四个页签，
       2026-12-08 界面重设计后搬到页内，由左侧导航切换；逻辑没有变。 -->
  <div class="kb-gov-panels">
    <q-tab-panels :model-value="section" class="kb-lint-dialog__panels">
      <!-- 1. 体检与告警（E2 + D6） -->
      <q-tab-panel name="lint" class="q-pa-md">
        <!-- 全貌数字：一行六个 -->
        <div class="kbv-tiles kbv-tiles--6">
          <div class="kbv-tile">
            <div class="kbv-tile__k">{{ t('kbView.gov.lint.docs') }}</div>
            <div class="kbv-tile__v kbv-num">{{ fmtNum(lint?.total_docs) }}</div>
          </div>
          <div class="kbv-tile">
            <div class="kbv-tile__k">{{ t('kbView.gov.lint.chunks') }}</div>
            <div class="kbv-tile__v kbv-num">{{ fmtNum(chunkCount) }}</div>
          </div>
          <div class="kbv-tile">
            <div class="kbv-tile__k">
              {{ t('kbView.gov.lint.entities') }}
              <AppHintTip :text="t('kbView.gov.lint.entitiesTip')" />
            </div>
            <div class="kbv-tile__v kbv-num">{{ fmtNum(totals?.entities) }}</div>
          </div>
          <div class="kbv-tile" :class="{ 'kbv-tile--warn': (totals?.no_explicit ?? 0) > 0 }">
            <div class="kbv-tile__k">
              {{ t('kbView.gov.lint.noExplicit') }}
              <AppHintTip :text="t('kbView.gov.lint.noExplicitTip')" />
            </div>
            <div class="kbv-tile__v kbv-num">
              {{ fmtNum(totals?.no_explicit) }}<small v-if="noExplicitPct">{{ noExplicitPct }}</small>
            </div>
          </div>
          <div class="kbv-tile" :class="{ 'kbv-tile--warn': (health?.dangling_count ?? 0) > 0 }">
            <div class="kbv-tile__k">
              {{ t('kbView.gov.lint.dangling') }}
              <AppHintTip :text="t('kbView.gov.lint.danglingTip')" />
            </div>
            <div class="kbv-tile__v kbv-num">{{ fmtNum(health?.dangling_count) }}</div>
          </div>
          <div class="kbv-tile" :class="{ 'kbv-tile--err': pendingTotal > 0 }">
            <div class="kbv-tile__k">{{ t('kbView.gov.lint.pending') }}</div>
            <div class="kbv-tile__v kbv-num">{{ lint ? pendingTotal : '—' }}</div>
          </div>
        </div>

        <div v-if="lint" class="kb-lint-stats q-mt-sm">
          <div class="kb-lint-stat">
            <span class="kb-lint-stat__label">同步状态</span>
            <span class="kb-lint-stat__val" :data-state="lint.sync_state || 'active'">
              {{ syncStateLabel(lint.sync_state) }}
            </span>
          </div>
          <div class="kb-lint-stat">
            <span class="kb-lint-stat__label">甲 / 乙 / 丙档</span>
            <span class="kb-lint-stat__val kb-mono">
              {{ lint.tier_counts.alpha }} / {{ lint.tier_counts.beta }} / {{ lint.tier_counts.gamma }}
            </span>
          </div>
          <div class="kb-lint-stat">
            <span class="kb-lint-stat__label">失败 / 缺视觉</span>
            <span class="kb-lint-stat__val kb-mono"> {{ lint.error_docs }} / {{ lint.pending_vision_docs }} </span>
          </div>
          <div class="kb-lint-stat">
            <span class="kb-lint-stat__label">过期 / 孤儿 / 待审</span>
            <span class="kb-lint-stat__val kb-mono">
              {{ lint.stale_docs }} / {{ lint.orphan_docs }} / {{ lint.pending_proposals }}
            </span>
          </div>
        </div>

        <div v-if="lint?.vision_queue" class="kb-mono text-caption q-mt-sm" aria-live="polite">
          图片识别队列：排队 {{ lint.vision_queue.pending }} · 进行中 {{ lint.vision_queue.in_flight }} · 已完成
          {{ lint.vision_queue.done }} · 失败 {{ lint.vision_queue.failed }}
        </div>

        <div v-if="lint?.sync_error" class="kb-lint-alert q-mt-sm">
          <q-icon name="warning_amber" size="16px" />
          <span>{{ lint.sync_error }}</span>
        </div>

        <div class="row items-center q-gutter-xs q-mt-sm">
          <h4 class="kbv-sec__t kb-gov-issues__t">
            {{ t('kbView.gov.lint.issues') }}<span class="kbv-sec__n">{{ lint?.issues?.length ?? 0 }}</span>
          </h4>
          <q-btn
            v-if="(lint?.pending_vision_docs || 0) > 0"
            flat
            dense
            no-caps
            size="sm"
            icon="image_search"
            label="一键补处理图片"
            :loading="actionBusy"
            @click="onRetryVision"
          />
          <q-btn
            v-if="(lint?.pending_proposals || 0) > 0"
            flat
            dense
            no-caps
            size="sm"
            icon="done_all"
            label="批量忽略待审提案"
            :loading="actionBusy"
            @click="onBatchDismissProposals"
          />
          <q-space />
          <q-btn flat dense round size="sm" icon="refresh" aria-label="刷新" :loading="loading" @click="loadAll" />
        </div>

        <q-list v-if="lint?.issues?.length" dense separator class="kb-lint-list q-mt-sm">
          <q-item v-for="(item, idx) in lint.issues" :key="idx">
            <q-item-section avatar>
              <q-icon :name="issueIcon(item.kind)" size="16px" />
            </q-item-section>
            <q-item-section>
              <q-item-label class="kb-mono text-caption">{{ item.rel_path || item.doc_id }}</q-item-label>
              <q-item-label caption>{{ item.message }}</q-item-label>
            </q-item-section>
            <q-item-section v-if="item.doc_id" side>
              <q-btn flat dense size="xs" no-caps label="查看" @click="$emit('open-doc', item.doc_id)" />
            </q-item-section>
          </q-item>
        </q-list>
        <div v-else class="kb-lint-empty q-mt-md">当前无待处理异常项。</div>

        <!-- 关系构成：文档之间的连线从哪来 -->
        <div v-if="relTotal > 0" class="kb-gov-rel q-mt-md">
          <div class="kb-lint-field__label">
            <span>{{ t('kbView.gov.lint.relTitle') }}</span>
            <AppHintTip :text="t('kbView.gov.lint.relTip')" />
            <q-space />
            <span class="kbv-num kbv-muted">{{ t('kbView.gov.lint.relCount', { n: fmtNum(relTotal) }) }}</span>
          </div>
          <div class="kb-gov-rel__bar" role="img" :aria-label="relAria">
            <i class="kb-gov-rel__seg kb-gov-rel__seg--co" :style="{ flexGrow: totals?.co_occur ?? 0 }" />
            <i class="kb-gov-rel__seg kb-gov-rel__seg--ex" :style="{ flexGrow: totals?.explicit ?? 0 }" />
            <i class="kb-gov-rel__seg kb-gov-rel__seg--sem" :style="{ flexGrow: totals?.semantic ?? 0 }" />
          </div>
          <div class="kb-gov-rel__legend">
            <span>
              <i class="kbv-dot kb-gov-rel__dot--co" />{{ t('kbView.gov.lint.relCo') }}
              <b class="kbv-num">{{ fmtNum(totals?.co_occur) }}</b>
            </span>
            <span>
              <i class="kbv-dot kb-gov-rel__dot--ex" />{{ t('kbView.graph.rel.explicit') }}
              <b class="kbv-num">{{ fmtNum(totals?.explicit) }}</b>
            </span>
            <span>
              <i class="kbv-dot kb-gov-rel__dot--sem" />{{ t('kbView.graph.rel.semantic') }}
              <b class="kbv-num">{{ fmtNum(totals?.semantic) }}</b>
            </span>
          </div>
        </div>
      </q-tab-panel>

      <!-- 2. 收录规则与试算清理（A2/A3/E4） -->
      <q-tab-panel name="ingest" class="q-pa-md">
        <div class="kb-lint-form">
          <div class="kb-lint-field">
            <div class="kb-lint-field__label">
              <span>包含目录（每行一个相对前缀）</span>
              <q-btn flat dense round size="xs" icon="error_outline" class="app-hint-btn" aria-label="包含目录说明">
                <q-tooltip>留空表示收录整个根目录；填写如 docs 或 aranea-agents/docs 仅收录指定目录</q-tooltip>
              </q-btn>
            </div>
            <q-input v-model="includeDirsText" type="textarea" rows="2" dense outlined />
          </div>

          <div class="kb-lint-field">
            <div class="kb-lint-field__label">
              <span>额外排除目录（每行一个）</span>
              <q-btn flat dense round size="xs" icon="error_outline" class="app-hint-btn" aria-label="排除目录说明">
                <q-tooltip>已内置排除 temp、node_modules、bin、dist、logs、volumes、*.log 等</q-tooltip>
              </q-btn>
            </div>
            <q-input v-model="excludeDirsText" type="textarea" rows="2" dense outlined />
          </div>

          <div class="row items-center q-gutter-md q-mt-xs">
            <q-toggle v-model="respectGitignore" dense label="遵循 .gitignore" />
            <q-toggle v-model="enableImages" dense label="收录图片" />
            <q-toggle v-model="enableDataExts" dense label="收录数据类 (json/yaml/csv)" />
          </div>

          <div class="row items-center q-gutter-sm q-mt-md">
            <q-btn
              unelevated
              dense
              no-caps
              color="primary"
              label="保存规则"
              :loading="savingConfig"
              @click="onSaveConfig"
            />
            <q-btn
              flat
              dense
              no-caps
              icon="calculate"
              label="试算存量清理"
              :loading="pruning"
              @click="onPreviewPrune"
            />
            <q-btn
              v-if="prunePreview && prunePreview.remove_docs > 0"
              flat
              dense
              no-caps
              color="negative"
              icon="cleaning_services"
              :label="`确认清理 ${prunePreview.remove_docs} 篇镜像`"
              :loading="pruning"
              @click="onExecutePrune"
            />
          </div>

          <div v-if="prunePreview" class="kb-prune-box q-mt-md">
            <div class="kb-mono text-caption">
              试算结果：总计 {{ prunePreview.total_docs }} 篇 · 保留 {{ prunePreview.keep_docs }} 篇（{{
                prunePreview.keep_chunks
              }}
              块）· 将移除 {{ prunePreview.remove_docs }} 篇（{{ prunePreview.remove_chunks }} 块，不碰磁盘原文件）
            </div>
            <div v-if="prunePreview.remove_by_top_dir?.length" class="q-mt-xs">
              <div
                v-for="d in prunePreview.remove_by_top_dir.slice(0, 8)"
                :key="d.top_dir"
                class="kb-mono text-caption"
              >
                · {{ d.top_dir }}：{{ d.doc_count }} 篇 / {{ d.chunk_count }} 块
              </div>
            </div>
          </div>
        </div>
      </q-tab-panel>

      <!-- 3. 规约与编译流水（D1/D2/D7） -->
      <q-tab-panel name="wiki" class="q-pa-md">
        <div class="kb-lint-field">
          <div class="kb-lint-field__label">
            <span>知识库规约说明</span>
            <q-btn flat dense round size="xs" icon="error_outline" class="app-hint-btn" aria-label="规约说明">
              <q-tooltip>Agent 读写本库时会遵循此规约，定义收录范围、命名规则与更新方式</q-tooltip>
            </q-btn>
            <q-space />
            <q-btn
              unelevated
              dense
              no-caps
              size="sm"
              color="primary"
              label="保存规约"
              :loading="savingGuide"
              @click="onSaveGuide"
            />
          </div>
          <q-input v-model="guideText" type="textarea" rows="8" dense outlined class="kb-mono" />
        </div>

        <div class="kb-lint-field q-mt-md">
          <div class="kb-lint-field__label"><span>编译与变更流水（版本署名）</span></div>
          <q-list v-if="wikiLogs.length" dense separator class="kb-lint-list">
            <q-item v-for="lg in wikiLogs" :key="lg.id">
              <q-item-section>
                <q-item-label class="text-caption">{{ lg.summary }}</q-item-label>
                <q-item-label caption class="kb-mono">
                  {{ lg.created_at }} · {{ lg.actor_type }}/{{ lg.actor_id || 'system' }} · {{ lg.action }}
                </q-item-label>
              </q-item-section>
            </q-item>
          </q-list>
          <div v-else class="kb-lint-empty">暂无编译与变更记录。</div>
        </div>
      </q-tab-panel>
      <!-- 4. 知识编译（D3/D4，12-08）：手动发起、后台执行、进度轮询 -->
      <q-tab-panel name="compile" class="q-pa-md">
        <div class="kb-lint-form">
          <div class="row items-end q-col-gutter-sm">
            <div class="col">
              <div class="kb-lint-field__label">
                <span>编译范围（目录前缀）</span>
                <q-btn flat dense round size="xs" icon="error_outline" class="app-hint-btn" aria-label="编译范围说明">
                  <q-tooltip>
                    留空编译整库；填写如 aranea-agents/plan
                    只编译该目录。每篇原始资料生成一页来源摘要（要点、关键事实、涉及对象），并核对原文里的数字、日期、版本是否保留，写入「库名
                    · 知识编译」团队库，原始资料不改动。原文未变的篇目自动跳过。
                  </q-tooltip>
                </q-btn>
              </div>
              <q-input v-model="compilePrefix" dense outlined placeholder="整库" :disable="compileRunning" />
            </div>
            <div class="kb-compile-limit">
              <div class="kb-lint-field__label"><span>最多篇数</span></div>
              <q-input v-model.number="compileLimit" type="number" dense outlined :min="0" :disable="compileRunning" />
            </div>
          </div>
          <div class="row items-center q-gutter-sm q-mt-sm">
            <q-toggle v-model="compileForce" dense label="原文未变也重新编译" :disable="compileRunning" />
            <q-space />
            <q-btn
              v-if="!compileRunning"
              unelevated
              dense
              no-caps
              color="primary"
              icon="auto_stories"
              label="开始编译"
              :loading="compileStarting"
              @click="onStartCompile"
            />
            <q-btn
              v-else
              flat
              dense
              no-caps
              color="negative"
              icon="stop_circle"
              label="取消编译"
              @click="onCancelCompile"
            />
          </div>
        </div>

        <div v-if="compileJob" class="kb-compile-progress q-mt-md" aria-live="polite">
          <div class="row items-center q-gutter-sm">
            <span class="kb-compile-status" :data-state="compileJob.status">{{
              compileStatusLabel(compileJob.status)
            }}</span>
            <span class="text-caption">{{ compileJob.scope }}</span>
            <q-space />
            <span class="kb-mono text-caption">{{ compileProcessed }} / {{ compileJob.total }}</span>
          </div>
          <q-linear-progress :value="compileRatio" rounded size="8px" class="q-mt-xs" />
          <div class="kb-mono text-caption q-mt-xs">
            完成 {{ compileJob.done }} · 跳过 {{ compileJob.skipped }} · 失败 {{ compileJob.failed }} · 平均事实保留率
            {{ Math.round((compileJob.avg_pass_rate || 0) * 100) }}% · 补漏 {{ compileJob.repaired }} 篇<template
              v-if="compileJob.eta_seconds"
            >
              · 预计剩余 {{ formatEta(compileJob.eta_seconds) }}</template
            >
          </div>
          <div v-if="compileJob.current" class="text-caption q-mt-xs">
            正在编译：<span class="kb-mono">{{ compileJob.current }}</span>
          </div>
          <div v-if="compileJob.message" class="text-caption q-mt-xs">{{ compileJob.message }}</div>
          <div class="row items-center q-mt-sm">
            <span class="text-caption">编译结果写入「{{ compileJob.target_name }}」</span>
            <q-space />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="folder_open"
              label="打开编译库"
              @click="$emit('switch-vault', compileJob.target_collection_id)"
            />
          </div>
          <q-list v-if="compileJob.recent_errors?.length" dense separator class="kb-lint-list q-mt-sm">
            <q-item v-for="(err, idx) in compileJob.recent_errors" :key="idx">
              <q-item-section avatar><q-icon name="error_outline" size="16px" /></q-item-section>
              <q-item-section
                ><q-item-label caption class="kb-mono">{{ err }}</q-item-label></q-item-section
              >
            </q-item>
          </q-list>
        </div>
        <div v-else class="kb-lint-empty q-mt-md">本库还没有编译过。</div>
      </q-tab-panel>
    </q-tab-panels>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { Notify } from 'quasar';
import {
  batchResolveProposals,
  cancelCompileJob,
  getCompileJob,
  startCompileJob,
  executePrune,
  getCollectionGuide,
  getCollectionLint,
  getIngestConfig,
  listWikiLogs,
  previewPrune,
  retryPendingVision,
  updateCollectionGuide,
  updateIngestConfig,
  type CollectionLintReport,
  type CompileJob,
  type IngestConfig,
  type PrunePreviewResult,
  type WikiLogEntry,
} from '../../../features/knowledge/governanceApi';
import { useGovernanceTotals } from '../../../features/knowledge/useGovernanceExtras';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../common/AppHintTip.vue';

const props = defineProps<{
  collectionId: string;
  /** 当前显示哪个子页。 */
  section: 'lint' | 'ingest' | 'wiki' | 'compile';
  /** 治理视图当前可见（不可见时不拉数、停掉编译进度轮询）。 */
  active: boolean;
  /** 库的分段总数（库列表里已有，不用再查）。 */
  chunkCount?: number;
}>();

const emit = defineEmits<{
  'open-doc': [docId: string];
  'switch-vault': [collectionId: string];
  refreshed: [];
  /** 体检结果回来了：把待处理数报给外层（左侧导航上的数字）。 */
  'pending-count': [n: number];
}>();

// ── 全貌数字（2026-12-08）：关系构成和实体数来自拓扑接口，悬空链接来自健康接口；两者失败都不挡体检主流程。
const { t } = useI18n();
const { totals, health, load: loadTotals } = useGovernanceTotals(() => props.collectionId);

const fmtNum = (n: number | null | undefined) => (n == null || n < 0 ? '—' : n.toLocaleString('en-US'));
const pendingTotal = computed(() => {
  const l = lint.value;
  if (!l) return 0;
  const sync = l.sync_state === 'unreachable' || l.sync_state === 'error' ? 1 : 0;
  return sync + (l.error_docs || 0) + (l.pending_vision_docs || 0) + (l.pending_proposals || 0);
});
const noExplicitPct = computed(() => {
  const tt = totals.value;
  if (!tt || tt.no_explicit < 0 || !tt.docs) return '';
  return Math.round((tt.no_explicit / tt.docs) * 100) + '%';
});
const relTotal = computed(() => {
  const tt = totals.value;
  if (!tt || tt.co_occur < 0) return 0;
  return tt.co_occur + tt.explicit + tt.semantic;
});
const relAria = computed(() => {
  const tt = totals.value;
  return tt ? t('kbView.gov.lint.relAria', { co: tt.co_occur, ex: tt.explicit, sem: tt.semantic }) : '';
});

const loading = ref(false);
const actionBusy = ref(false);
const savingConfig = ref(false);
const pruning = ref(false);
const savingGuide = ref(false);

const lint = ref<CollectionLintReport | null>(null);
const prunePreview = ref<PrunePreviewResult | null>(null);
const guideText = ref('');
const wikiLogs = ref<WikiLogEntry[]>([]);

const includeDirsText = ref('');
const excludeDirsText = ref('');
const respectGitignore = ref(true);
const enableImages = ref(true);
const enableDataExts = ref(false);

// ── 知识编译（12-08）──
const compileJob = ref<CompileJob | null>(null);
const compilePrefix = ref('');
const compileLimit = ref<number | null>(20);
const compileForce = ref(false);
const compileStarting = ref(false);
const compileRunning = computed(() => compileJob.value?.status === 'running');
const compileProcessed = computed(() => {
  const j = compileJob.value;
  return j ? j.done + j.skipped + j.failed : 0;
});
const compileRatio = computed(() => {
  const j = compileJob.value;
  return j && j.total > 0 ? compileProcessed.value / j.total : 0;
});
let compileTimer: ReturnType<typeof setInterval> | null = null;

function stopCompilePolling() {
  if (compileTimer) {
    clearInterval(compileTimer);
    compileTimer = null;
  }
}

function startCompilePolling() {
  stopCompilePolling();
  compileTimer = setInterval(() => {
    void refreshCompileJob();
  }, 3000);
}

async function refreshCompileJob() {
  if (!props.collectionId) return;
  try {
    compileJob.value = await getCompileJob(props.collectionId);
  } catch {
    // 轮询失败静默：下一轮再试
  }
  if (!compileRunning.value) {
    stopCompilePolling();
    if (compileJob.value?.finished_at) {
      wikiLogs.value = await listWikiLogs(props.collectionId).catch(() => wikiLogs.value);
    }
  }
}

async function onStartCompile() {
  compileStarting.value = true;
  try {
    compileJob.value = await startCompileJob(props.collectionId, {
      path_prefix: compilePrefix.value.trim() || undefined,
      limit: compileLimit.value && compileLimit.value > 0 ? compileLimit.value : undefined,
      force: compileForce.value || undefined,
    });
    startCompilePolling();
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '发起编译失败' });
  } finally {
    compileStarting.value = false;
  }
}

async function onCancelCompile() {
  try {
    await cancelCompileJob(props.collectionId);
    await refreshCompileJob();
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '取消失败' });
  }
}

function compileStatusLabel(st: CompileJob['status']): string {
  switch (st) {
    case 'running':
      return '编译中';
    case 'done':
      return '已完成';
    case 'cancelled':
      return '已取消';
    default:
      return '失败';
  }
}

function formatEta(sec: number): string {
  if (sec < 60) return `${sec} 秒`;
  const m = Math.round(sec / 60);
  return m < 60 ? `${m} 分钟` : `${Math.floor(m / 60)} 小时 ${m % 60} 分钟`;
}

onBeforeUnmount(stopCompilePolling);

function buildConfigPayload(): IngestConfig {
  const splitLines = (s: string) =>
    s
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter(Boolean);
  return {
    include_dirs: splitLines(includeDirsText.value),
    exclude_dirs: splitLines(excludeDirsText.value),
    respect_gitignore: respectGitignore.value,
    enable_images: enableImages.value,
    enable_data_exts: enableDataExts.value,
  };
}

async function loadAll() {
  if (!props.collectionId) return;
  loading.value = true;
  try {
    const [l, cfgRes, g, logs] = await Promise.all([
      getCollectionLint(props.collectionId),
      getIngestConfig(props.collectionId),
      getCollectionGuide(props.collectionId),
      listWikiLogs(props.collectionId),
    ]);
    lint.value = l;
    compileJob.value = l.compile_job ?? null;
    if (compileRunning.value) startCompilePolling();
    includeDirsText.value = (cfgRes.config.include_dirs || []).join('\n');
    excludeDirsText.value = (cfgRes.config.exclude_dirs || []).join('\n');
    respectGitignore.value = cfgRes.config.respect_gitignore ?? true;
    enableImages.value = cfgRes.config.enable_images ?? true;
    enableDataExts.value = cfgRes.config.enable_data_exts ?? false;
    guideText.value = g;
    wikiLogs.value = logs;
    emit('pending-count', pendingTotal.value);
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '加载体检信息失败' });
  } finally {
    loading.value = false;
  }
}

watch(
  () => [props.active, props.collectionId],
  ([isActive]) => {
    if (isActive) {
      prunePreview.value = null;
      void loadAll();
      void loadTotals();
    } else {
      stopCompilePolling();
    }
  },
  { immediate: true },
);

async function onSaveConfig() {
  savingConfig.value = true;
  try {
    await updateIngestConfig(props.collectionId, buildConfigPayload());
    Notify.create({ type: 'positive', message: '收录规则已保存，将在下轮同步自动生效' });
    emit('refreshed');
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '保存失败' });
  } finally {
    savingConfig.value = false;
  }
}

async function onPreviewPrune() {
  pruning.value = true;
  try {
    prunePreview.value = await previewPrune(props.collectionId, buildConfigPayload());
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '试算失败' });
  } finally {
    pruning.value = false;
  }
}

async function onExecutePrune() {
  pruning.value = true;
  try {
    const res = await executePrune(props.collectionId, buildConfigPayload());
    Notify.create({
      type: 'positive',
      message: `已清理 ${res.deleted_docs} 篇镜像（残留校验：链接 ${res.orphan_links_count} / 引用 ${res.orphan_refs_count}）`,
    });
    prunePreview.value = null;
    await loadAll();
    emit('refreshed');
  } catch (e) {
    Notify.create({ type: 'negative', message: e instanceof Error ? e.message : '清理失败' });
  } finally {
    pruning.value = false;
  }
}

async function onRetryVision() {
  actionBusy.value = true;
  try {
    const res = await retryPendingVision(props.collectionId);
    Notify.create({ type: 'positive', message: `已将 ${res.reset_count} 篇图片文档加入补处理队列` });
    await loadAll();
  } finally {
    actionBusy.value = false;
  }
}

async function onBatchDismissProposals() {
  actionBusy.value = true;
  try {
    const res = await batchResolveProposals(props.collectionId, '', 'dismiss');
    Notify.create({ type: 'positive', message: `已批量处理 ${res.resolved_count} 条待审提案` });
    await loadAll();
    emit('refreshed');
  } finally {
    actionBusy.value = false;
  }
}

async function onSaveGuide() {
  savingGuide.value = true;
  try {
    await updateCollectionGuide(props.collectionId, guideText.value);
    Notify.create({ type: 'positive', message: '知识库规约已更新' });
    wikiLogs.value = await listWikiLogs(props.collectionId);
  } finally {
    savingGuide.value = false;
  }
}

function syncStateLabel(st?: string): string {
  switch (st) {
    case 'unreachable':
      return '目录不可达';
    case 'error':
      return '同步异常';
    case 'disabled':
      return '已停用';
    default:
      return '正常';
  }
}

function issueIcon(kind: string): string {
  switch (kind) {
    case 'pending_vision':
      return 'image_not_supported';
    case 'oversize':
      return 'unfold_more';
    case 'stale':
      return 'schedule';
    default:
      return 'error_outline';
  }
}
</script>

<style scoped lang="sass">
.kb-gov-issues__t
  margin: 0

.kb-gov-panels
  min-width: 0

.kb-lint-dialog__panels
  background: transparent

// 关系构成比例条：三段按条数分宽度，最小留 2px 让小的那两段也看得见
.kb-gov-rel
  padding: 10px 12px
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-bg)
  border: 1px solid var(--nt-border-0)

.kb-gov-rel__bar
  display: flex
  gap: 2px
  height: 10px
  border-radius: var(--nt-radius-pill)
  overflow: hidden

.kb-gov-rel__seg
  display: block
  min-width: 2px
  flex-basis: 0

.kb-gov-rel__seg--co, .kb-gov-rel__dot--co
  background: var(--nt-ai)

.kb-gov-rel__seg--ex, .kb-gov-rel__dot--ex
  background: var(--nt-info)

.kb-gov-rel__seg--sem, .kb-gov-rel__dot--sem
  background: var(--nt-run)

.kb-gov-rel__legend
  display: flex
  flex-wrap: wrap
  gap: 6px 20px
  margin-top: 8px
  font-size: 13px
  color: var(--nt-text-1)

  > span
    display: inline-flex
    align-items: center
    gap: 6px

.kb-lint-stats
  display: grid
  grid-template-columns: repeat(4, minmax(0, 1fr))
  gap: 8px

.kb-lint-stat
  padding: 10px 12px
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  border: 1px solid var(--nt-border-0)
  display: flex
  flex-direction: column
  gap: 4px

.kb-lint-stat__label
  font-size: 12px
  color: var(--nt-text-2)

.kb-lint-stat__val
  font-size: 14px
  font-weight: 600
  color: var(--nt-text-0)
  &[data-state='unreachable'], &[data-state='error']
    color: var(--nt-danger)

.kb-lint-alert
  display: flex
  align-items: center
  gap: 8px
  padding: 8px 12px
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  border: 1px solid var(--nt-warn)
  color: var(--nt-warn)
  font-size: 12px

.kb-lint-list
  max-height: 300px
  overflow-y: auto
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.kb-lint-empty
  font-size: 12px
  color: var(--nt-text-2)
  text-align: center
  padding: 16px

// 知识编译（12-08）
.kb-compile-limit
  width: 112px

.kb-compile-progress
  padding: 12px
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  border: 1px solid var(--nt-border-0)

.kb-compile-status
  font-size: 12px
  font-weight: 600
  color: var(--nt-text-1)
  &[data-state='running']
    color: var(--nt-accent)
  &[data-state='done']
    color: var(--nt-success)
  &[data-state='cancelled']
    color: var(--nt-warn)
  &[data-state='failed']
    color: var(--nt-danger)

.kb-lint-field
  display: flex
  flex-direction: column
  gap: 6px
  margin-bottom: 10px

.kb-lint-field__label
  display: flex
  align-items: center
  gap: 4px
  font-size: 13px
  font-weight: 500
  color: var(--nt-text-1)

.kb-prune-box
  padding: 10px 12px
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-1)

.kb-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>
