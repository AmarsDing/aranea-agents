<template>
  <div class="ar-insp__wrap" :aria-label="t('agentRoster.insp.aria')">
    <!-- 固定头部：身份 + 快捷操作 -->
    <header class="ar-insp__top">
      <div class="ar-insp__head">
        <agent-avatar-q :icon="agent.icon" :alt="agent.display_name" size="40px" />
        <div class="ar-insp__title">
          <div class="ar-insp__name" :title="agent.display_name || agent.agent_key">
            {{ agent.display_name || agent.agent_key }}
          </div>
          <div class="ar-insp__tags">
            <span class="ar-role" :class="`ar-role--${role}`" :title="t(`agentRoster.roleHint.${role}`)">{{
              t(`agentRoster.role.${role}`)
            }}</span>
            <span class="ar-st" :class="`ar-st--${agent.status}`">
              <span class="ar-dot" aria-hidden="true" />{{
                t(`agentRoster.status.${agent.status === 'inactive' ? 'inactive' : 'active'}`)
              }}
            </span>
            <span v-if="agent.agent_kind === 'a2a_proxy'" class="ar-chip">{{ t('agentRoster.insp.a2aProxy') }}</span>
          </div>
        </div>
        <q-btn
          flat
          dense
          round
          size="sm"
          icon="close"
          :aria-label="t('agentRoster.insp.close')"
          @click="$emit('close')"
        />
      </div>

      <div class="ar-insp__toolbar" role="toolbar" :aria-label="t('agentRoster.insp.aria')">
        <button
          type="button"
          class="ar-insp__tool ar-insp__tool--primary"
          :aria-label="t('agentRoster.actions.quickConfig')"
          @click="$emit('quick-config', agent, 'overview')"
        >
          <q-icon name="tune" size="20px" aria-hidden="true" />
          <q-tooltip>{{ t('agentRoster.actions.quickConfig') }}</q-tooltip>
        </button>
        <router-link class="ar-insp__tool" :to="settingsLink()" :aria-label="t('agentRoster.insp.openSettings')">
          <q-icon name="settings" size="20px" aria-hidden="true" />
          <q-tooltip>{{ t('agentRoster.insp.openSettings') }}</q-tooltip>
        </router-link>
        <span class="ar-insp__tool-sep" aria-hidden="true" />
        <button
          type="button"
          class="ar-insp__tool"
          :class="{ 'ar-insp__tool--star': agent.is_favorite }"
          :aria-label="t(agent.is_favorite ? 'agentRoster.actions.unfavorite' : 'agentRoster.actions.favorite')"
          :aria-pressed="Boolean(agent.is_favorite)"
          @click="$emit('toggle-favorite', agent)"
        >
          <q-icon :name="agent.is_favorite ? 'star' : 'star_border'" size="20px" aria-hidden="true" />
          <q-tooltip>{{
            t(agent.is_favorite ? 'agentRoster.actions.unfavorite' : 'agentRoster.actions.favorite')
          }}</q-tooltip>
        </button>
        <button
          type="button"
          class="ar-insp__tool"
          :aria-label="t('agentRoster.actions.duplicate')"
          @click="$emit('duplicate', agent)"
        >
          <q-icon name="content_copy" size="19px" aria-hidden="true" />
          <q-tooltip>{{ t('agentRoster.actions.duplicate') }}</q-tooltip>
        </button>
        <button
          v-if="!agent.readonly"
          type="button"
          class="ar-insp__tool"
          :class="agent.status === 'inactive' ? 'ar-insp__tool--enable' : 'ar-insp__tool--disable'"
          :aria-label="t(agent.status === 'inactive' ? 'agentRoster.actions.enable' : 'agentRoster.actions.disable')"
          @click="$emit('set-status', agent, agent.status === 'inactive' ? 'active' : 'inactive')"
        >
          <q-icon
            :name="agent.status === 'inactive' ? 'play_circle_outline' : 'pause_circle_outline'"
            size="20px"
            aria-hidden="true"
          />
          <q-tooltip>{{
            t(agent.status === 'inactive' ? 'agentRoster.actions.enable' : 'agentRoster.actions.disable')
          }}</q-tooltip>
        </button>
        <button
          v-if="deletable"
          type="button"
          class="ar-insp__tool ar-insp__tool--danger"
          :aria-label="t('agentRoster.actions.delete')"
          @click="$emit('delete', agent)"
        >
          <q-icon name="delete_outline" size="20px" aria-hidden="true" />
          <q-tooltip>{{ t('agentRoster.actions.delete') }}</q-tooltip>
        </button>
      </div>
    </header>

    <!-- 滚动正文 -->
    <div class="ar-insp__scroll">
      <!-- 描述卡片 -->
      <div class="ar-insp__desc-card">
        <p class="ar-insp__desc">{{ agent.agent_description || t('agentRoster.insp.noDescription') }}</p>
        <button type="button" class="ar-link ar-insp__desc-edit" @click="$emit('quick-config', agent, 'overview')">
          {{ t('agentRoster.insp.editDesc') }}
        </button>
      </div>

      <!-- 运行概览：2×2 指标格 -->
      <section class="ar-sec">
        <div class="ar-sec__head">
          <h3 class="ar-sec__t">{{ t('agentRoster.insp.runtime') }}</h3>
          <button type="button" class="ar-link ar-sec__act" @click="$emit('quick-config', agent, 'settings')">
            {{ t('agentRoster.insp.quickEdit') }}
          </button>
        </div>
        <div class="ar-kpi-grid">
          <div class="ar-kpi" :title="`${agent.provider || '—'} / ${agent.model || '—'}`">
            <span class="ar-kpi__k">{{ t('agentRoster.insp.model') }}</span>
            <span class="ar-kpi__v ar-mono">{{ agent.model || '—' }}</span>
            <span class="ar-kpi__sub">{{ agent.provider || '—' }}</span>
          </div>
          <div class="ar-kpi">
            <span class="ar-kpi__k">{{ t('agentRoster.insp.context') }}</span>
            <span class="ar-kpi__v ar-num">{{ formatContext(agent.context_window) }}</span>
            <span class="ar-kpi__sub">{{ promptModeLabel(agent.system_prompt_mode) }}</span>
          </div>
          <div class="ar-kpi ar-kpi--wide">
            <span class="ar-kpi__k">{{ t('agentRoster.insp.lastRun') }}</span>
            <span class="ar-kpi__v" :class="{ 'ar-bad': agent.last_run_status === 'failed' }">{{ runLabel }}</span>
          </div>
        </div>
      </section>

      <!-- 深度优化：能力与装配菜单（带实时状态与快捷入口） -->
      <section class="ar-sec">
        <div class="ar-sec__head">
          <h3 class="ar-sec__t">{{ t('agentRoster.insp.assembly') }}</h3>
          <button type="button" class="ar-link ar-sec__act" @click="$emit('quick-config', agent, 'capabilities')">
            {{ t('agentRoster.insp.configCaps') }}
          </button>
        </div>
        <nav class="ar-cap-menu" :aria-label="t('agentRoster.insp.assembly')">
          <router-link v-for="item in capabilityMenu" :key="item.key" class="ar-cap-item" :to="settingsLink(item.key)">
            <span class="ar-cap-item__ic" :class="item.tone ? `ar-cap-item__ic--${item.tone}` : undefined">
              <q-icon :name="item.icon" size="16px" aria-hidden="true" />
            </span>
            <span class="ar-cap-item__label">{{ t(`agentRoster.tabs.${item.key}`) }}</span>
            <span
              v-if="item.badge"
              class="ar-cap-item__badge"
              :class="item.badgeTone ? `ar-cap-item__badge--${item.badgeTone}` : undefined"
            >
              {{ item.badge }}
            </span>
            <q-icon name="chevron_right" size="16px" class="ar-cap-item__chev" aria-hidden="true" />
          </router-link>
        </nav>
      </section>

      <!-- 汇报关系与归属 -->
      <section class="ar-sec">
        <h3 class="ar-sec__t">{{ t('agentRoster.insp.reporting') }}</h3>
        <div class="ar-org-box">
          <div class="ar-org-row">
            <span class="ar-org-row__k">{{ t('agentRoster.insp.belongs') }}</span>
            <div class="ar-org-row__v">
              <template v-if="path.length">
                <template v-for="(node, i) in path" :key="node.id">
                  <span v-if="i" class="ar-sep" aria-hidden="true">›</span>
                  <button
                    v-if="node.level !== 'position'"
                    type="button"
                    class="ar-link"
                    @click="$emit('scope', node.id)"
                  >
                    {{ node.name }}
                  </button>
                  <span v-else>{{ node.name }}</span>
                </template>
              </template>
              <span v-else>{{ role === 'butler' ? t('agentRoster.butlers') : t('agentRoster.unassigned') }}</span>
            </div>
          </div>

          <div v-if="boss" class="ar-org-row">
            <span class="ar-org-row__k">{{ t('agentRoster.insp.reportsTo') }}</span>
            <button type="button" class="ar-boss-chip" @click="$emit('open', boss)">
              <agent-avatar-q :icon="boss.icon" :alt="boss.display_name" size="20px" />
              <span>{{ boss.display_name }}</span>
            </button>
          </div>

          <div v-if="reports !== null" class="ar-org-row">
            <span class="ar-org-row__k">{{ t('agentRoster.insp.reports') }}</span>
            <button type="button" class="ar-link ar-num" @click="$emit('scope', reportsScope)">
              {{ t('agentRoster.insp.reportsCount', { n: reports }) }}
            </button>
          </div>
        </div>
      </section>

      <!-- 折叠档案：低频元信息与标识 ID 收纳在此 -->
      <details class="ar-sec ar-fold">
        <summary class="ar-fold__sum">
          <span>{{ t('agentRoster.insp.profile') }}</span>
          <span class="ar-fold__meta">{{ sourceLabel }}</span>
          <q-icon name="expand_more" size="16px" class="ar-fold__ic" aria-hidden="true" />
        </summary>
        <div class="ar-fold__body">
          <p v-if="note" class="ar-hint ar-fold__note">{{ note }}</p>
          <dl class="ar-facts">
            <div>
              <dt>{{ t('agentRoster.insp.source') }}</dt>
              <dd>{{ sourceLabel }}</dd>
            </div>
            <div>
              <dt>{{ t('agentRoster.insp.agentKey') }}</dt>
              <dd>
                <button
                  type="button"
                  class="ar-insp__key ar-mono"
                  :title="t('agentRoster.actions.copyKey')"
                  @click="$emit('copy-key', agent.agent_key)"
                >
                  {{ agent.agent_key }} <q-icon name="content_copy" size="12px" aria-hidden="true" />
                </button>
              </dd>
            </div>
            <div v-if="agent.created_by">
              <dt>{{ t('agentRoster.insp.creator') }}</dt>
              <dd class="ar-mono">{{ agent.created_by }}</dd>
            </div>
            <div>
              <dt>{{ t('agentRoster.insp.created') }}</dt>
              <dd class="ar-num">{{ formatDateTime(agent.created_at) || '—' }}</dd>
            </div>
            <div>
              <dt>{{ t('agentRoster.insp.updated') }}</dt>
              <dd class="ar-num">{{ formatDateTime(agent.updated_at) || '—' }}</dd>
            </div>
          </dl>
        </div>
      </details>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Agent } from '../../features/agents/types';
