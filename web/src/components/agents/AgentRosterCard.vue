<template>
  <article
    class="ar-card"
    :class="{ 'ar-card--on': active, 'ar-card--off': agent.status === 'inactive' }"
    role="button"
    tabindex="0"
    :aria-pressed="active"
    @click="$emit('open', agent)"
    @dblclick="$emit('inspect-dialog', agent)"
    @keydown.enter.self="$emit('open', agent)"
    @keydown.space.self.prevent="$emit('open', agent)"
  >
    <div class="ar-card__head">
      <agent-avatar-q :icon="agent.icon" :alt="agent.display_name" size="32px" />
      <div class="ar-card__title-wrap">
        <div class="ar-card__name-row">
          <button
            type="button"
            class="ar-row__name-btn ar-card__name"
            :title="t('agentRoster.actions.quickViewHint')"
            @click.stop="$emit('inspect-dialog', agent)"
          >
            {{ agent.display_name || agent.agent_key }}
          </button>
          <q-icon v-if="agent.is_favorite" name="star" size="14px" class="ar-star" aria-hidden="true" />
          <q-icon v-if="agent.readonly" name="lock" size="12px" class="ar-row__lock" aria-hidden="true" />
        </div>
        <div class="ar-card__meta">
          <span class="ar-role" :class="`ar-role--${role}`">{{ t(`agentRoster.role.${role}`) }}</span>
          <span class="ar-st" :class="`ar-st--${agent.status}`">
            <span class="ar-dot" aria-hidden="true" />{{
              t(`agentRoster.status.${agent.status === 'inactive' ? 'inactive' : 'active'}`)
            }}
          </span>
        </div>
      </div>
      <span v-if="selectable" class="ar-card__check" @click.stop>
        <q-checkbox
          dense
          :model-value="selected"
          :aria-label="t('agentRoster.actions.select', { name: agent.display_name })"
          @update:model-value="$emit('toggle-select', agent.id)"
        />
      </span>
    </div>

    <p class="ar-card__desc" :class="{ 'ar-card__desc--empty': !summaryText }">
      {{ summaryText || t('agentRoster.insp.noDescription') }}
    </p>

    <div class="ar-card__foot" @click.stop>
      <span class="ar-model-pill ar-mono" :title="`${agent.provider} / ${agent.model}`">{{ agent.model || '—' }}</span>
      <span class="ar-sp" />
      <button type="button" class="ar-card__cfg" @click="$emit('inspect-dialog', agent)">
        <q-icon name="tune" size="14px" aria-hidden="true" />
        <span>{{ t('agentRoster.actions.quickConfigShort') }}</span>
      </button>
    </div>
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent } from '../../features/agents/types';
import type { RosterRole } from '../../features/agents/roster';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';

const props = defineProps<{
  agent: Agent;
  role: RosterRole;
  active: boolean;
  selected: boolean;
  selectable: boolean;
}>();

defineEmits<{
  open: [agent: Agent];
  'inspect-dialog': [agent: Agent];
  'toggle-select': [id: string];
}>();

const { t } = useI18n();
const summaryText = computed(() => props.agent.agent_description?.trim() || '');
</script>
