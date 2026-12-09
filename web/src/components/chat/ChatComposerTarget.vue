<template>
  <!-- 交给谁：精灵（默认）/ 编码工具（直接派，不经精灵）/ 同事与团队。样稿 2026-12-08-composer-dispatch-bar -->
  <span class="cct">
    <button
      type="button"
      class="composer-model-btn cct-pill"
      :class="{ 'composer-model-btn--open': open, [`cct-pill--${target.kind}`]: true }"
      :aria-label="t('chat.to.label')"
      :aria-expanded="open"
      data-test="composer-target"
    >
      <span class="cct-pill__dot" aria-hidden="true" />
      <span class="composer-model-btn__name">{{ pillLabel }}</span>
      <q-icon name="expand_more" size="14px" class="composer-model-btn__arrow" aria-hidden="true" />
      <q-tooltip v-if="!open" :delay="350">{{ t('chat.to.label') }} · {{ pillLabel }}</q-tooltip>

      <q-menu
        ref="menuRef"
        v-model="open"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="composer-model-menu"
        @before-show="load"
        @click.stop
      >
        <div class="composer-model-popover cct-pop">
          <q-list dense class="composer-model-list" role="listbox" :aria-label="t('chat.to.label')">
            <q-item
              clickable
              :active="target.kind === 'spirit'"
              class="composer-model-item"
              role="option"
              :aria-selected="target.kind === 'spirit'"
              @click="pickSpirit"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">
                  <span class="ellipsis">{{ t('chat.to.spirit') }}</span>
                  <span class="cct-badge">{{ t('chat.to.default') }}</span>
                </q-item-label>
                <q-item-label caption class="composer-model-item__cap">{{ t('chat.to.spiritCaption') }}</q-item-label>
              </q-item-section>
              <q-item-section v-if="target.kind === 'spirit'" side>
                <q-icon name="check" size="14px" class="composer-model-item__check" />
              </q-item-section>
            </q-item>

            <q-item-label header class="cct-group">{{ t('chat.to.tools') }}</q-item-label>
            <q-item v-if="loading && !tools.length" dense>
              <q-item-section><q-skeleton type="text" /></q-item-section>
            </q-item>
            <p v-else-if="loadError" class="cct-empty" role="alert">{{ loadError }}</p>
            <p v-else-if="!tools.length" class="cct-empty">{{ t('chat.to.noTools') }}</p>
            <q-item
              v-for="a in tools"
              :key="a.agentKey"
              clickable
              :disable="busy(a)"
              :active="isTool(a.agentKey ?? '')"
              class="composer-model-item"
              role="option"
              :aria-selected="isTool(a.agentKey ?? '')"
              @click="pickTool(a)"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">
                  <span class="ellipsis">{{ a.displayName || a.agentKey }}</span>
                  <span v-if="a.agentKey === recommended" class="cct-badge cct-badge--rec">{{
                    t('chat.to.recommended')
                  }}</span>
                </q-item-label>
                <q-item-label caption class="composer-model-item__cap cct-num">{{ captionOf(a) }}</q-item-label>
              </q-item-section>
              <q-item-section v-if="isTool(a.agentKey ?? '')" side>
                <q-icon name="check" size="14px" class="composer-model-item__check" />
              </q-item-section>
            </q-item>

            <q-item-label header class="cct-group">{{ t('chat.to.peers') }}</q-item-label>
            <div v-if="peers.length > 8" class="cct-search">
              <q-input v-model="query" dense borderless clearable :placeholder="t('chat.to.search')" @click.stop>
                <template #prepend><q-icon name="search" size="16px" /></template>
              </q-input>
            </div>
            <q-item
              v-for="p in shownPeers"
              :key="`${p.kind}:${p.id}`"
              clickable
              :active="isPeer(p)"
              class="composer-model-item"
              role="option"
              :aria-selected="isPeer(p)"
              @click="pickPeer(p)"
            >
              <q-item-section>
                <q-item-label class="composer-model-item__name">
                  <span class="ellipsis">{{ p.name }}</span>
                </q-item-label>
                <q-item-label caption class="composer-model-item__cap">{{ p.caption }}</q-item-label>
              </q-item-section>
              <q-item-section v-if="isPeer(p)" side>
                <q-icon name="check" size="14px" class="composer-model-item__check" />
              </q-item-section>
            </q-item>
            <p v-if="!loading && !shownPeers.length" class="cct-empty">{{ t('chat.to.noPeers') }}</p>
          </q-list>
        </div>
      </q-menu>
    </button>
    <!-- 不经精灵时说一句会发生什么（收在感叹号里，不常驻） -->
    <AppHintTip v-if="target.kind !== 'spirit'" :text="hint" />
  </span>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue';
import type { QMenu } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../common/AppHintTip.vue';
import { listAgents } from '../../features/agents/api';
import { listTeams } from '../../features/teams/api';
import { SPIRIT_AGENT_KEY } from '../../features/spirit/types';
import { targetCaption } from '../../features/conversations/dispatchTargets';
import {
  SPIRIT_TARGET,
  loadDispatchData,
  toolTargetOf,
  type ComposerTarget,
  type PeerTarget,
} from '../../features/chat/composerTarget';
import type { CodingProject, DispatchTarget } from '../../services/kratos/agentbridge/v1';
import { parseKratosApiError } from '../../utils/kratosError';