import type { RosterRole, RosterScope } from '../../features/agents/roster';
import type { PlatformResourceTreeNode } from '../../features/platform/types';
import { relativeTime } from '../../features/monitor/eventView';
import { formatContext, promptModeLabel } from './agentUi';
import type { QuickConfigTab } from './AgentQuickConfigDialog.vue';
import AgentAvatarQ from '../avatar/AgentAvatarQ.vue';

const props = defineProps<{
  agent: Agent;
  detail?: Agent | null;
  role: RosterRole;
  path: PlatformResourceTreeNode[];
  boss?: Agent;
  /** 领导岗的下属人数；非领导岗为 null */
  reports: number | null;
  reportsScope: RosterScope;
  deletable: boolean;
}>();

defineEmits<{
  close: [];
  open: [agent: Agent];
  'quick-config': [agent: Agent, tab?: QuickConfigTab];
  scope: [scope: RosterScope];
  'copy-key': [key: string];
  'toggle-favorite': [agent: Agent];
  duplicate: [agent: Agent];
  'set-status': [agent: Agent, status: 'active' | 'inactive'];
  delete: [agent: Agent];
}>();

const { t, te } = useI18n();

type CapMenuItem = {
  key: 'files' | 'skills' | 'memory' | 'evolution' | 'hooks' | 'permissions' | 'a2a';
  icon: string;
  tone?: 'accent' | 'ai' | 'warn';
  badge?: string;
  badgeTone?: 'on' | 'off' | 'warn';
};

