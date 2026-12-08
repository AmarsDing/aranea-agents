<script setup lang="ts">
import { onScopeDispose, ref, useId } from 'vue';
import { copyToClipboard } from 'quasar';
import { useI18n } from 'vue-i18n';

defineProps<{
  rows: { key: string; label: string; value?: string }[];
  comparison?: 'matching' | 'changed';
}>();

const { t } = useI18n();
const headingId = useId();
const pending = ref('');
const copied = ref('');
const failed = ref('');
let reset: ReturnType<typeof setTimeout> | undefined;
let mounted = true;

onScopeDispose(() => {
  mounted = false;
  clearTimeout(reset);
});

function shortValue(value: string) {
  return value.length > 26 ? value.slice(0, 12) + '…' + value.slice(-8) : value;
}

async function copy(key: string, value: string) {
  if (pending.value) return;
  clearTimeout(reset);
  copied.value = failed.value = '';
  pending.value = key;
  try {
    await copyToClipboard(value);
    if (!mounted) return;
    copied.value = key;
    reset = setTimeout(() => (copied.value = ''), 2000);
  } catch {
    if (mounted) failed.value = key;
  } finally {
    if (mounted) pending.value = '';
  }
}
</script>

<template>
  <section class="kb-evidence" :aria-labelledby="headingId">
    <header class="kb-evidence__head">
      <q-icon name="fact_check" class="kb-evidence__symbol" aria-hidden="true" />
      <h3 :id="headingId">{{ t('company.attention.codeReview') }}</h3>
      <span v-if="comparison" class="kb-evidence__match" :data-comparison="comparison">
        {{ t(comparison === 'matching' ? 'company.attention.snapshotMatch' : 'company.attention.snapshotChanged') }}
      </span>
    </header>
    <dl class="kb-evidence__fields">
      <div v-for="row in rows" :key="row.key" class="kb-evidence__row">
        <dt>{{ row.label }}</dt>
        <dd>
          <code
            v-if="row.value"
            class="kb-mono"
            :class="{ 'kb-evidence__full': failed === row.key }"
            :title="row.value"
          >
            {{ failed === row.key ? row.value : shortValue(row.value) }}
          </code>
          <span v-else>—</span>
          <span v-if="failed === row.key" class="kb-evidence__error" role="alert">{{
            t('company.attention.copyFailed')
          }}</span>
        </dd>
        <q-btn
          v-if="row.value"
          flat
          round
          :icon="copied === row.key ? 'check' : 'content_copy'"
          :class="{ 'kb-evidence__copied': copied === row.key }"
          :loading="pending === row.key"
          :disable="Boolean(pending) && pending !== row.key"
          :title="t('company.attention.copyField', { field: row.label })"
          :aria-label="t('company.attention.copyField', { field: row.label })"
          @click="copy(row.key, row.value)"
        />
      </div>
    </dl>
    <span class="kb-sr" aria-live="polite">{{ copied ? t('company.attention.copied') : '' }}</span>
  </section>
</template>

<style scoped lang="sass">
.kb-evidence
  background: var(--nt-data-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)

.kb-evidence__head
  display: flex
  align-items: center
  flex-wrap: wrap
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  border-bottom: 1px solid var(--nt-border-1)
  h3
    flex: 1
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-panel)
    line-height: 1.4

.kb-evidence__symbol
  display: grid
  place-items: center
  inline-size: var(--nt-space-8)
  block-size: var(--nt-space-8)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-raised)
  color: var(--nt-accent)
  font-size: var(--nt-fs-title)

.kb-evidence__match
  color: var(--nt-success)
  font-size: var(--nt-fs-caption)
  &[data-comparison='changed']
    color: var(--nt-warn)

.kb-evidence__fields
  margin: 0
  padding-inline: var(--nt-space-3)

.kb-evidence__row
  display: grid
  grid-template-columns: minmax(0, 1fr) auto
  grid-template-areas: 'label action' 'value action'
  align-content: center
  align-items: center
  gap: var(--nt-space-1) var(--nt-space-2)
  padding-block: var(--nt-space-2)
  & + &
    border-top: 1px solid var(--nt-border-1)
  dt
    grid-area: label
    color: var(--nt-text-2)
    font-size: var(--nt-fs-caption)
  dd
    grid-area: value
    min-width: 0
    margin: 0
    color: var(--nt-text-1)
  code
    display: block
    overflow: hidden
    font-size: var(--nt-fs-panel)
    text-overflow: ellipsis
    white-space: nowrap
    &.kb-evidence__full
      white-space: normal
      overflow-wrap: anywhere
  .q-btn
    grid-area: action
    min-height: 44px
    min-width: 44px
    color: var(--nt-text-2)

.kb-evidence__row .kb-evidence__copied
  color: var(--nt-success)

.kb-evidence__error
  display: block
  margin-top: var(--nt-space-1)
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
</style>
