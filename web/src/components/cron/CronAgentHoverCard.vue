<!--
  定时任务页 Agent 悬停预览卡片内容（放在触发元素内的 <q-tooltip> 里渲染）。
-->
<template>
  <div class="cron-agent-card">
    <header class="cron-agent-card__head">
      <span class="cron-agent-card__name">{{ agent.display_name || agent.agent_key }}</span>
      <span v-if="agent.is_default" class="cron-agent-card__badge">{{ $t('scheduling.agentCard.defaultBadge') }}</span>
      <span class="cron-agent-card__status" :class="`is-${statusKey}`">
        {{ $t(`agentRoster.status.${statusKey}`) }}
      </span>
    </header>
    <div
      v-if="agent.agent_key && agent.display_name && agent.agent_key !== agent.display_name"
      class="cron-agent-card__key mono"
    >
      {{ agent.agent_key }}
    </div>
    <dl class="cron-agent-card__grid">
      <dt>{{ $t('scheduling.agentCard.model') }}</dt>
      <dd class="mono">{{ modelLabel }}</dd>
      <template v-if="contextLabel">
        <dt>{{ $t('scheduling.agentCard.contextWindow') }}</dt>
        <dd class="mono">{{ contextLabel }}</dd>
      </template>
      <template v-if="budgetLabel">
        <dt>{{ $t('scheduling.agentCard.budget') }}</dt>
        <dd class="mono">{{ budgetLabel }}</dd>
      </template>
      <template v-if="capabilities.length">
        <dt>{{ $t('scheduling.agentCard.capabilities') }}</dt>
        <dd class="cron-agent-card__caps">
          <span v-for="cap in capabilities" :key="cap" class="cron-agent-card__cap">{{ cap }}</span>
        </dd>
      </template>
    </dl>
    <p v-if="agent.agent_description" class="cron-agent-card__desc">{{ agent.agent_description }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent } from '../../features/agents/types';

const props = defineProps<{
  agent: Agent;
}>();

const { t } = useI18n();

const statusKey = computed(() => (props.agent.status === 'inactive' ? 'inactive' : 'active'));

const modelLabel = computed(() => {
  const provider = props.agent.provider?.trim() || '';
  const model = props.agent.model?.trim() || '';
  if (provider && model) return `${provider} / ${model}`;
  return model || '—';
});

const contextLabel = computed(() => {
  const n = props.agent.context_window;
  if (!n || n <= 0) return '';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n % 1_000_000 === 0 ? 0 : 1)}M`;
  if (n >= 1_000) return `${Math.round(n / 1_000)}K`;
  return String(n);
});

const budgetLabel = computed(() => {
  const cents = props.agent.budget_monthly_cents;
  if (!cents || cents <= 0) return '';
  return `$${(cents / 100).toFixed(2)}`;
});

const capabilities = computed(() => {
  const s = props.agent.settings;
  if (!s) return [];
  const list: string[] = [];
  if (s.tools_enabled) list.push(t('scheduling.agentCard.capTools'));
  if (s.memory_enabled) list.push(t('scheduling.agentCard.capMemory'));
  if (s.subagents_enabled) list.push(t('scheduling.agentCard.capSubagents'));
  if (s.self_evolve) list.push(t('scheduling.agentCard.capSelfEvolve'));
  return list;
});
</script>

<style lang="sass">
.cron-agent-tooltip
  padding: 0
  border: 1px solid var(--nt-border-2)
  border-radius: var(--nt-radius-m)
  background: var(--nt-bg-2)
  color: var(--nt-text-1)
  box-shadow: var(--nt-shadow-depth)
  max-width: 340px
.cron-agent-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 240px
  padding: var(--nt-space-3)
  font-size: var(--nt-fs-caption)
  .mono
    font-family: var(--nt-font-mono)
    font-variant-numeric: tabular-nums
.cron-agent-card__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)
.cron-agent-card__name
  flex: 1
  min-width: 0
  overflow: hidden
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600
  text-overflow: ellipsis
  white-space: nowrap
.cron-agent-card__badge
  flex: none
  padding: 1px var(--nt-space-1)
  border: 1px solid var(--nt-border-2)
  border-radius: var(--nt-radius-s)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
.cron-agent-card__status
  flex: none
  padding: 1px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-micro)
  &.is-active
    background: color-mix(in srgb, var(--nt-success) 16%, transparent)
    color: var(--nt-success)
  &.is-inactive
    background: var(--nt-bg-3)
    color: var(--nt-text-3)
.cron-agent-card__key
  margin-top: calc(var(--nt-space-1) * -1)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
.cron-agent-card__grid
  display: grid
  grid-template-columns: auto 1fr
  gap: var(--nt-space-1) var(--nt-space-3)
  margin: 0
  dt
    color: var(--nt-text-3)
    white-space: nowrap
  dd
    margin: 0
    min-width: 0
    color: var(--nt-text-1)
    overflow-wrap: anywhere
.cron-agent-card__caps
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)
.cron-agent-card__cap
  padding: 0 var(--nt-space-1)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
.cron-agent-card__desc
  margin: 0
  padding-top: var(--nt-space-1)
  border-top: 1px solid var(--nt-border-1)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.45
  display: -webkit-box
  -webkit-line-clamp: 2
  -webkit-box-orient: vertical
  overflow: hidden
</style>
