<!--
  Cron 表单：目标类型（纯展示子块，v-model:form + props）。
-->
<template>
  <!-- 系统内置任务（模型目录同步等）没有 Agent / Team 可选，只读展示，计划和开关照常可改 -->
  <q-input
    v-if="systemLabel"
    :model-value="$t('scheduling.system.fullLabel', { label: systemLabel })"
    class="cron-field app-grid-span-full"
    dense
    outlined
    readonly
    :label="$t('scheduling.form.target')"
  />
  <template v-else>
    <div class="app-grid-span-full">
      <div class="section-label q-mb-sm">{{ $t('channelEditor.routingRulesTargetType') }}</div>
      <q-btn-toggle
        v-model="form.target_type"
        spread
        no-caps
        unelevated
        toggle-color="primary"
        class="cron-btn-toggle"
        :options="cronTargetToggleOptions"
      />
    </div>

    <q-select
      v-if="form.target_type === 'agent'"
      v-model="form.agent_id"
      class="cron-field app-grid-span-full app-field-md"
      dense
      outlined
      clearable
      emit-value
      map-options
      label="Agent"
      :hint="$t('scheduling.form.defaultAgent')"
      :options="agentOptions"
    />
    <q-select
      v-else
      v-model="form.team_id"
      class="cron-field app-grid-span-full app-field-md"
      dense
      outlined
      emit-value
      map-options
      label="Team *"
      :options="teamOptions"
      :rules="[cronTeamRule]"
    />
  </template>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import type { Agent } from '../../features/agents/types';
import type { CronTaskFormValue } from '../../features/cron/types';
import type { Team } from '../../features/teams/types';
import {
  cronAgentSelectOptions,
  cronSystemTargetLabel,
  cronTargetToggleOptions,
  cronTeamRule,
  cronTeamSelectOptions,
} from './cronTaskUtils';

const form = defineModel<CronTaskFormValue>('form', { required: true });

const props = defineProps<{
  agents: Agent[];
  teams: Team[];
}>();

const systemLabel = computed(() => cronSystemTargetLabel(form.value.target_type));
const agentOptions = computed(() => cronAgentSelectOptions(props.agents));
const teamOptions = computed(() => cronTeamSelectOptions(props.teams));
</script>
