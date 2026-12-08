// Container: approved —
「待你决定」：左侧一个队列（改写按被改的记忆归组，其余四类有内容才出现），右侧当前这一项的决定卡；数据来自页面状态 via
props。
<template>
  <section class="mem-view mem-inbox" :aria-label="t('memoryPage.views.inbox')">
    <article class="mem-card">
      <header class="mem-card__h">
        <h2 class="mem-card__t">{{ t('memoryPage.inbox.title') }}</h2>
        <span class="mem-card__n mem-num">{{ total }}</span>
      </header>
      <div
        class="mem-card__b"
        role="listbox"
        tabindex="0"
        :aria-label="t('memoryPage.inbox.title')"
        @keydown="onQueueKey"
      >
        <p v-if="overview.errors.pendings" class="mem-inline-error" role="alert">
          {{ t('memoryPage.common.loadFailed', { msg: overview.errors.pendings }) }}
        </p>
        <template v-if="rewriteGroups.length">
          <div class="mem-lg__h">
            {{ t('memoryPage.inbox.rewrites') }}<span class="mem-num">{{ overview.pendingCount }}</span>
            <AppHintTip :text="t('memoryPage.inbox.rewritesTip')" />
          </div>
          <div
            v-for="g in rewriteGroups"
            :key="g.targetId"
            class="mem-q__i"
            :class="{ 'mem-q__i--on': selection === `rewrite:${g.targetId}` }"
            role="option"
            :aria-selected="selection === `rewrite:${g.targetId}`"
            @click="setSelection(`rewrite:${g.targetId}`)"
          >
            <span class="mem-q__t">{{ g.prior || g.items[0].proposed_body }}</span>
            <span class="mem-q__s">{{ groupSub(g) }}</span>
            <span class="mem-badge mem-num mem-q__n">{{ g.items.length }}</span>
          </div>
        </template>
        <template v-for="c in otherCategories" :key="c.key">
          <div
            v-if="c.count"
            class="mem-q__i"
            :class="{ 'mem-q__i--on': selection === c.key }"
            role="option"
            :aria-selected="selection === c.key"
            @click="setSelection(c.key)"
          >
            <span class="mem-q__t">{{ c.label }}</span>
            <span class="mem-q__s">{{ t('memoryPage.inbox.subUnknown', { n: c.count }) }}</span>
            <span class="mem-badge mem-num mem-q__n">{{ c.count }}</span>
          </div>
        </template>
        <p v-if="idleCategories.length" class="mem-q__idle">
          {{ t('memoryPage.inbox.othersIdle', { list: idleCategories.join('、') }) }}
        </p>
      </div>
    </article>

    <!-- 决定卡 -->
    <article v-if="!total" class="mem-card mem-card--detail">
      <div class="mem-card__b mem-empty mem-empty--center mem-empty--ok">
        <q-icon name="check_circle" size="28px" aria-hidden="true" />
        <p>{{ t('memoryPage.inbox.empty') }}</p>
        <p class="mem-muted">{{ t('memoryPage.inbox.emptyHint') }}</p>
      </div>
    </article>

    <article v-else-if="currentGroup" class="mem-card mem-card--detail">
      <header class="mem-card__h">
        <h2 class="mem-card__t">
          {{
            currentGroup.targetId.startsWith('new:') ? t('memoryPage.inbox.cardNew') : t('memoryPage.inbox.cardRewrite')
          }}
        </h2>
        <span v-if="currentFact" class="mem-tag mem-tag--warn">{{
          t(`memoryPage.kind.${kindKey(currentFact.fact_kind)}`)
        }}</span>
        <span class="mem-card__n">{{ t('memoryPage.inbox.proposals', { n: currentGroup.items.length }) }}</span>
        <span class="mem-card__sp" />
        <AppHintTip :text="t('memoryPage.inbox.keysTip')" :label="t('memoryPage.inbox.keysLabel')" />
      </header>
      <div class="mem-card__b mem-dc" tabindex="-1" @keydown="onCardKey">
        <div v-if="!currentGroup.targetId.startsWith('new:')" class="mem-dc__now">
          <div class="mem-dc__lab">
            {{ t('memoryPage.inbox.current') }}
            <span v-if="currentFact" class="mem-num">
              {{
                t('memoryPage.inbox.currentMeta', {
                  confidence: formatScore(currentFact.confidence),
                  used: currentFact.injected_count,
                  date: formatDay(currentFact.created_at),
                })
              }}
            </span>
          </div>
          <p>{{ currentFact?.statement || currentGroup.prior }}</p>
          <p
            v-if="currentFact && currentFact.agent_id && currentFact.agent_id !== page.selectedAgentId"
            class="mem-dc__owner"
          >
            {{ t('memoryPage.inbox.ownedBy', { name: agentLabel(currentFact.agent_id) }) }}
          </p>
        </div>

        <section>
          <h3 class="mem-sec__t">{{ t('memoryPage.inbox.proposed') }}</h3>
          <ol class="mem-pp">
            <li v-for="(p, idx) in visibleProposals" :key="p.id" class="mem-pp__r">
              <span class="mem-pp__k mem-num">{{ idx + 1 }}</span>
              <p class="mem-pp__x">
                <template v-if="verdictKey(p.verdict) === 'delete'">{{
                  t('memoryPage.inbox.proposedDelete')
                }}</template>
                <template v-else>
                  <template v-for="(piece, i) in diffAgainst(currentGroup.prior, p.proposed_body)" :key="i">
                    <mark v-if="piece.changed" class="mem-mark">{{ piece.text }}</mark>
                    <template v-else>{{ piece.text }}</template>
                  </template>
                </template>
              </p>
              <p class="mem-pp__s">
                <span v-if="p.source_kind">{{ t(`memoryPage.source.${sourceKey(p.source_kind)}`) }}</span>
                <span>{{ reasonText(p.adjudicator_reason) }}</span>
                <span v-if="switchedLanguage(currentGroup.prior, p.proposed_body)" class="mem-tag mem-tag--ai">
                  {{ t('memoryPage.inbox.langSwitch') }}
                  <q-tooltip max-width="280px">{{ t('memoryPage.inbox.langSwitchTip') }}</q-tooltip>
                </span>
                <span class="mem-num">{{ formatWhen(p.created_at * 1000) }}</span>
              </p>
              <span class="mem-pp__a">
                <q-btn
                  outline
                  dense
                  no-caps
                  size="sm"
                  :label="t('memoryPage.inbox.adopt')"
                  :loading="overview.deciding.includes(p.id)"
                  :disable="busy || !canDecide"
                  @click="adopt(currentGroup, p)"
                />
                <q-btn
                  flat
                  dense
                  no-caps
                  size="sm"
                  :label="t('memoryPage.inbox.keep')"
                  :disable="busy || !canDecide"
                  @click="decline(p)"
                />
              </span>
            </li>
          </ol>
          <q-btn
            v-if="currentGroup.items.length > PROPOSALS_SHOWN"
            flat
            dense
            no-caps
            size="sm"
            class="mem-pp__more"
            :label="
              expanded
                ? t('memoryPage.inbox.collapse')
                : t('memoryPage.inbox.expand', { n: currentGroup.items.length - PROPOSALS_SHOWN })
            "
            @click="expanded = !expanded"
          />
        </section>

        <p v-if="!canDecide" class="cap-note cap-note--info" role="note">
          <q-icon name="info" size="16px" aria-hidden="true" />
          <span class="cap-note__body">{{ t('memoryPage.inbox.needsNewBackend') }}</span>
        </p>
        <p class="mem-sr" aria-live="polite">{{ liveMessage }}</p>
      </div>
      <footer class="mem-dt__acts">
        <q-btn
          unelevated
          dense
          class="mem-btn"
          no-caps
          color="primary"
          icon="check"
          :label="t('memoryPage.inbox.keepAll')"
          :loading="busy"
          :disable="!canDecide"
          @click="keepAll(currentGroup)"
        />
        <q-btn
          outline
          dense
          class="mem-btn"
          no-caps
          icon="edit"
          :label="t('memoryPage.inbox.writeOwn')"
          :disable="!currentFact || busy || !canDecide"
          @click="writeOwn(currentGroup)"
        />
        <span class="mem-card__sp" />
        <q-toggle v-model="alwaysAllow" dense size="sm" :label="t('memoryPage.inbox.alwaysAllow')" />
        <AppHintTip :text="t('memoryPage.inbox.alwaysAllowTip')" />
      </footer>
    </article>

    <!-- 其他四类沿用原有的治理面板 -->
    <article v-else class="mem-card mem-card--detail mem-inbox__legacy">
      <div class="mem-card__b">
        <MemoryConflictPanel
          v-if="selection === 'conflict'"
          :rows="trust.conflictFacts"
          :loading="trust.loadingConflicts"
          :acting-id="trust.conflictActingId"
          @refresh="trust.loadConflictingFacts()"
          @open-fact="page.openFact($event.id)"
          @review="(fact, action) => trust.reviewConflictFact(fact, action)"
        />
        <MemoryPIIPanel
          v-else-if="selection === 'pii'"
          :rows="trust.piiFacts"
          :loading="trust.loadingPII"
          :acting-id="trust.piiActingId"
          @refresh="trust.loadPIIFacts()"
          @open-fact="page.openFact($event.id)"
          @review="(fact, action) => trust.reviewPIIFactRow(fact, action)"
        />
        <MemoryCascadePanel
          v-else-if="selection === 'cascade'"
          v-model:preview-open="trust.cascadePreviewOpen"
          :agent-id="agentId"
          :rows="trust.cascadeProposals"
          :loading="trust.loadingCascade"
          :acting-id="trust.cascadeActingId"
          :preview-loading="trust.loadingCascadePreview"
          :preview="trust.cascadePreviewData"
          :preview-proposal-id="trust.cascadePreviewProposalId"
          @refresh="trust.loadCascade()"
          @approve="trust.approveCascade($event)"
          @reject="trust.rejectCascade($event)"
          @preview="trust.previewCascade($event)"
          @confirm-preview="trust.confirmPreviewCascade($event)"
          @saga="trust.openSagaDrawer($event)"
          @retry="trust.retryCascade($event)"
          @compensate="trust.compensateCascade($event)"
        />
        <MemoryEvolutionReviewPanel
          v-else-if="selection === 'evolution'"
          :proposals="trust.evolutionProposals"
          :events="trust.evolutionEvents"
          :acting-id="trust.evolutionActingId"
          @approve="trust.reviewEvolutionProposal($event, 'approve')"
          @reject="trust.reviewEvolutionProposal($event, 'reject')"
          @revert="trust.revertEvolutionEvent($event)"
        />
      </div>
    </article>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import { useQuasar } from 'quasar';
