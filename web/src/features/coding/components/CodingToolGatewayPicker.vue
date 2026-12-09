<template>
  <!-- 「用什么」：官方订阅（默认）或 aranea 网关里的套餐 / 按量模型 / 路由组。说明收在感叹号里。 -->
  <div class="gw-pick">
    <div class="gw-pick__head">
      <strong>{{ t('cap.coding.tool.gateway.title') }}</strong>
      <AppHintTip :text="t('cap.coding.tool.gateway.hint')" />
      <span v-if="!ready && !loading" class="gw-pick__off" role="status">{{ t('cap.coding.tool.gateway.off') }}</span>
    </div>
    <q-select
      :model-value="target"
      dense
      outlined
      emit-value
      map-options
      options-dense
      :options="targetOptions"
      :loading="loading"
      :disable="!ready && !target"
      :aria-label="t('cap.coding.tool.gateway.title')"
      @update:model-value="pickTarget"
    >
      <template #option="{ itemProps, opt }">
        <q-item v-bind="itemProps">
          <q-item-section>
            <q-item-label>{{ opt.label }}</q-item-label>
            <q-item-label v-if="opt.caption" caption class="gw-pick__caption">{{ opt.caption }}</q-item-label>
          </q-item-section>
        </q-item>
      </template>
    </q-select>
    <q-select
      v-if="tool === 'claude' && target"
      :model-value="small"
      dense
      outlined
      emit-value
      map-options
      options-dense
      :label="t('cap.coding.tool.gateway.small')"
      :options="smallOptions"
      @update:model-value="(v: string | null) => (small = v ?? '')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import { listGatewayChoices, type GatewayChoice } from '../../fleet/api';

defineProps<{ tool: string }>();
const target = defineModel<string>('target', { default: '' });
const small = defineModel<string>('small', { default: '' });
const { t } = useI18n();

const items = ref<GatewayChoice[]>([]);
const ready = ref(false);
const loading = ref(false);

function tokens(n: number): string {
  return n >= 1000 ? `${(n / 1000).toFixed(n >= 100000 ? 0 : 1)}k` : String(n);
}

function resetTime(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

/** 一行说清：什么来源 · 额度余量与重置 · 近 5 小时用量 */
function captionOf(c: GatewayChoice): string {
  if (c.kind === 'group') {
    return t('cap.coding.tool.gateway.group', { n: c.members.length, strategy: c.strategy || 'order' });
  }
  const parts: string[] = [];
  if (c.plan) {
    parts.push(t('cap.coding.tool.gateway.plan'));
    if (c.remainingPct >= 0) {
      const at = c.resetAt ? resetTime(c.resetAt) : '';
      parts.push(
        at
          ? t('cap.coding.tool.gateway.leftReset', { pct: c.remainingPct, at })
          : t('cap.coding.tool.gateway.left', { pct: c.remainingPct }),
      );
    } else {
      parts.push(t('cap.coding.tool.gateway.quotaUnknown'));
    }
  } else {
    parts.push(t(c.authKind === 'local_model' ? 'cap.coding.tool.gateway.local' : 'cap.coding.tool.gateway.payg'));
  }
  if (c.tokens5h > 0) parts.push(t('cap.coding.tool.gateway.used5h', { n: tokens(c.tokens5h) }));
  return parts.join(' · ');
}

const choiceOptions = computed(() =>
  items.value.map((c) => ({ value: c.id, label: c.kind === 'group' ? c.id : c.label || c.id, caption: captionOf(c) })),
);

const targetOptions = computed(() => {
  const opts = [
    { value: '', label: t('cap.coding.tool.gateway.official'), caption: t('cap.coding.tool.gateway.officialCaption') },
  ];
  opts.push(...choiceOptions.value);
  // 当前设置已不在网关里（成员被删）也要看得见
  if (target.value && !items.value.some((c) => c.id === target.value)) {
    opts.push({ value: target.value, label: target.value, caption: t('cap.coding.tool.gateway.missing') });
  }
  return opts;
});

const smallOptions = computed(() => [
  { value: '', label: t('cap.coding.tool.gateway.smallSame') },
  ...choiceOptions.value.map(({ value, label }) => ({ value, label })),
]);

function pickTarget(v: string | null) {
  const next = v ?? '';
  target.value = next;
  if (!next) small.value = ''; // 改回官方订阅：轻量模型一并清掉
}

async function load() {
  loading.value = true;
  try {
    const r = await listGatewayChoices();
    items.value = r.items;
    ready.value = r.ready;
  } catch {
    ready.value = false;
  } finally {
    loading.value = false;
  }
}

onMounted(load);
defineExpose({ reload: load });
</script>

<style scoped lang="sass">
.gw-pick
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
.gw-pick__head
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  strong
    color: var(--nt-text-1)
    font-size: var(--nt-fs-body)
.gw-pick__off
  margin-left: auto
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
.gw-pick__caption
  font-variant-numeric: tabular-nums
</style>
