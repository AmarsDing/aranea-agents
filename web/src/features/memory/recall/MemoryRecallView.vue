// Container: approved —
「回想」：左边问一句看会想起什么（分数构成条），右边最近几轮上下文的构成与任务记忆；数据来自页面状态与
useMemoryRecallTester。
<template>
  <section class="mem-view mem-recall" :aria-label="t('memoryPage.views.recall')">
    <!-- 左：试一下回想 -->
    <article class="mem-card">
      <header class="mem-card__h">
        <h2 class="mem-card__t">{{ t('memoryPage.recall.askTitle') }}</h2>
        <AppHintTip :text="t('memoryPage.recall.askTip')" />
      </header>
      <div class="mem-card__b">
        <form class="mem-ask" @submit.prevent="run">
          <q-input
            v-model="query"
            class="mem-ask__in"
            dense
            outlined
            clearable
            :placeholder="t('memoryPage.recall.placeholder')"
            :aria-label="t('memoryPage.recall.askTitle')"
          >
            <template #prepend><q-icon name="search" size="18px" /></template>
          </q-input>
          <q-select
            v-model="withSession"
            class="mem-ask__sess"
            dense
            outlined
            emit-value
            map-options
            options-dense
            :options="sessionOptions"
            :aria-label="t('memoryPage.recall.sessionLabel')"
          />
          <q-btn
            type="submit"
            unelevated
            no-caps
            color="primary"
            :label="t('memoryPage.recall.run')"
            :loading="tester.loadingDebug.value"
            :disable="!query?.trim() || !page.selectedAgentId"
          />
        </form>

        <p v-if="tester.error.value" class="mem-inline-error" role="alert">{{ tester.error.value }}</p>
        <p v-else-if="!ran" class="mem-empty">{{ t('memoryPage.recall.idle') }}</p>
        <p v-else-if="!tester.l3Hits.value.length && !tester.l2Hits.value.length" class="mem-empty">
          {{ t('memoryPage.recall.noHits') }}
        </p>

        <template v-if="ran && tester.l3Hits.value.length">
          <h3 class="mem-rs__h">
            {{ t('memoryPage.recall.factsSection') }}
            <span>{{ t('memoryPage.recall.factsMeta', { n: tester.l3Hits.value.length }) }}</span>
            <AppHintTip v-if="!tester.l3Scored.value" :text="t('memoryPage.recall.lexicalOnlyTip')" />
          </h3>
          <!-- 有分项分数时画构成条；没有（只按词面排序）时只标名次，不画空条 -->
          <div v-if="tester.l3Scored.value" class="mem-legend" aria-hidden="true">
            <span v-for="(k, i) in SCORE_PARTS" :key="k"
              ><i :class="`mem-c${i + 1}`" />{{ t(`memoryPage.recall.legend.${k}`) }}</span
            >
          </div>
          <template v-if="!tester.l3Scored.value">
            <div v-for="(h, i) in tester.l3Hits.value" :key="h.id" class="mem-hit mem-hit--rank" :title="hitText(h)">
              <span class="mem-hit__x">{{ hitText(h) }}</span>
              <span class="mem-hit__t mem-num">{{ t('memoryPage.recall.rank', { n: i + 1 }) }}</span>
            </div>
          </template>
          <div
            v-for="h in tester.l3Scored.value ? tester.l3Hits.value : []"
            :key="h.id"
            class="mem-hit"
            :title="hitText(h)"
          >
            <span class="mem-hit__x">{{ hitText(h) }}</span>
            <span class="mem-hit__b" :aria-label="formatScore(h.scores.total)">
              <i
                v-for="p in scoreParts(h.scores)"
                :key="p.key"
                :class="`mem-c${SCORE_PARTS.indexOf(p.key) + 1}`"
                :style="{ width: `${p.pct}%` }"
              />
            </span>
            <span class="mem-hit__t mem-num">{{ formatScore(h.scores.total) }}</span>
          </div>
        </template>

        <template v-if="ran && tester.evidenceHits.value.length">
          <h3 class="mem-rs__h">
            {{ t('memoryPage.recall.evidenceSection') }}
            <span>{{ t('memoryPage.recall.evidenceMeta', { n: tester.evidenceHits.value.length }) }}</span>
          </h3>
          <div v-for="c in tester.evidenceHits.value" :key="c.id" class="mem-hit mem-hit--rank" :title="c.content">
            <span class="mem-hit__x">
              <span class="mem-muted mem-num">{{ formatWhen(c.said_at) }}</span>
              {{ c.role === 'user' ? t('memoryPage.detail.saidByYou') : t('memoryPage.detail.saidByAssistant') }}：{{
                c.content
              }}
            </span>
            <span class="mem-hit__t mem-num">{{ formatScore(c.score) }}</span>
          </div>
        </template>

        <template v-if="ran && tester.l2Hits.value.length">
          <h3 class="mem-rs__h">
            {{ t('memoryPage.recall.episodesSection') }}
            <span>{{ t('memoryPage.recall.episodesMeta', { n: tester.l2Hits.value.length }) }}</span>
          </h3>
          <div v-for="h in tester.l2Hits.value" :key="h.id" class="mem-hit" :title="hitText(h)">
            <span class="mem-hit__x">{{ hitText(h) }}</span>
            <span class="mem-hit__b">
              <i
                v-for="p in scoreParts(h.scores)"
                :key="p.key"
                :class="`mem-c${SCORE_PARTS.indexOf(p.key) + 1}`"
                :style="{ width: `${p.pct}%` }"
              />
            </span>
            <span class="mem-hit__t mem-num">{{ formatScore(h.scores.total) }}</span>
          </div>
        </template>
      </div>
    </article>

    <!-- 右：最近几轮实际带了什么 -->
    <article class="mem-card">
      <header class="mem-card__h">
        <h2 class="mem-card__t">{{ t('memoryPage.recall.ctxTitle') }}</h2>
        <AppHintTip :text="t('memoryPage.recall.ctxTip')" />
        <span class="mem-card__sp" />
        <q-select
          v-model="page.selectedSessionId"
          class="mem-ctx__sess"
          dense
          borderless
          emit-value
          map-options
          options-dense
          :options="sessionPickOptions"
          :aria-label="t('memoryPage.recall.sessionLabel')"
        />
      </header>
      <div class="mem-card__b">
        <p v-if="!page.selectedSessionId" class="mem-empty">{{ t('memoryPage.recall.ctxPickSession') }}</p>
        <p v-else-if="!sm.loadingSnapshots && !snapshots.length" class="mem-empty">
          {{ t('memoryPage.recall.ctxNone') }}
        </p>

        <div v-if="current" class="mem-ctx">
          <div class="mem-ctx__top">
            <b class="mem-num">{{ formatCount(current.prompt_token_actual || current.prompt_token_estimate) }}</b>
            <span class="mem-muted">
              {{
                t('memoryPage.recall.ctxUsage', {
                  budget: formatCount(current.context_window_tokens || current.budget_tokens),
                  pct: Math.round((current.used_ratio || 0) * 100),
                })
              }}
            </span>
            <span class="mem-tag" :class="current.truncated_message_count ? 'mem-tag--warn' : 'mem-tag--ok'">
              {{
                current.truncated_message_count
                  ? t('memoryPage.recall.ctxTruncated', { n: current.truncated_message_count })
                  : t('memoryPage.recall.ctxIntact')
              }}
            </span>
            <span class="mem-muted mem-num">{{ current.model }} · {{ formatWhen(current.created_at) }}</span>
          </div>
          <div class="mem-stack" aria-hidden="true">
            <i v-for="s in currentSegs" :key="s.key" :class="`mem-seg--${s.key}`" :style="{ width: `${s.pct}%` }" />
          </div>
          <div v-for="s in currentSegs" :key="s.key" class="mem-ctx__l">
            <i :class="`mem-seg--${s.key}`" aria-hidden="true" />
            <span>
              {{ t(`memoryPage.recall.seg.${s.key}`) }}
              <small v-if="s.facts" class="mem-muted">{{ t('memoryPage.common.items', { n: s.facts }) }}</small>
            </span>
            <span class="mem-num">{{ formatCount(s.tokens) }}</span>
            <span class="mem-num mem-muted">{{ Math.round(s.pct) }}%</span>
          </div>
          <!-- 这一轮带进上下文的记忆（P3：快照 metadata 里的事实 id） -->
          <div v-if="injected.length" class="mem-inj">
            <h3 class="mem-sec__t">{{ t('memoryPage.recall.injectedTitle', { n: injected.length }) }}</h3>
            <button
              v-for="f in injected"
              :key="f.id"
              type="button"
              class="mem-inj__i"
              :disabled="!f.known"
              @click="f.known && page.openFact(f.id)"
            >
              {{ f.text }}
            </button>
          </div>
          <p v-else class="mem-muted mem-inj__none">{{ t('memoryPage.recall.injectedUnknown') }}</p>
        </div>

        <div
          v-for="snap in snapshots"
          :key="snap.id"
          class="mem-turn"
          :class="{ 'mem-turn--on': snap.id === current?.id }"
          role="button"
          tabindex="0"
          @click="currentId = snap.id"
          @keydown.enter.prevent="currentId = snap.id"
        >
          <time class="mem-num">{{ formatWhen(snap.created_at) }}</time>
          <span class="mem-turn__x">{{ snap.model || t('memoryPage.recall.turnUnknown') }}</span>
          <span class="mem-mini" aria-hidden="true">
            <i
              v-for="s in contextSegments(snap.segments_json)"
              :key="s.key"
              :class="`mem-seg--${s.key}`"
              :style="{ width: `${s.pct}%` }"
            />
          </span>
          <span class="mem-num mem-muted">{{ Math.round((snap.used_ratio || 0) * 100) }}%</span>
        </div>

        <h3 class="mem-rs__h">{{ t('memoryPage.recall.tasks') }}</h3>
        <p v-if="!sm.tasks.length" class="mem-empty mem-empty--ok">
          <q-icon name="check_circle" size="16px" aria-hidden="true" />{{ t('memoryPage.recall.tasksNone') }}
        </p>
        <template v-else>
          <div class="mem-chips">
            <button
              v-for="task in sm.tasks"
              :key="task.id"
              type="button"
              class="mem-chip"
              :aria-pressed="sm.selectedTaskId === task.id"
              @click="sm.selectedTaskId = task.id"
            >
              {{ task.task_title || task.task_key }}
            </button>
          </div>
          <MemoryL1FieldTree :task="selectedTask" :nodes="fieldTree" :empty-label="t('memory.sessions.emptyFields')" />
        </template>
      </div>
    </article>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import MemoryL1FieldTree from '../../../components/memory/MemoryL1FieldTree.vue';