import { useMemoryPageContext } from '../memoryPageContext';
import type { MemoryFact, MemoryFactBrief, MemoryFactPendingItem } from '../types';
import { kindKey, reasonKey, sourceKey, verdictKey } from '../memoryLabels';
import { diffAgainst, groupPendings, switchedLanguage, type PendingGroup } from '../memoryOverviewModel';
import { formatDay, formatScore, formatWhen } from '../memoryFormat';
import MemoryConflictPanel from '../MemoryConflictPanel.vue';
import MemoryPIIPanel from '../MemoryPIIPanel.vue';
import MemoryCascadePanel from '../MemoryCascadePanel.vue';
import MemoryEvolutionReviewPanel from '../MemoryEvolutionReviewPanel.vue';

const PROPOSALS_SHOWN = 4;

const page = useMemoryPageContext();
const overview = page.overview;
const trust = page.trust;
/** `rewrite:<目标记忆 id>` 或 conflict / pii / cascade / evolution */
const selection = computed({
  get: () => page.inboxSelection,
  set: (v: string) => {
    page.inboxSelection = v;
  },
});
const agentId = computed(() => page.selectedAgentId);

const { t } = useI18n();

const rewriteGroups = computed(() => groupPendings(overview.pendings));

const otherCategories = computed(() => [
  { key: 'conflict', label: t('memoryPage.inbox.conflict'), count: trust.conflictFacts.length },
  { key: 'pii', label: t('memoryPage.inbox.pii'), count: trust.piiFacts.length },
  { key: 'cascade', label: t('memoryPage.inbox.cascade'), count: trust.cascadeProposals.length },
  { key: 'evolution', label: t('memoryPage.inbox.evolution'), count: trust.evolutionProposals.length },
]);
const idleCategories = computed(() => otherCategories.value.filter((c) => !c.count).map((c) => c.label));

