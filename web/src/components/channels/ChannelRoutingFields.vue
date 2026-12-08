<!--
  Channel 路由目标：默认回复对象（Agent / 团队）+ 会话隔离 + 按会话分流规则。
-->
<template>
  <div class="channel-routing-fields">
    <div class="ch-routing-target">
      <span class="ch-field__label">{{ t('channelEditor.routingTargetLabel') }}</span>
      <div class="cap-seg" role="group" :aria-label="t('channelEditor.routingTargetLabel')">
        <button
          v-for="opt in channelRoutingTargetToggleOptions"
          :key="opt.value"
          type="button"
          :aria-pressed="targetType === opt.value"
          @click="targetType = opt.value"
        >
          {{
            opt.value === 'team'
              ? t('channelEditor.routingRulesTargetTypeTeam')
              : t('channelEditor.routingRulesTargetTypeAgent')
          }}
        </button>
      </div>
    </div>

    <div class="ch-form-grid">
      <channel-config-row
        v-if="targetType === 'agent'"
        :label="t('channelEditor.routingAgentLabel')"
        field-key="default_agent_id"
        :status="!agentId ? t('channelEditor.status.required') : ''"
        :status-tone="!agentId ? 'required' : ''"
      >
        <q-select
          v-model="agentId"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="agentOptions"
          :loading="loading"
          :disable="loading || !agentOptions.length"
          :placeholder="t('channelEditor.routingAgentPlaceholder')"
        />
      </channel-config-row>

      <channel-config-row
        v-else
        :label="t('channelEditor.routingTeamLabel')"
        field-key="default_team_id"
        :status="!teamId ? t('channelEditor.status.required') : ''"
        :status-tone="!teamId ? 'required' : ''"
      >
        <q-select
          v-model="teamId"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="teamOptions"
          :loading="loading"
          :disable="loading || !teamOptions.length"
          :placeholder="t('channelEditor.routingTeamPlaceholder')"
        />
      </channel-config-row>

      <channel-config-row
        :label="t('channelEditor.dmScopeLabel')"
        field-key="dm_scope"
        :help="{ description: t('channelEditor.dmScopeHint') }"
      >
        <q-select v-model="dmScope" dense outlined emit-value map-options options-dense :options="dmScopeOptions" />
      </channel-config-row>
    </div>

    <div
      v-if="targetType === 'agent' && agentId && routingAgentProvider && routingAgentModel"
      class="ch-model-check"
      :class="routingAgentModelClass"
      :role="routingAgentModelOk === false ? 'alert' : 'status'"
    >
      <q-icon :name="routingAgentModelIcon" size="16px" class="ch-model-check__icon" aria-hidden="true" />
      <span class="ch-model-check__text">
        <template v-if="routingAgentModelChecking">
          {{ t('channelEditor.routingAgentModelChecking') }}
        </template>
        <template v-else-if="routingAgentModelOk === true">
          {{ t('channelEditor.routingAgentModelOk', { provider: routingAgentProvider, model: routingAgentModel }) }}
        </template>
        <template v-else-if="routingAgentModelOk === false">
          {{
            t('channelEditor.routingAgentModelFail', {
              provider: routingAgentProvider,
              model: routingAgentModel,
              detail: routingAgentModelMessage || t('channelEditor.routingAgentModelFailDefault'),
            })
          }}
        </template>
      </span>
    </div>

    <channel-routing-rules-editor v-model="routingRules" :agents="agents" :teams="teams" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import ChannelConfigRow from './ChannelConfigRow.vue';
import ChannelRoutingRulesEditor, { type ChannelRoutingRulePayload } from './ChannelRoutingRulesEditor.vue';
import type { Agent } from '../../features/agents/types';
import {
  channelAgentSelectOptions,
  channelRoutingTargetToggleOptions,
  channelTeamSelectOptions,
  type ChannelRoutingTargetType,
} from '../../domain/channel';
import type { Team } from '../../features/teams/types';

const { t } = useI18n();

const targetType = defineModel<ChannelRoutingTargetType>('targetType', { required: true });
const agentId = defineModel<string>('agentId', { required: true });
const teamId = defineModel<string>('teamId', { required: true });
const dmScope = defineModel<string>('dmScope', { required: true });
const routingRules = defineModel<ChannelRoutingRulePayload[]>('routingRules', { required: true });

const dmScopeOptions = computed(() => [
  { label: t('channelEditor.dmScope.perChannelPeer'), value: 'per-channel-peer' },
  { label: t('channelEditor.dmScope.main'), value: 'main' },
]);

const props = withDefaults(
  defineProps<{
    agents: Agent[];
    teams: Team[];
    loading?: boolean;
    routingAgentProvider?: string;
    routingAgentModel?: string;
    routingAgentModelChecking?: boolean;
    routingAgentModelOk?: boolean | null;
    routingAgentModelMessage?: string;
  }>(),
  {
    loading: false,
    routingAgentProvider: '',
    routingAgentModel: '',
    routingAgentModelChecking: false,
    routingAgentModelOk: null,
    routingAgentModelMessage: '',
  },
);

const agentOptions = computed(() => channelAgentSelectOptions(props.agents));
const teamOptions = computed(() => channelTeamSelectOptions(props.teams));

const routingAgentModelClass = computed(() => {
  if (props.routingAgentModelChecking) return 'ch-model-check--info';
  if (props.routingAgentModelOk === true) return 'ch-model-check--ok';
  if (props.routingAgentModelOk === false) return 'ch-model-check--danger';
  return 'ch-model-check--info';
});

const routingAgentModelIcon = computed(() => {
  if (props.routingAgentModelChecking) return 'sync';
  if (props.routingAgentModelOk === true) return 'check_circle';
  if (props.routingAgentModelOk === false) return 'error_outline';
  return 'info_outline';
});
</script>
