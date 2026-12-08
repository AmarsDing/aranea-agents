// Container: approved —
记忆库右侧详情栏：一条记忆的内容、标签、来龙去脉、用量、有效期与操作；数据与动作由记忆库视图传入。
<template>
  <article class="mem-card mem-card--detail">
    <header class="mem-card__h">
      <h2 class="mem-card__t">{{ t('memoryPage.detail.title') }}</h2>
      <span class="mem-card__sp" />
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="keyboard_arrow_up"
        :aria-label="t('memoryPage.common.prev')"
        @click="emit('step', -1)"
      />
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="keyboard_arrow_down"
        :aria-label="t('memoryPage.common.next')"
        @click="emit('step', 1)"
      />
    </header>

    <div v-if="!fact" class="mem-card__b mem-empty mem-empty--center">{{ t('memoryPage.detail.pickOne') }}</div>

    <div v-else class="mem-card__b mem-dt">
      <p class="mem-dt__x">{{ fact.statement }}</p>

      <div class="mem-dt__tags">
        <span class="mem-tag"
          ><span class="mem-dot" :class="`mem-dot--${kindTone(kind)}`" aria-hidden="true" />{{
            t(`memoryPage.kind.${kind}`)
          }}</span
        >
        <span class="mem-tag">
          {{ t(`memoryPage.owner.${owner}`)
          }}<template v-if="owner === 'shared'"> · {{ t('memoryPage.common.shared') }}</template>
        </span>
        <span class="mem-tag" :class="status === 'active' ? 'mem-tag--ok' : 'mem-tag--mute'">{{
          t(`memoryPage.status.${status}`)
        }}</span>
        <span class="mem-tag"
          >{{ t('memoryPage.library.colConfidence') }}
          <span class="mem-num">{{ formatScore(fact.confidence) }}</span></span
        >
        <span v-if="fact.pii_flag" class="mem-tag mem-tag--danger">{{ t('memoryPage.inbox.pii') }}</span>
        <span v-if="domain !== 'text'" class="mem-tag mem-tag--ai">{{ domainLabel }}</span>
      </div>

      <div v-if="duplicateCount" class="mem-note mem-note--ai">
        <q-icon name="call_merge" size="16px" aria-hidden="true" />
        <span>{{ t('memoryPage.detail.duplicateNote', { n: duplicateCount }) }}</span>
        <q-btn
          outline
          dense
          no-caps
          size="sm"
          class="mem-note__act"
          :label="t('memoryPage.merge.do')"
          @click="emit('openMerge')"
        />
      </div>

      <div v-if="pendingCount" class="mem-note">
        <q-icon name="warning_amber" size="16px" aria-hidden="true" />
        <span>{{ t('memoryPage.detail.pendingNote', { n: pendingCount }) }}</span>
        <q-btn
          outline
          dense
          no-caps
          size="sm"
          class="mem-note__act"
          :label="t('memoryPage.detail.goDecide')"
          @click="emit('openPending', fact.id)"
        />
      </div>

      <section>
        <h3 class="mem-sec__t">{{ t('memoryPage.detail.story') }}</h3>
        <ol class="mem-tl">
          <li class="mem-tl__i">
            <time class="mem-num">{{ formatWhen(fact.created_at) }}</time>
            {{
              t('memoryPage.detail.storyCreated', {
                source: t(`memoryPage.source.${source}`),
                confidence: formatScore(fact.confidence),
              })
            }}
          </li>
          <li v-if="fact.version > 1" class="mem-tl__i">
            <time class="mem-num">{{ formatWhen(fact.updated_at) }}</time>
            {{ t('memoryPage.detail.storyEdited', { n: fact.version - 1 }) }}
          </li>
          <li class="mem-tl__i" :class="{ 'mem-tl__i--now': status !== 'active' || pendingCount }">
            <time class="mem-num">{{ formatWhen(fact.updated_at) }}</time>
            {{ t('memoryPage.detail.storyNow', { status: t(`memoryPage.status.${status}`) }) }}
          </li>
        </ol>
        <div v-if="details" class="mem-quote">{{ details }}</div>
        <!-- 出处原话（P3）：带前后各一条消息，出处那条高亮 -->
        <div v-if="evidence.items.length" class="mem-ev">
          <div
            v-for="c in evidence.items"
            :key="c.id"
            class="mem-ev__c"
            :class="{ 'mem-ev__c--src': c.is_source, 'mem-ev__c--clamp': !c.is_source && !expandedEvidence.has(c.id) }"
            :tabindex="c.is_source ? undefined : 0"
            :aria-expanded="c.is_source ? undefined : expandedEvidence.has(c.id)"
            @click="toggleEvidence(c)"
            @keydown.enter.prevent="toggleEvidence(c)"
          >
            <span class="mem-ev__who">
              {{ c.role === 'user' ? t('memoryPage.detail.saidByYou') : t('memoryPage.detail.saidByAssistant') }}
              <span class="mem-num">{{ formatWhen(c.said_at) }}</span>
              <span v-if="c.is_source" class="mem-tag mem-tag--ok">{{ t('memoryPage.detail.sourceLine') }}</span>
            </span>
            <p>{{ c.content }}</p>
          </div>
        </div>
        <p v-else-if="!evidence.loading && evidence.reason" class="mem-muted mem-ev__none">
          {{ t(`memoryPage.detail.evidence.${evidence.reason}`) }}
        </p>
      </section>

      <section v-if="meta.code" class="mem-dt__code">
        <h3 class="mem-sec__t">{{ t('memMetadata.codingHeader') }}</h3>
        <dl class="mem-kv">
          <template v-if="meta.code.repo"
            ><dt>{{ t('memoryPage.detail.repo') }}</dt>
            <dd class="mem-num">{{ meta.code.repo }}</dd></template
          >
          <template v-if="meta.code.verification_status"
            ><dt>{{ t('memoryPage.detail.verify') }}</dt>
            <dd>{{ meta.code.verification_status }}</dd></template
          >
          <template v-if="meta.code.file_paths?.length"
            ><dt>{{ t('memMetadata.file') }}</dt>
            <dd class="mem-num">{{ meta.code.file_paths.join(', ') }}</dd></template
          >
          <template v-if="meta.code.error_signature"
            ><dt>{{ t('memMetadata.errorSignature') }}</dt>
            <dd class="mem-num">{{ meta.code.error_signature }}</dd></template
          >
        </dl>
      </section>

      <section v-if="meta.media?.length">
        <h3 class="mem-sec__t">{{ t('memMetadata.attachments') }}</h3>
        <ul class="mem-media">
          <li v-for="(m, idx) in meta.media" :key="m.artifact_id || idx" class="mem-num">
            {{ m.type || 'media' }} · {{ m.mime || '—' }} · {{ formatMediaBytes(m.bytes) }}
          </li>
        </ul>
      </section>

      <section>
        <h3 class="mem-sec__t">{{ t('memoryPage.detail.usage') }}</h3>
        <div class="mem-funnel">
          <div>
            <b class="mem-num">{{ formatCount(fact.recalled_count) }}</b
            ><span>{{ t('memoryPage.usage.recalled') }}</span>
          </div>
          <div>
            <b class="mem-num">{{ formatCount(fact.injected_count) }}</b
            ><span>{{ t('memoryPage.usage.injected') }}</span>
          </div>
          <div>
            <b class="mem-num">{{ formatCount(fact.cited_count) }}</b
            ><span>{{ t('memoryPage.usage.cited') }}</span>
          </div>
        </div>
      </section>

      <dl class="mem-kv">
        <dt>{{ t('memoryPage.detail.validity') }}</dt>
        <dd>
          {{
            fact.valid_until
              ? t('memoryPage.detail.validRange', {
                  from: formatFullDay(fact.valid_from || fact.created_at),
                  until: formatFullDay(fact.valid_until),
                })
              : t('memoryPage.detail.validFrom', { from: formatFullDay(fact.valid_from || fact.created_at) })
          }}
        </dd>
        <template v-if="fact.superseded_by">
          <dt>{{ t('memoryPage.detail.replacedBy') }}</dt>
          <dd>
            <button type="button" class="mem-link" @click="emit('openFact', fact.superseded_by)">
              {{ t('memoryPage.detail.openReplacement') }}
            </button>
          </dd>
        </template>
        <dt>{{ t('memoryPage.detail.source') }}</dt>
        <dd>{{ t(`memoryPage.source.${source}`) }}</dd>
        <dt>{{ t('memoryPage.detail.lastUsed') }}</dt>
        <dd class="mem-num">
          {{ fact.last_used_at ? formatWhen(fact.last_used_at) : t('memoryPage.profile.neverUsed') }}
        </dd>
        <template v-if="fact.archived_at">
          <dt>{{ t('memoryPage.detail.forgottenAt') }}</dt>
          <dd class="mem-num">{{ formatWhen(fact.archived_at) }}</dd>
        </template>
      </dl>

      <q-expansion-item dense dense-toggle class="mem-tech" :label="t('memoryPage.detail.tech')">
        <dl class="mem-kv">
          <dt>{{ t('memoryPage.detail.techId') }}</dt>
          <dd class="mem-num">{{ fact.id }}</dd>
          <template v-if="fact.embedder_epoch">
            <dt>{{ t('memoryPage.detail.techEpoch') }}</dt>
            <dd class="mem-num">{{ fact.embedder_epoch }}</dd>
          </template>
        </dl>
      </q-expansion-item>
    </div>

    <footer v-if="fact" class="mem-dt__acts">
      <q-btn
        unelevated
        dense
        class="mem-btn"
        no-caps
        color="primary"
        icon="check"
        :label="t('memoryPage.detail.confirm')"
        :loading="acting"
        :disable="status !== 'active'"
        @click="emit('review', 'confirm')"
      />
      <q-btn
        outline
        dense
        class="mem-btn"
        no-caps
        icon="edit"
        :label="t('memoryPage.detail.refine')"
        :disable="acting || status !== 'active'"
        @click="emit('refine')"
      />
      <q-btn
        flat
        dense
        round
        icon="more_horiz"
        :aria-label="t('memoryPage.common.more')"
        :disable="acting || status !== 'active'"
      >
        <q-menu anchor="top right" self="bottom right">
          <q-list dense>
            <q-item v-close-popup clickable @click="emit('review', 'reject')">
              <q-item-section>{{ t('memoryPage.detail.lower') }}</q-item-section>
            </q-item>
          </q-list>
        </q-menu>
      </q-btn>
      <span class="mem-card__sp" />
      <q-btn
        outline
        dense
        class="mem-btn"
        no-caps
        color="negative"
        icon="delete_outline"
        :label="t('memoryPage.detail.forget')"
        :disable="acting || status !== 'active'"
        @click="emit('forget')"
      />
    </footer>
  </article>
