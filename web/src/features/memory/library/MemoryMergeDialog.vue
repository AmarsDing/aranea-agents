// Container: approved —
疑似重复：按组列出说同一件事的记忆，选留哪一条，「合成一条」把其余标为被它替换；数据与动作来自页面状态。
<template>
  <AppDialog
    :model-value="open"
    :title="t('memoryPage.merge.title')"
    size="md"
    :loading="page.library.acting"
    @update:model-value="emit('update:open', !!$event)"
  >
    <p class="mem-muted mem-merge__lead">
      {{ page.library.duplicatesSemantic ? t('memoryPage.merge.leadSemantic') : t('memoryPage.merge.leadExact') }}
    </p>
    <p v-if="!groups.length" class="mem-empty">{{ t('memoryPage.merge.none') }}</p>
    <section
      v-for="g in groups"
      :key="g.key"
      class="mem-merge__g"
      :class="{ 'mem-merge__g--focus': g.index === focus }"
    >
      <header class="mem-merge__h">
        <span>{{ t('memoryPage.merge.group', { n: g.rows.length }) }}</span>
        <span class="mem-num mem-muted">{{ t('memoryPage.merge.similarity', { s: formatScore(g.similarity) }) }}</span>
        <span class="mem-card__sp" />
        <q-btn
          unelevated
          dense
          no-caps
          class="mem-btn"
          color="primary"
          :label="t('memoryPage.merge.do')"
          :loading="page.library.acting && mergingIndex === g.index"
          :disable="page.library.acting"
          @click="doMerge(g)"
        />
      </header>
      <q-option-group
        v-model="keep[g.index]"
        :options="g.rows.map((r) => ({ value: r.id, label: r.text, row: r }))"
        type="radio"
        dense
        class="mem-merge__opts"
      >
        <template #label="opt">
          <span class="mem-merge__opt">
            <span class="mem-merge__x">{{ opt.label }}</span>
            <span class="mem-muted mem-num">
              {{ opt.row.used === null ? '' : t('memoryPage.profile.used', { n: opt.row.used }) }}
              {{ opt.row.created ? ` · ${formatDay(opt.row.created)}` : '' }}
            </span>
          </span>
        </template>
      </q-option-group>
    </section>
  </AppDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import AppDialog from '../../../components/common/AppDialog.vue';
import { useMemoryPageContext } from '../memoryPageContext';
import { formatDay, formatScore } from '../memoryFormat';

const props = defineProps<{
  open: boolean;
  /** 打开时定位到哪一组（-1 = 全部） */
  focus: number;
}>();
const emit = defineEmits<{ 'update:open': [value: boolean] }>();

const { t } = useI18n();
const $q = useQuasar();
const page = useMemoryPageContext();

type Row = { id: string; text: string; used: number | null; created: string };

const groups = computed(() =>
  page.library.duplicates.map((g, index) => ({
    index,
    key: g.fact_ids.join('|'),
    similarity: g.similarity,
    rows: g.fact_ids.map<Row>((id) => {
      const f = page.library.rows.find((r) => r.id === id) ?? page.overview.factById.get(id);
      return { id, text: f?.statement ?? id, used: f ? f.injected_count : null, created: f?.created_at ?? '' };
    }),
  })),
);

/** 每组默认留用得最多的那条（同样多时留最早记下的） */
const keep = reactive<Record<number, string>>({});
watch(
  groups,
  (gs) => {
    for (const g of gs) {
      if (keep[g.index] && g.rows.some((r) => r.id === keep[g.index])) continue;
      const best = [...g.rows].sort(
        (a, b) => (b.used ?? -1) - (a.used ?? -1) || String(a.created).localeCompare(String(b.created)),
      )[0];
      keep[g.index] = best?.id ?? '';
    }
  },
  { immediate: true },
);

const mergingIndex = ref(-1);

async function doMerge(g: (typeof groups.value)[number]) {
  const keepId = keep[g.index];
  if (!keepId) return;
  mergingIndex.value = g.index;
  try {
    const n = await page.library.merge(
      keepId,
      g.rows.map((r) => r.id).filter((id) => id !== keepId),
    );
    $q.notify({ type: 'positive', message: t('memoryPage.merge.done', { n }), timeout: 1800 });
    if (!page.library.duplicates.length) emit('update:open', false);
  } catch (e) {
    $q.notify({
      type: 'negative',
      message: t('memoryPage.detail.failed', { msg: e instanceof Error ? e.message : String(e) }),
    });
  } finally {
    mergingIndex.value = -1;
  }
}

// 打开时滚到要看的那一组
watch(
  () => props.open,
  (open) => {
    if (!open || props.focus < 0) return;
    requestAnimationFrame(() => document.querySelector('.mem-merge__g--focus')?.scrollIntoView({ block: 'nearest' }));
  },
);
</script>