const queueKeys = computed(() => [
  ...rewriteGroups.value.map((g) => `rewrite:${g.targetId}`),
  ...otherCategories.value.filter((c) => c.count).map((c) => c.key),
]);
const total = computed(() => overview.pendingCount + otherCategories.value.reduce((n, c) => n + c.count, 0));

// 当前选中项不在队列里时（第一次进来、处理完一组）自动选第一项
watch(
  queueKeys,
  (keys) => {
    if (keys.length && !keys.includes(selection.value)) setSelection(keys[0]);
  },
  { immediate: true },
);

const currentGroup = computed<PendingGroup | null>(() => {
  if (!selection.value.startsWith('rewrite:')) return null;
  const id = selection.value.slice('rewrite:'.length);
  return rewriteGroups.value.find((g) => g.targetId === id) ?? null;
});
/** 被改的那条：后端带回的现状（P2）优先，其次本 Agent 已取回的生效事实。 */
const currentFact = computed<MemoryFactBrief | null>(() => {
  const g = currentGroup.value;
  if (!g || g.targetId.startsWith('new:')) return null;
  const brief = g.items.find((p) => p.target)?.target;
  if (brief) return brief;
  const f = overview.factById.get(g.targetId);
  return f
    ? {
        id: f.id,
        agent_id: f.agent_id,
        scope_type: f.scope_type,
        statement: f.statement,
        fact_kind: f.fact_kind,
        status: f.status,
        confidence: f.confidence,
        recalled_count: f.recalled_count,
        injected_count: f.injected_count,
        created_at: f.created_at,
      }
    : null;
});