</template>

<script setup lang="ts">
import { computed, reactive, watch } from 'vue';
import { listMemoryEvidence } from '../api';
import type { MemoryEvidenceChunk } from '../types';
import { useI18n } from 'vue-i18n';
import type { MemoryFact } from '../types';
import { kindKey, kindTone, ownerKey, sourceKey, statusKey } from '../memoryLabels';
import { domainBadgeMeta, formatMediaBytes, parseFactMetadataEnvelope, resolveFactDomain } from '../memoryModality';
import { formatCount, formatFullDay, formatScore, formatWhen } from '../memoryFormat';

const props = defineProps<{
  fact: MemoryFact | null;
  pendingCount: number;
  /** 另有几条说的是同一件事 */
  duplicateCount?: number;
  acting: boolean;
}>();

const emit = defineEmits<{
  step: [delta: 1 | -1];
  review: [action: 'confirm' | 'reject'];
  refine: [];
  forget: [];
  openPending: [factId: string];
  openFact: [factId: string];
  openMerge: [];
}>();

const { t } = useI18n();

const kind = computed(() => kindKey(props.fact?.fact_kind));
const owner = computed(() => ownerKey(props.fact?.scope_type));
const source = computed(() => sourceKey(props.fact?.source_kind));
const status = computed(() => statusKey(props.fact?.status));
const meta = computed(() => parseFactMetadataEnvelope(props.fact?.metadata_json));
const domain = computed(() => (props.fact ? resolveFactDomain(props.fact) : 'text'));
const domainLabel = computed(() => domainBadgeMeta(domain.value).label);
/** 详情和内容一样时不重复显示 */
// ——— 出处原话 ———
const evidence = reactive({ items: [] as MemoryEvidenceChunk[], reason: '', loading: false });
const expandedEvidence = reactive(new Set<string>());
function toggleEvidence(c: MemoryEvidenceChunk) {
  if (c.is_source) return;
  if (expandedEvidence.has(c.id)) expandedEvidence.delete(c.id);
  else expandedEvidence.add(c.id);
}
let evidenceSeq = 0;
watch(
  () => props.fact?.id,
  async (id) => {
    const mine = ++evidenceSeq;
    evidence.items = [];
    evidence.reason = '';
    expandedEvidence.clear();
    if (!id) return;
    evidence.loading = true;
    try {
      const res = await listMemoryEvidence(id, 1);
      if (mine !== evidenceSeq) return;
      evidence.items = res.items;
      evidence.reason =
        res.empty_reason === 'no_source_message' || res.empty_reason === 'no_evidence' ? res.empty_reason : '';
    } catch {
      // 旧后端没有这个接口：不显示原话
      if (mine === evidenceSeq) evidence.reason = '';
    } finally {
      if (mine === evidenceSeq) evidence.loading = false;
    }
  },
  { immediate: true },
);

const details = computed(() => {
  const d = props.fact?.details_markdown?.trim() ?? '';
  return d && d !== props.fact?.statement?.trim() ? d : '';
});
</script>
