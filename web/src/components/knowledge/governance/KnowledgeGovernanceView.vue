<template>
  <div class="kbv-gov">
    <!-- 左：子页导航 -->
    <aside class="kbv-panel kbv-gov__nav">
      <nav class="kbv-panel__scroll" :aria-label="t('kbView.gov.navAria')">
        <button
          v-for="s in sections"
          :key="s.key"
          type="button"
          class="kbv-gov__item"
          :class="{ 'kbv-gov__item--on': section === s.key }"
          :aria-current="section === s.key ? 'page' : undefined"
          :data-test="`gov-nav-${s.key}`"
          @click="$emit('update:section', s.key)"
        >
          <q-icon :name="s.icon" size="16px" />
          <span>{{ t(`kbView.gov.sections.${s.key}`) }}</span>
          <span v-if="badgeOf(s.key) > 0" class="kbv-badge">{{ badgeOf(s.key) }}</span>
        </button>
      </nav>
    </aside>

    <!-- 右：当前子页 -->
    <div class="kbv-panel kbv-gov__body">
      <div class="kbv-panel__scroll">
        <!-- 体检、收录、规约、编译共用一份数据（体检报告），所以放在同一个组件里，切换只换显示的那一页 -->
        <GovernancePanels
          v-show="panelSection"
          :collection-id="collectionId"
          :section="panelSection ?? 'lint'"
          :active="active"
          :chunk-count="chunkCount"
          @open-doc="(id: string) => $emit('open-doc', id)"
          @switch-vault="(id: string) => $emit('switch-vault', id)"
          @refreshed="$emit('refreshed')"
          @pending-count="(n: number) => (lintPending = n)"
        />

        <!-- 待审：两类各一行，点进去逐条处理 -->
        <div v-if="section === 'review'" class="q-pa-md">
          <div class="kbv-gov__row">
            <span class="kbv-gov__h">{{ t('kbView.gov.review.title') }}</span>
            <span class="kbv-panel__sp" />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="refresh"
              :aria-label="t('kbView.common.refresh')"
              @click="refreshReview()"
            />
          </div>
          <div class="kbv-gov__card q-mt-sm">
            <div class="kbv-gov__line">
              <q-icon name="gavel" size="18px" />
              <div class="kbv-gov__line-main">
                <div class="kbv-gov__line-t">{{ t('kbView.gov.review.governance') }}</div>
                <div class="kbv-note">{{ t('kbView.gov.review.governanceDesc') }}</div>
              </div>
              <span class="kbv-num kbv-gov__line-n">{{ fmtCount(reviewCounts.governancePending) }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                :label="t('kbView.gov.review.open')"
                data-test="gov-review-governance"
                @click="$emit('review', 'governance')"
              />
            </div>
            <div class="kbv-gov__line">
              <q-icon name="rate_review" size="18px" />
              <div class="kbv-gov__line-main">
                <div class="kbv-gov__line-t">{{ t('kbView.gov.review.writeback') }}</div>
                <div class="kbv-note">{{ t('kbView.gov.review.writebackDesc') }}</div>
              </div>
              <span class="kbv-num kbv-gov__line-n">{{ fmtCount(reviewCounts.writebackPending) }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                :label="t('kbView.gov.review.open')"
                data-test="gov-review-writeback"
                @click="$emit('review', 'writeback')"
              />
            </div>
          </div>
        </div>

        <GovEntityMerge
          v-if="section === 'merge'"
          :collection-id="collectionId"
          :active="active"
          @merged="$emit('refreshed')"
          @count="(n: number) => (mergeCount = n)"
        />

        <div v-if="section === 'source'" class="q-pa-md">
          <KnowledgeConnectorsPanel />
        </div>

        <div v-if="section === 'model'" class="q-pa-md">
          <slot name="model" />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
// 治理视图（2026-12-08 界面重设计）：把原来散在四个弹框和图谱操作台里的东西收到一处。
// 体检 / 收录规则 / 库规约 / 知识编译 = 原体检弹框的四个页签；待审 = 写回与治理提案的入口；
// 实体合并 = 原图谱操作台的一段；同步源和检索模型 = 原设置弹框。
import { computed, ref, toRef } from 'vue';
import { useI18n } from 'vue-i18n';
import GovernancePanels from './GovernancePanels.vue';
import GovEntityMerge from './GovEntityMerge.vue';
import KnowledgeConnectorsPanel from '../../../features/knowledge/KnowledgeConnectorsPanel.vue';
import { useReviewBadge } from '../../../features/knowledge/useReviewBadge';
import { GOV_SECTIONS, type GovSection } from '../../../features/knowledge/kbViewUi';

const props = defineProps<{
  collectionId: string;
  section: GovSection;
  /** 治理视图当前可见。 */
  active: boolean;
  isAdmin?: boolean;
  chunkCount?: number;
}>();

defineEmits<{
  'update:section': [section: GovSection];
  'open-doc': [docId: string];
  'switch-vault': [collectionId: string];
  /** 库内容变了（清理、合并、批量处置），让文档列表和目录树重拉。 */
  refreshed: [];
  /** 打开逐条处理的清单。 */
  review: [kind: 'governance' | 'writeback'];
}>();

const { t } = useI18n();

const sections = computed(() => GOV_SECTIONS.filter((s) => !s.adminOnly || props.isAdmin));

const PANEL_OF: Partial<Record<GovSection, 'lint' | 'ingest' | 'wiki' | 'compile'>> = {
  lint: 'lint',
  ingest: 'ingest',
  guide: 'wiki',
  compile: 'compile',
};
const panelSection = computed(() => PANEL_OF[props.section] ?? null);

const {
  counts: reviewCounts,
  total: reviewTotal,
  refresh: refreshReview,
} = useReviewBadge(toRef(props, 'collectionId'));
const lintPending = ref(0);
const mergeCount = ref(0);

function badgeOf(key: GovSection): number {
  if (key === 'lint') return lintPending.value;
  if (key === 'review') return reviewTotal.value || 0;
  if (key === 'merge') return mergeCount.value;
  return 0;
}
function fmtCount(n: number | null): string {
  return n === null ? '—' : String(n);
}
</script>