function agentLabel(id: string): string {
  return page.agentOptions.find((o) => o.value === id)?.label ?? id;
}

// ——— 决定 ———
const $q = useQuasar();
/** 「这类改写以后不用问我」：开着时采纳用 approve_always（这个 Agent 的同类改写以后直接生效） */
const alwaysAllow = ref(false);
const busy = ref(false);
/** 后端是 P2 之后的版本才有「在本页决定」接口（概览带 totals 即可判断）；旧后端时按钮不可用并说明 */
const canDecide = computed(() => !!overview.totals);
const liveMessage = ref('');

function say(type: 'positive' | 'warning' | 'negative', message: string) {
  liveMessage.value = message;
  $q.notify({ type, message, timeout: type === 'positive' ? 1800 : 4000 });
}

async function run(task: () => Promise<string>) {
  if (busy.value) return;
  busy.value = true;
  try {
    const msg = await task();
    say('positive', msg);
  } catch (e) {
    say('negative', t('memoryPage.detail.failed', { msg: e instanceof Error ? e.message : String(e) }));
  } finally {
    busy.value = false;
    await Promise.all([overview.load(), page.library.load()]);
  }
}

/** 采纳一个提议：这一组其余提议改的是同一条，跟着作废。 */
function adopt(g: PendingGroup, p: MemoryFactPendingItem) {
  void run(async () => {
    const res = await overview.decide(p.id, alwaysAllow.value ? 'approve_always' : 'approve');
    const rest = g.items.filter((x) => x.id !== p.id);
    for (const o of rest) await overview.decide(o.id, 'deny', `superseded by ${p.id}`);
    if (res.replay_error) say('warning', t('memoryPage.inbox.replayFailed', { msg: res.replay_error }));
    if (!res.applied) return t('memoryPage.inbox.alreadyDecided');
    return rest.length ? t('memoryPage.inbox.adoptedRest', { n: rest.length }) : t('memoryPage.inbox.adopted');
  });
}

