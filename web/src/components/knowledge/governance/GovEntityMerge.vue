<template>
  <div class="q-pa-md">
    <div class="kbv-gov__row">
      <span class="kbv-gov__h">{{ t('kbView.gov.merge.title') }}</span>
      <AppHintTip :text="t('kbView.gov.merge.tip')" />
      <span class="kbv-num kbv-muted">{{ items.length }}</span>
      <span class="kbv-panel__sp" />
      <q-btn
        flat
        dense
        round
        size="sm"
        icon="refresh"
        :loading="loading"
        :aria-label="t('kbView.common.refresh')"
        @click="load"
      />
    </div>

    <div v-if="error" class="kbv-alert q-mt-sm" role="alert">
      <q-icon name="error_outline" size="16px" />{{ error }}
      <q-btn flat dense no-caps size="sm" :label="t('kbView.common.retry')" @click="load" />
    </div>
    <div v-if="last" class="kbv-note q-mt-sm" aria-live="polite">
      {{ t('kbView.gov.merge.feedback', { mentions: last.rewritten_mentions, links: last.rewritten_links }) }}
    </div>

    <div v-if="items.length" class="kbv-gov__card q-mt-sm">
      <table class="kbv-tbl">
        <thead>
          <tr>
            <th>{{ t('kbView.gov.merge.keep') }}</th>
            <th>{{ t('kbView.gov.merge.mergee') }}</th>
            <th class="kbv-gov__w-basis">{{ t('kbView.gov.merge.basis') }}</th>
            <th class="kbv-tbl__r kbv-gov__w-sim">{{ t('kbView.gov.merge.similarity') }}</th>
            <th class="kbv-tbl__r kbv-gov__w-act" />
          </tr>
        </thead>
        <tbody>
          <tr v-for="sg in items" :key="keyOf(sg)">
            <td>
              <span class="kbv-ty"><span class="kbv-dia" />{{ sg.keeper_name }}</span>
            </td>
            <td>
              <span class="kbv-ty"><span class="kbv-dia" />{{ sg.mergee_name }}</span>
            </td>
            <td>{{ t(`kbView.gov.merge.source.${sg.source === 'embedding' ? 'embedding' : 'norm'}`) }}</td>
            <td class="kbv-tbl__r kbv-num">{{ sg.source === 'embedding' ? sg.similarity.toFixed(2) : '—' }}</td>
            <td class="kbv-tbl__r">
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                icon="merge_type"
                :label="t('kbView.gov.merge.action')"
                :loading="mergingKey === keyOf(sg)"
                :disable="!!mergingKey"
                @click="merge(sg)"
              />
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else-if="!loading && !error" class="kbv-empty">{{ t('kbView.gov.merge.empty') }}</div>
  </div>
</template>

<script setup lang="ts">
// 治理 › 实体合并：名字不同但很可能是同一个东西的实体，一键并到保留的那个上。
// 原来在 3D 图谱的操作台里；取数和合并动作在 useEntityMerge。
import { watch } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../common/AppHintTip.vue';
import { confirm } from '../../../composables/useAppConfirm';
import { useEntityMerge } from '../../../features/knowledge/useGovernanceExtras';
import type { EntityMergeSuggestion } from '../../../features/knowledge/types';

const props = defineProps<{ collectionId: string; active: boolean }>();
const emit = defineEmits<{
  /** 合并后连线可能变了，让图谱等地方重拉。 */
  merged: [];
  count: [n: number];
}>();

const { t } = useI18n();
const {
  items,
  loading,
  error,
  mergingKey,
  last,
  keyOf,
  load,
  merge: doMerge,
  reset,
} = useEntityMerge(() => props.collectionId);

watch(items, (list) => emit('count', list.length));

async function merge(sg: EntityMergeSuggestion) {
  if (mergingKey.value) return;
  // 合并会改写提及和连线，撤不回来，先问一句。
  const ok = await confirm({
    title: t('kbView.gov.merge.confirmTitle'),
    message: t('kbView.gov.merge.confirmMsg', { keep: sg.keeper_name, mergee: sg.mergee_name }),
    tone: 'danger',
  });
  if (!ok) return;
  if (await doMerge(sg)) emit('merged');
}

watch(
  () => [props.active, props.collectionId],
  ([isActive]) => {
    reset();
    if (isActive) void load();
  },
  { immediate: true },
);
</script>