import { useMemoryPageContext } from '../memoryPageContext';
import { useMemoryRecallTester } from '../composables/useMemoryRecallTester';
import { useMemoryStore } from '../../../stores/memory';
import type { MemoryRecallHit } from '../types';
import { SCORE_PARTS, contextSegments, injectedFactIds, scoreParts } from '../memoryOverviewModel';
import { buildL1FieldTree } from '../l1FieldTree';
import { formatCount, formatScore, formatWhen } from '../memoryFormat';

const { t } = useI18n();
const page = useMemoryPageContext();
const sm = page.sessionMemory;
const memoryStore = useMemoryStore();

const query = ref('');
const ran = ref(false);
/** 回想测试要不要带会话：'' 表示不带 */
const withSession = ref('');
const tester = useMemoryRecallTester(
  () => page.selectedAgentId,
  () => withSession.value || null,
  // 关于你的记忆在 user 作用域：按画像卡的用户一并查
  () => page.overview.profile.cards[0]?.user_id || null,
);

const sessionLabel = (s: { title?: string; id: string }) => s.title || s.id.slice(0, 8);
const sessionOptions = computed(() => [
  { value: '', label: t('memoryPage.recall.sessionNone') },
  ...page.sessions.map((s) => ({ value: s.id, label: sessionLabel(s) })),
]);
const sessionPickOptions = computed(() => page.sessions.map((s) => ({ value: s.id, label: sessionLabel(s) })));

