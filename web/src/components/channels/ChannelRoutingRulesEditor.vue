<template>
  <div class="channel-routing-rules">
    <div class="ch-rules__head">
      <div class="ch-field__label-group">
        <span class="ch-field__label">{{ t('channelEditor.routingRulesLabel') }}</span>
        <button type="button" class="app-hint-btn" :aria-label="t('channelEditor.fieldHelpAria')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip max-width="340px" anchor="top middle" self="bottom middle" :offset="[0, 6]">
            {{ t('channelEditor.routingRulesHelp') }}
          </q-tooltip>
        </button>
      </div>
      <q-btn
        flat
        dense
        no-caps
        color="primary"
        icon="add"
        :label="t('channelEditor.routingRulesAdd')"
        @click="addRule"
      />
    </div>

    <div v-if="rules.length" class="ch-rules__list">
      <div v-for="rule in rules" :key="rule.id" class="ch-rule-row">
        <q-input
          v-model="rule.peer_pattern"
          dense
          outlined
          class="cap-mono"
          :label="t('channelEditor.routingRulesPeerPattern')"
          :placeholder="t('channelEditor.routingRulesPeerPatternHint')"
          @update:model-value="emitRules"
        />
        <q-select
          v-model="rule.target_type"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('channelEditor.routingRulesTargetType')"
          :options="targetTypeOptions"
          @update:model-value="onTargetTypeChange(rule)"
        />
        <q-select
          v-if="rule.target_type === 'agent'"
          v-model="rule.agent_id"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('channelEditor.routingRulesTargetLabel')"
          :options="agentOptions"
          @update:model-value="emitRules"
        />
        <q-select
          v-else
          v-model="rule.team_id"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :label="t('channelEditor.routingRulesTargetLabel')"
          :options="teamOptions"
          @update:model-value="emitRules"
        />
        <q-btn
          flat
          dense
          round
          icon="delete_outline"
          color="negative"
          :aria-label="t('connect.common.remove')"
          @click="removeRule(rule.id)"
        >
          <q-tooltip>{{ t('connect.common.remove') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <div v-else class="ch-rules__empty">
      {{ t('channelEditor.rulesEmptyHint') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent } from '../../features/agents/types';
import { channelAgentSelectOptions, channelTeamSelectOptions } from '../../domain/channel';
import type { Team } from '../../features/teams/types';

export type ChannelRoutingRuleRow = {
  id: string;
  peer_pattern: string;
  target_type: 'agent' | 'team';
  agent_id: string;
  team_id: string;
};

export type ChannelRoutingRulePayload = {
  peer_pattern: string;
  agent_id?: string;
  team_id?: string;
};

const props = defineProps<{
  modelValue: ChannelRoutingRulePayload[];
  agents: Agent[];
  teams: Team[];
}>();

const emit = defineEmits<{
  'update:modelValue': [value: ChannelRoutingRulePayload[]];
}>();

const { t } = useI18n();
const rules = ref<ChannelRoutingRuleRow[]>([]);

const agentOptions = computed(() => channelAgentSelectOptions(props.agents));
const teamOptions = computed(() => channelTeamSelectOptions(props.teams));
const targetTypeOptions = computed(() => [
  { label: t('channelEditor.routingRulesTargetTypeAgent'), value: 'agent' },
  { label: t('channelEditor.routingRulesTargetTypeTeam'), value: 'team' },
]);

function syncFromProps() {
  rules.value = (props.modelValue ?? []).map((raw, idx) => ({
    id: `rule-${idx}-${raw.peer_pattern}`,
    peer_pattern: String(raw.peer_pattern ?? ''),
    target_type: raw.team_id ? 'team' : 'agent',
    agent_id: String(raw.agent_id ?? ''),
    team_id: String(raw.team_id ?? ''),
  }));
}

function toPayload(rows: ChannelRoutingRuleRow[]): ChannelRoutingRulePayload[] {
  return rows
    .filter((r) => r.peer_pattern.trim())
    .map((r) => ({
      peer_pattern: r.peer_pattern.trim(),
      ...(r.target_type === 'team' ? { team_id: r.team_id.trim() } : { agent_id: r.agent_id.trim() }),
    }));
}

function payloadKeyOf(rule: ChannelRoutingRulePayload): string {
  const peer = (rule.peer_pattern ?? '').trim();
  const team = (rule.team_id ?? '').trim();
  return team ? `${peer}→team:${team}` : `${peer}→agent:${(rule.agent_id ?? '').trim()}`;
}

function samePayload(a: ChannelRoutingRulePayload[], b: ChannelRoutingRulePayload[]): boolean {
  const fa = a.filter((r) => (r.peer_pattern ?? '').trim());
  const fb = b.filter((r) => (r.peer_pattern ?? '').trim());
  return fa.length === fb.length && fa.every((r, i) => payloadKeyOf(r) === payloadKeyOf(fb[i]!));
}

watch(
  () => props.modelValue,
  (val) => {
    // 本地 emit 回显时跳过重同步：否则新增的空行会被过滤后丢弃（按钮“无响应”），
    // 且输入过程中 key 随 peer_pattern 变化导致输入框重建失焦。
    if (samePayload(val ?? [], toPayload(rules.value))) return;
    syncFromProps();
  },
  { immediate: true, deep: true },
);

function emitRules() {
  emit('update:modelValue', toPayload(rules.value));
}

function addRule() {
  rules.value.push({
    id: `rule-${Date.now()}`,
    peer_pattern: '',
    target_type: 'agent',
    agent_id: '',
    team_id: '',
  });
  emitRules();
}

function removeRule(id: string) {
  rules.value = rules.value.filter((r) => r.id !== id);
  emitRules();
}

function onTargetTypeChange(rule: ChannelRoutingRuleRow) {
  if (rule.target_type === 'agent') {
    rule.team_id = '';
  } else {
    rule.agent_id = '';
  }
  emitRules();
}
</script>