function decline(p: MemoryFactPendingItem) {
  void run(async () => {
    const res = await overview.decide(p.id, 'deny');
    return res.applied ? t('memoryPage.inbox.declined') : t('memoryPage.inbox.alreadyDecided');
  });
}

function keepAll(g: PendingGroup) {
  void run(async () => {
    for (const o of g.items) await overview.decide(o.id, 'deny', 'kept current value');
    return t('memoryPage.inbox.keptAll', { n: g.items.length });
  });
}

/** 自己写一条替换：改正被改的那条，存好后这一组提议都作废。 */
function writeOwn(g: PendingGroup) {
  const f = currentFact.value;
  if (!f) return;
  page.openRefine(
    {
      ...f,
      details_markdown: f.statement,
      tags_json: '[]',
    } as unknown as MemoryFact,
    async () => {
      await run(async () => {
        for (const o of g.items) await overview.decide(o.id, 'deny', 'replaced by a manual edit');
        return t('memoryPage.inbox.replacedOwn');
      });
    },
  );
}

/** 卡片里的快捷键：1–9 采纳第 n 个提议，N 全部保留，E 自己写 */
function onCardKey(e: KeyboardEvent) {
  const g = currentGroup.value;
  if (!g || busy.value || e.ctrlKey || e.metaKey || e.altKey) return;
  const target = e.target as HTMLElement | null;
  if (target?.closest('input, textarea')) return;
  if (['j', 'k', 'ArrowDown', 'ArrowUp'].includes(e.key)) {
    onQueueKey(e);
  } else if (/^[1-9]$/.test(e.key)) {
    const p = visibleProposals.value[Number(e.key) - 1];
    if (p) {
      e.preventDefault();
      adopt(g, p);
    }
  } else if (e.key === 'n' || e.key === 'N') {
    e.preventDefault();
    keepAll(g);
  } else if (e.key === 'e' || e.key === 'E') {
    e.preventDefault();
    writeOwn(g);
  }
}

const expanded = ref(false);
watch(
  () => selection.value,
  () => {
    expanded.value = false;
  },
);
const visibleProposals = computed(() => {
  const items = currentGroup.value?.items ?? [];
  return expanded.value ? items : items.slice(0, PROPOSALS_SHOWN);
});

function setSelection(v: string) {
  selection.value = v;
}

function groupSub(g: PendingGroup): string {
  const fact = overview.factById.get(g.targetId);
  return fact
    ? t('memoryPage.inbox.sub', { kind: t(`memoryPage.kind.${kindKey(fact.fact_kind)}`), n: fact.injected_count })
    : t('memoryPage.inbox.subUnknown', { n: g.items.length });
}

function reasonText(raw: string): string {
  const key = reasonKey(raw);
  return key === 'other' ? raw || '—' : t(`memoryPage.inbox.reason.${key}`);
}

function onQueueKey(e: KeyboardEvent) {
  const keys = queueKeys.value;
  if (!keys.length) return;
  const idx = keys.indexOf(selection.value);
  if (e.key === 'ArrowDown' || e.key === 'j') {
    e.preventDefault();
    setSelection(keys[Math.min(keys.length - 1, idx + 1)]);
  } else if (e.key === 'ArrowUp' || e.key === 'k') {
    e.preventDefault();
    setSelection(keys[Math.max(0, idx - 1)]);
  }
}
</script>