watch(
  () => page.selectedAgentId,
  () => {
    ran.value = false;
    withSession.value = '';
  },
);

async function run() {
  if (!query.value?.trim()) return;
  await tester.runDebug(query.value, 5, 8);
  ran.value = true;
}

function hitText(h: MemoryRecallHit): string {
  return h.statement || h.summary || h.title || h.id;
}

// 上下文快照（最新在前）
const snapshots = computed(() => memoryStore.snapshots);
const currentId = ref<string | null>(null);
watch(snapshots, () => {
  currentId.value = null;
});
const current = computed(() => snapshots.value.find((s) => s.id === currentId.value) ?? snapshots.value[0] ?? null);
const currentSegs = computed(() => contextSegments(current.value?.segments_json));

/** 当前这一轮带了哪些记忆：快照 metadata 里的事实 id，能对上本 Agent 生效事实的显示原文 */
const injected = computed(() => {
  return injectedFactIds(current.value?.metadata_json).map((id) => {
    const f = page.overview.factById.get(id);
    return { id, known: !!f, text: f?.statement ?? t('memoryPage.recall.injectedOther', { id: id.slice(0, 8) }) };
  });
});

const selectedTask = computed(() => sm.tasks.find((task) => task.id === sm.selectedTaskId) ?? null);
const fieldTree = computed(() => buildL1FieldTree(sm.fieldRows));
</script>