const props = defineProps<{ target: ComposerTarget }>();
const emit = defineEmits<{ 'update:target': [value: ComposerTarget] }>();
const { t } = useI18n();

type Peer = PeerTarget & { caption: string };

const open = ref(false);
const menuRef = ref<QMenu | null>(null);
const loading = ref(false);
const loadError = ref('');
const tools = ref<DispatchTarget[]>([]);
const projects = ref<CodingProject[]>([]);
const recommended = ref('');
const peers = ref<Peer[]>([]);
const query = ref('');

const pillLabel = computed(() => (props.target.kind === 'spirit' ? t('chat.to.spirit') : props.target.name));
const hint = computed(() => {
  const who = props.target.kind === 'spirit' ? '' : props.target.name;
  return props.target.kind === 'tool' ? t('chat.to.toolHint', { who }) : t('chat.to.peerHint', { who });
});

const isTool = (key: string) => props.target.kind === 'tool' && props.target.agentKey === key;
const isPeer = (p: Peer) =>
  (props.target.kind === 'agent' || props.target.kind === 'team') &&
  props.target.kind === p.kind &&
  props.target.id === p.id;
/** 手上任务已满（两个在做）的工具不能再派 */
const busy = (a: DispatchTarget) => (a.activeTasks ?? 0) >= 2 || !a.enabled;
const captionOf = (a: DispatchTarget) => targetCaption(a, t);

const shownPeers = computed(() => {
  const q = (query.value ?? '').trim().toLowerCase();
  const list = q ? peers.value.filter((p) => p.name.toLowerCase().includes(q)) : peers.value;
  return list.slice(0, 12);
});

let loaded = false;
async function load() {
  if (loading.value) return;
  loading.value = true;
  loadError.value = '';
  try {
    const [data, agents, teams] = await Promise.all([
      loadDispatchData(!loaded),
      loaded && peers.value.length ? Promise.resolve(null) : listAgents({}).catch(() => []),
      loaded && peers.value.length ? Promise.resolve(null) : listTeams().catch(() => []),
    ]);
    tools.value = (data.agents ?? []).filter((a) => a.enabled);
    projects.value = data.projects ?? [];
    recommended.value = data.recommendedAgentKey ?? '';
    if (agents && teams) {
      peers.value = [
        ...agents
          .filter((a) => a.agent_key !== SPIRIT_AGENT_KEY)
          .map((a) => ({
            kind: 'agent' as const,
            id: a.id,
            key: a.agent_key,
            name: a.display_name || a.agent_key,
            caption: t('chat.to.agentCaption'),
          })),
        ...teams.map((tm) => ({
          kind: 'team' as const,
          id: tm.id,
          key: '',
          name: tm.display_name || tm.team_key || tm.id,
          caption: t('chat.to.teamCaption'),
        })),
      ];
    }
    loaded = true;
  } catch (err) {
    loadError.value = parseKratosApiError(err).message || t('chat.to.loadFailed');
  } finally {
    loading.value = false;
    // 内容是打开后才取到的：取到后按新高度重新摆位置（向上展开，不越出窗口）
    await nextTick();
    menuRef.value?.updatePosition();
  }
}

function pickSpirit() {
  emit('update:target', SPIRIT_TARGET);
  open.value = false;
}

function pickTool(a: DispatchTarget) {
  if (busy(a)) return;
  // 再选同一个工具：保留已选的项目 / 档位 / 模型
  if (!isTool(a.agentKey ?? '')) emit('update:target', toolTargetOf(a, projects.value));
  open.value = false;
}

function pickPeer(p: Peer) {
  emit('update:target', { kind: p.kind, id: p.id, key: p.key, name: p.name });
  open.value = false;
}
</script>

<style lang="sass">
.cct
  display: inline-flex
  flex: 0 1 auto
  align-items: center
  gap: 2px
  min-width: 72px

.cct-pill
  color: var(--nt-text-0)

.cct-pill__dot
  flex: none
  width: 8px
  height: 8px
  border-radius: 999px
  background: var(--nt-accent)

.cct-pill--tool .cct-pill__dot
  background: var(--nt-success)

.cct-pill--agent .cct-pill__dot,
.cct-pill--team .cct-pill__dot
  background: var(--nt-ai)

.cct-pop
  width: min(calc(100vw - 24px), 340px)
  max-height: min(420px, calc(100vh - 160px))

  .composer-model-list
    overflow-y: auto

.cct-group
  padding: 8px 12px 2px
  min-height: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.cct-badge
  flex: none
  margin-left: 6px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  font-weight: 400

.cct-badge--rec
  color: var(--nt-accent)

.cct-num
  font-variant-numeric: tabular-nums

.cct-empty
  margin: 0
  padding: 4px 12px 8px
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.cct-search
  padding: 0 8px

@media (max-width: 640px)
  .cct-pill
    max-width: 96px
</style>