const capabilityMenu = computed<CapMenuItem[]>(() => {
  const full = props.detail?.id === props.agent.id ? props.detail : null;
  const s = full?.settings;
  const files = full?.files;
  const pendingEvo = props.agent.pending_evolution_count ?? 0;
  const budgetCents = props.agent.budget_monthly_cents ?? 0;

  return [
    {
      key: 'files',
      icon: 'description',
      tone: 'accent',
      badge: files ? t('agentRoster.insp.fileCount', { n: files.length }) : undefined,
    },
    {
      key: 'skills',
      icon: 'build',
      tone: 'accent',
      badge: s
        ? s.tools_enabled
          ? s.tools_profile || t('agentRoster.insp.stateOn')
          : t('agentRoster.insp.stateOff')
        : undefined,
      badgeTone: s ? (s.tools_enabled ? 'on' : 'off') : undefined,
    },
    {
      key: 'memory',
      icon: 'psychology',
      tone: 'ai',
      badge: s ? t(s.memory_enabled ? 'agentRoster.insp.stateOn' : 'agentRoster.insp.stateOff') : undefined,
      badgeTone: s ? (s.memory_enabled ? 'on' : 'off') : undefined,
    },
    {
      key: 'evolution',
      icon: 'auto_awesome',
      tone: pendingEvo > 0 ? 'warn' : 'ai',
      badge:
        pendingEvo > 0
          ? t('agentRoster.insp.evolutionPending', { n: pendingEvo })
          : s
            ? t(s.self_evolve ? 'agentRoster.insp.stateOn' : 'agentRoster.insp.stateOff')
            : undefined,
      badgeTone: pendingEvo > 0 ? 'warn' : s ? (s.self_evolve ? 'on' : 'off') : undefined,
    },
    {
      key: 'hooks',
      icon: 'webhook',
    },
    {
      key: 'permissions',
      icon: 'savings',
      badge: budgetCents > 0 ? `$${(budgetCents / 100).toFixed(0)}/m` : undefined,
    },
    {
      key: 'a2a',
      icon: 'hub',
      badge:
        props.agent.agent_kind === 'a2a_proxy'
          ? t('agentRoster.insp.a2aProxy')
          : props.agent.a2a_endpoint_enabled
            ? t('agentRoster.insp.a2aEndpoint')
            : t('agentRoster.insp.a2aOff'),
      badgeTone: props.agent.agent_kind === 'a2a_proxy' || props.agent.a2a_endpoint_enabled ? 'on' : 'off',
    },
  ];
});

/** 本地时间 YYYY-MM-DD HH:mm（toLocaleString 在不同系统上会出 09/11/2026 这种有歧义的写法） */
function formatDateTime(iso?: string) {
  const d = iso ? new Date(iso) : null;
  if (!d || Number.isNaN(d.getTime())) return '';
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function settingsLink(tab?: string) {
  return tab ? `/agents/${props.agent.id}/settings?tab=${tab}` : `/agents/${props.agent.id}/settings`;
}

const note = computed(() => {
  if (props.deletable) return '';
  if (props.agent.kind === 'ecosystem_preset') return t('agentRoster.insp.presetNote');
  return t('agentRoster.insp.builtinNote');
});

const sourceLabel = computed(() => {
  const s = props.agent.source ?? '';
  return te(`agentRoster.source.${s}`) ? t(`agentRoster.source.${s}`) : s || '—';
});

const runLabel = computed(() => {
  const s = props.agent.last_run_status ?? '';
  const when = relativeTime(t, props.agent.last_run_at);
  if (!when && (!s || s === 'idle')) return t('agentRoster.never');
  const label = te(`agentRoster.run.${s}`) ? t(`agentRoster.run.${s}`) : s;
  return when ? `${label} · ${when}` : label;
});
</script>
