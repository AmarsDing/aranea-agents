// Container: approved — 记忆页「概览」：链路条 + 画像（P1 按类型汇总）+ 待你决定预览 + 最近变化 +
用量；数据来自页面状态 via props。
<template>
  <section class="mem-view mem-ov-view" :aria-label="t('memoryPage.views.overview')">
    <!-- 链路条：左四格是沉淀顺序，右三格是要留意的数 -->
    <div class="mem-chain" role="group" :aria-label="t('memoryPage.chain.label')">
      <div
        v-for="cell in chainCells"
        :key="cell.key"
        class="mem-chain__s"
        :class="{
          'mem-chain__s--flow': cell.flow,
          'mem-chain__s--warn': cell.warn,
          'mem-chain__s--gap': cell.gapBefore,
        }"
      >
        <!-- 整格可点：透明按钮铺满格子，说明图标浮在它上面 -->
        <button
          type="button"
          class="mem-chain__hit"
          :aria-label="`${cell.label} ${cell.value} ${cell.unit}`"
          @click="page.goTo(cell.go)"
        />
        <span class="mem-chain__l">
          {{ cell.label }}
          <AppHintTip v-if="cell.tip" class="mem-chain__tip" :text="cell.tip" :label="cell.label" />
        </span>
        <span class="mem-chain__v">
          <b class="mem-num">{{ cell.value }}</b>
          <span class="mem-chain__u">{{ cell.unit }}</span>
          <span v-if="cell.delta" class="mem-chain__d">{{ cell.delta }}</span>
        </span>
      </div>
    </div>

    <div class="mem-ov">
      <!-- 画像：有画像卡和场景时按场景主题列要点；没有时按类型列生效事实 -->
      <article class="mem-card">
        <header class="mem-card__h">
          <h2 class="mem-card__t">
            {{
              page.selectedAgentName
                ? t('memoryPage.profile.title', { name: page.selectedAgentName })
                : t('memoryPage.profile.titleFallback')
            }}
          </h2>
          <span class="mem-card__n">
            {{
              card
                ? t('memoryPage.profile.cardMeta', { v: card.version, n: card.fact_count })
                : t('memoryPage.profile.byKind', { n: overview.activeTotal })
            }}
          </span>
          <AppHintTip :text="usingScenes ? t('memoryPage.profile.tipScenes') : t('memoryPage.profile.tip')" />
          <span class="mem-card__sp" />
          <q-btn
            v-if="card"
            flat
            dense
            no-caps
            size="sm"
            icon="visibility"
            :label="t('memoryPage.profile.showRaw')"
            @click="rawOpen = true"
          />
        </header>
        <div class="mem-card__b mem-pf">
          <p v-if="overview.errors.facts" class="mem-inline-error" role="alert">
            {{ t('memoryPage.common.loadFailed', { msg: overview.errors.facts }) }}
          </p>
          <p v-else-if="!profileGroups.length && !overview.loading" class="mem-empty">
            {{ t('memoryPage.profile.empty') }}
          </p>
          <div v-for="g in profileGroups" :key="g.key" class="mem-pf__g">
            <h3 class="mem-pf__gt">
              <span class="mem-dot" :class="`mem-dot--${g.tone}`" aria-hidden="true" />
              {{ g.title }}
              <span class="mem-num mem-pf__gn">{{ g.rows.length }}</span>
            </h3>
            <div v-for="row in g.rows.slice(0, PROFILE_ROWS_PER_GROUP)" :key="row.key" class="mem-pf__r">
              <p class="mem-pf__x">
                {{ row.text }}
                <button
                  v-if="row.factId && pendingByTarget.get(row.factId)"
                  type="button"
                  class="mem-pf__flag"
                  @click="page.openPending(row.factId)"
                >
                  <q-icon name="warning_amber" size="14px" aria-hidden="true" />
                  {{ t('memoryPage.profile.pendingFlag', { n: pendingByTarget.get(row.factId) }) }}
                </button>
              </p>
              <div class="mem-pf__m">
                <span v-if="row.newToday" class="mem-tag mem-tag--ok">{{ t('memoryPage.profile.newToday') }}</span>
                <span v-else-if="row.used !== null" class="mem-pf__used">
                  {{ row.used ? t('memoryPage.profile.used', { n: row.used }) : t('memoryPage.profile.neverUsed') }}
                </span>
                <span class="mem-pf__a">
                  <q-btn
                    v-if="row.fact"
                    flat
                    dense
                    round
                    size="sm"
                    icon="edit"
                    :aria-label="t('memoryPage.profile.refine')"
                    @click="row.fact && page.openRefine(row.fact)"
                  >
                    <q-tooltip>{{
                      usingScenes ? t('memoryPage.profile.refineSource') : t('memoryPage.profile.refine')
                    }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    v-if="row.factId"
                    flat
                    dense
                    round
                    size="sm"
                    icon="east"
                    :aria-label="t('memoryPage.profile.open')"
                    @click="page.openFact(row.factId)"
                  >
                    <q-tooltip>{{ t('memoryPage.profile.open') }}</q-tooltip>
                  </q-btn>
                  <q-btn
                    v-if="row.fact"
                    flat
                    dense
                    round
                    size="sm"
                    icon="delete_outline"
                    :aria-label="t('memoryPage.profile.forget')"
                    @click="row.fact && page.forget(row.fact)"
                  >
                    <q-tooltip>{{ t('memoryPage.profile.forget') }}</q-tooltip>
                  </q-btn>
                </span>
              </div>
            </div>
            <button
              v-if="g.rows.length > PROFILE_ROWS_PER_GROUP && g.kind"
              type="button"
              class="mem-link mem-pf__more"
              @click="g.kind && page.openKind(g.kind)"
            >
              {{ t('memoryPage.profile.moreInLibrary', { n: g.rows.length }) }}
            </button>
          </div>
        </div>
      </article>

      <div class="mem-ov__side">
        <!-- 待你决定 -->
        <article class="mem-card mem-card--auto">
          <header class="mem-card__h">
            <h2 class="mem-card__t">{{ t('memoryPage.inboxPreview.title') }}</h2>
            <span v-if="page.inboxCount" class="mem-badge mem-num">{{ page.inboxCount }}</span>
            <AppHintTip :text="t('memoryPage.inboxPreview.tip')" />
            <span class="mem-card__sp" />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon-right="east"
              :label="t('memoryPage.inboxPreview.all')"
              @click="page.goTo('inbox')"
            />
          </header>
          <div class="mem-card__b mem-dq">
            <p v-if="overview.errors.pendings" class="mem-inline-error" role="alert">
              {{ t('memoryPage.common.loadFailed', { msg: overview.errors.pendings }) }}
            </p>
            <p v-else-if="!page.inboxCount" class="mem-empty mem-empty--ok">
              <q-icon name="check_circle" size="16px" aria-hidden="true" />{{ t('memoryPage.inboxPreview.empty') }}
            </p>
            <div v-for="g in pendingGroups.slice(0, 3)" :key="g.targetId" class="mem-dq__i">
              <div class="mem-dq__t" :title="g.prior || g.items[0].proposed_body">
                {{ g.targetId.startsWith('new:') ? g.items[0].proposed_body : g.prior }}
              </div>
              <div class="mem-dq__s">
                {{
                  t(
                    g.targetId.startsWith('new:')
                      ? 'memoryPage.inboxPreview.groupSubNew'
                      : 'memoryPage.inboxPreview.groupSub',
                    {
                      n: g.items.length,
                      time: formatWhen(g.latest * 1000),
                    },
                  )
                }}
              </div>
              <div class="mem-dq__n">
                <q-btn
                  outline
                  dense
                  no-caps
                  size="sm"
                  :label="t('memoryPage.inboxPreview.go')"
                  @click="page.openPending(g.targetId)"
                />
              </div>
            </div>
          </div>
        </article>

        <!-- 最近变化 -->
        <article class="mem-card">
          <header class="mem-card__h">
            <h2 class="mem-card__t">{{ t('memoryPage.changes.title') }}</h2>
            <AppHintTip :text="t('memoryPage.changes.tip')" />
          </header>
          <div class="mem-card__b">
            <div class="mem-chips" role="group" :aria-label="t('memoryPage.changes.title')">
              <button
                v-for="c in changeChips"
                :key="c.value"
                type="button"
                class="mem-chip"
                :aria-pressed="changeFilter === c.value"
                @click="changeFilter = c.value"
              >
                {{ c.label }}<span v-if="c.value !== 'all'" class="mem-num mem-chip__n">{{ c.count }}</span>
              </button>
            </div>
            <p v-if="overview.errors.overview" class="mem-inline-error" role="alert">
              {{ t('memoryPage.common.loadFailed', { msg: overview.errors.overview }) }}
            </p>
            <p v-else-if="!visibleChanges.length" class="mem-empty">{{ t('memoryPage.changes.empty') }}</p>
            <div v-for="(c, i) in visibleChanges" :key="`${c.ts}-${i}`" class="mem-cg__r">
              <span class="mem-cg__time mem-num">{{ formatWhen(c.ts) }}</span>
              <span class="mem-cg__v" :class="`mem-cg__v--${c.kind}`">{{ t(`memoryPage.changes.${c.kind}`) }}</span>
              <span class="mem-cg__x">
                <span class="mem-cg__text">{{ c.text }}</span>
                <small v-if="changeNote(c)">{{ changeNote(c) }}</small>
              </span>
            </div>
          </div>
        </article>

        <!-- 用上了吗 -->
        <article class="mem-card mem-card--auto">
          <header class="mem-card__h">
            <h2 class="mem-card__t">{{ t('memoryPage.usage.title') }}</h2>
            <AppHintTip :text="t('memoryPage.usage.tip')" />
            <span class="mem-card__sp" />
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon-right="east"
              :label="t('memoryPage.usage.tryRecall')"
              @click="page.goTo('recall')"
            />
          </header>
          <div class="mem-use">
            <div class="mem-use__c">
              <b class="mem-num">{{ formatCount(usage.recalled) }}</b
              ><span>{{ t('memoryPage.usage.recalled') }}</span>
            </div>
            <div class="mem-use__c">
              <b class="mem-num">{{ formatCount(usage.injected) }}</b
              ><span>{{ t('memoryPage.usage.injected') }}</span>
            </div>
            <div class="mem-use__c" :class="{ 'mem-use__c--zero': !usage.cited }">
              <b class="mem-num">{{ formatCount(usage.cited) }}</b
              ><span>{{ t('memoryPage.usage.cited') }}</span>
            </div>
            <p class="mem-use__note">
              {{ t('memoryPage.usage.note', { total: usage.facts, used: usage.usedFacts, unused: usage.unusedFacts }) }}
              <template v-if="!usage.cited">{{ t('memoryPage.usage.citedNote') }}</template>
            </p>
          </div>
        </article>
      </div>
    </div>

    <AppDialog v-model="rawOpen" :title="t('memoryPage.profile.rawTitle')" size="md">
      <p class="mem-muted mem-raw__meta">
        {{ card ? t('memoryPage.profile.rawMeta', { v: card.version, time: formatWhen(card.updated_at) }) : '' }}
      </p>
      <pre class="mem-quote mem-raw">{{ card?.content }}</pre>
    </AppDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import AppDialog from '../../../components/common/AppDialog.vue';
import { useMemoryPageContext } from '../memoryPageContext';
import type { MemoryFact } from '../types';
import { kindTone } from '../memoryLabels';
import {
  buildChangeFeed,
  groupFactsByKind,
  groupPendings,
  summarizeUsage,
  type MemoryChangeItem,
  type MemoryChangeKind,
} from '../memoryOverviewModel';
import { formatCount, formatWhen, isToday } from '../memoryFormat';

const PROFILE_ROWS_PER_GROUP = 6;

const page = useMemoryPageContext();
const overview = page.overview;

const { t, te } = useI18n();

const rawOpen = ref(false);
const card = computed(() => overview.profile.cards[0] ?? null);
const usingScenes = computed(() => overview.profile.scenes.some((sc) => sc.bullets.length));

type ProfileRow = {
  key: string;
  text: string;
  factId: string;
  fact: MemoryFact | null;
  newToday: boolean;
  /** 用到次数；来源记忆不在本 Agent 的生效列表里时为 null */
  used: number | null;
};
type ProfileGroup = { key: string; title: string; tone: number; rows: ProfileRow[]; kind?: string };

function sceneTitle(topic: string): string {
  const key = `memoryPage.scene.${topic}`;
  return te(key) ? t(key) : topic.replace(/_/g, ' ');
}

const profileGroups = computed<ProfileGroup[]>(() => {
  if (usingScenes.value) {
    return overview.profile.scenes
      .filter((sc) => sc.bullets.length)
      .map((sc, i) => ({
        key: sc.scene_id,
        title: sceneTitle(sc.topic),
        tone: (i % 6) + 1,
        rows: sc.bullets.map((b, j) => {
          const fact = overview.factById.get(b.source_fact_id) ?? null;
          return {
            key: `${sc.scene_id}-${j}`,
            text: b.text,
            factId: b.source_fact_id,
            fact,
            newToday: isToday(b.recorded_at),
            used: fact ? fact.injected_count : null,
          };
        }),
      }));
  }
  return groupFactsByKind(overview.activeFacts).map((g) => ({
    key: g.key,
    title: t(`memoryPage.kind.${g.key}`),
    tone: kindTone(g.key),
    kind: g.items[0]?.fact_kind,
    rows: g.items.map((f) => ({
      key: f.id,
      text: f.statement,
      factId: f.id,
      fact: f,
      newToday: isToday(f.created_at),
      used: f.injected_count,
    })),
  }));
});
const pendingGroups = computed(() => groupPendings(overview.pendings));
const pendingByTarget = computed(() => new Map(pendingGroups.value.map((g) => [g.targetId, g.items.length])));
/** 用量：后端合计（P2）优先；旧后端退回按已取回的生效事实求和。 */
const usage = computed(() => {
  const tt = overview.totals;
  if (!tt) return summarizeUsage(overview.activeFacts);
  const facts = tt.facts_used + tt.facts_never_used;
  return {
    facts,
    recalled: tt.recalled_total,
    injected: tt.injected_total,
    cited: tt.cited_total,
    usedFacts: tt.facts_used,
    unusedFacts: tt.facts_never_used,
  };
});

function layer(key: string) {
  return overview.overview?.layers.find((l) => l.layer === key);
}

function headline(key: string): Record<string, unknown> {
  try {
    const parsed = JSON.parse(layer(key)?.headline_json || '{}') as unknown;
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

const dash = computed(() => t('memoryPage.common.dash'));

const chainCells = computed(() => {
  const l2 = layer('L2');
  const l3 = layer('L3');
  const l4 = layer('L4');
  const relations = Number(headline('L4').relation_count ?? 0);
  const today = (n?: number) => (n ? t('memoryPage.common.today', { n }) : '');
  return [
    {
      key: 'evidence',
      label: t('memoryPage.chain.evidence'),
      tip: overview.totals
        ? t('memoryPage.chain.evidenceTip')
        : `${t('memoryPage.chain.evidenceTip')} ${t('memoryPage.common.unknownApi')}`,
      value: overview.totals ? formatCount(overview.totals.evidence_chunks) : dash.value,
      unit: t('memoryPage.chain.evidenceUnit'),
      delta: today(overview.totals?.evidence_today),
      go: 'recall',
      flow: true,
    },
    {
      key: 'episodes',
      label: t('memoryPage.chain.episodes'),
      tip: t('memoryPage.chain.episodesTip'),
      value: l2 ? formatCount(l2.item_count) : dash.value,
      unit: t('memoryPage.chain.episodesUnit'),
      delta: today(l2?.today_added),
      go: 'library-timeline',
      flow: true,
    },
    {
      key: 'facts',
      label: t('memoryPage.chain.facts'),
      tip: t('memoryPage.chain.factsTip'),
      value: formatCount(overview.activeTotal),
      unit: t('memoryPage.chain.factsUnit'),
      delta: today(l3?.today_added),
      go: 'library',
      flow: true,
    },
    {
      key: 'profile',
      label: t('memoryPage.chain.profile'),
      tip: overview.totals
        ? t('memoryPage.chain.profileTip')
        : `${t('memoryPage.chain.profileTip')} ${t('memoryPage.common.unknownApi')}`,
      value: overview.totals?.profile_version
        ? t('memoryPage.chain.profileVersion', { v: overview.totals.profile_version })
        : dash.value,
      unit: '',
      go: 'overview',
      flow: true,
    },
    {
      key: 'inbox',
      label: t('memoryPage.chain.inbox'),
      value: formatCount(page.inboxCount),
      unit: t('memoryPage.chain.inboxUnit'),
      go: 'inbox',
      warn: page.inboxCount > 0,
      gapBefore: true,
    },
    {
      key: 'used',
      label: t('memoryPage.chain.used'),
      tip: t('memoryPage.chain.usedTip'),
      value: formatCount(usage.value.injected),
      unit: t('memoryPage.chain.usedUnit'),
      go: 'recall',
    },
    {
      key: 'entities',
      label: t('memoryPage.chain.entities'),
      tip: t('memoryPage.chain.entitiesTip'),
      value: l4 ? formatCount(l4.item_count) : dash.value,
      unit: t('memoryPage.chain.entitiesUnit', { r: relations }),
      go: 'library-graph',
    },
  ] as Array<{
    key: string;
    label: string;
    tip?: string;
    value: string;
    unit: string;
    delta?: string;
    go: string;
    flow?: boolean;
    warn?: boolean;
    gapBefore?: boolean;
  }>;
});

type ChangeFilter = 'all' | MemoryChangeKind;
const changeFilter = ref<ChangeFilter>('all');
const changes = computed(() =>
  buildChangeFeed(overview.overview?.activity_feed ?? [], overview.pendings, 60, overview.writeLog),
);
const changeChips = computed(() => {
  // 有写入流水时能分出合并和没记
  const kinds: MemoryChangeKind[] = overview.writeLog.length
    ? ['remember', 'merge', 'hold', 'skip', 'inject']
    : ['remember', 'hold', 'inject', 'episode'];
  return [
    { value: 'all' as ChangeFilter, label: t('memoryPage.changes.all'), count: changes.value.length },
    ...kinds.map((k) => ({
      value: k as ChangeFilter,
      label: t(`memoryPage.changes.${k}`),
      count: changes.value.filter((c) => c.kind === k).length,
    })),
  ];
});
const visibleChanges = computed(() =>
  changeFilter.value === 'all' ? changes.value : changes.value.filter((c) => c.kind === changeFilter.value),
);

/** 变化的补充说明：搁置写旧值或原因，没记写原因，合并写「并入已有的一条」。 */
function changeNote(c: MemoryChangeItem): string {
  if (c.kind === 'hold' && c.detail) return t('memoryPage.changes.holdDetail', { prior: clip(c.detail, 40) });
  if (c.kind === 'merge') return t('memoryPage.changes.mergeNote');
  if (c.reason && (c.kind === 'hold' || c.kind === 'skip')) {
    const key = `memoryPage.changes.reason.${c.reason}`;
    return te(key) ? t(key) : c.reason;
  }
  return '';
}

function clip(text: string, max = 24): string {
  const s = (text || '').trim();
  return s.length > max ? `${s.slice(0, max)}…` : s;
}
</script>
