<template>
  <q-page :class="['team-orchestrate-page graph-workbench', { 'is-dark': isDark }]">
    <div class="team-orchestrate-page__toolbar graph-editor-page__toolbar">
      <q-btn flat dense round icon="arrow_back" @click="goBack" />
      <div class="graph-workbench__toolbar-meta">
        <div class="team-orchestrate-page__title">{{ teamRow?.display_name || $t('runObservatory.team.orchestrate') }}</div>
        <div v-if="compiled" class="graph-workbench__subtitle">
          {{ teamModeLabel(compiled.mode) }}{{ $t('shell.nav.domain.orchestrate') }}
          <span v-if="liveMode"> · 运行中</span>
        </div>
      </div>
      <q-space />
      <q-badge v-if="liveConnected" rounded class="team-orchestrate-page__live-badge">{{ $t('ceoboard.ops.windows.realtime') }}</q-badge>
      <AppStatusChip v-if="compiled" :status="compiled.valid ? 'valid' : 'invalid'" />
      <q-btn
        v-if="liveMode && activeRun"
        flat
        dense
        icon="insights"
        :label="$t('runObservatory.team.dashboard')"
        color="primary"
        @click="openObservatory"
      />
      <q-btn
        flat
        dense
        icon="account_tree"
        :label="$t('runObservatory.team.openGraphEditor')"
        :loading="openingGraphEditor"
        data-test="open-graph-editor"
        @click="openInGraphEditor"
      />
      <q-btn flat dense round icon="refresh" :loading="loading" @click="reload">
        <q-tooltip>{{ $t('runObservatory.team.recompile') }}</q-tooltip>
      </q-btn>
    </div>

    <q-banner v-if="readOnly" dense rounded class="q-ma-md bg-orange-1 text-dark">
      <div class="row items-center wrap q-gutter-sm">
        <span>{{ $t('runObservatory.team.activeHint') }}</span>
        <q-btn
          v-if="activeRun"
          flat
          dense
          color="primary"
          icon="insights"
          :label="$t('runObservatory.team.openDashboard')"
          @click="openObservatory"
        />
      </div>
    </q-banner>

    <q-banner
      v-if="issues.length"
      dense
      rounded
      class="q-ma-md"
      :class="compiled?.valid ? 'bg-warning text-dark' : 'bg-red-1 text-dark'"
    >
      <button
        v-for="(issue, idx) in issues"
        :key="idx"
        type="button"
        class="team-orchestrate-page__issue text-caption"
        :class="{ 'team-orchestrate-page__issue--link': Boolean(issue.nodeId) }"
        :disabled="!issue.nodeId"
        :data-test="issue.nodeId ? 'issue-node-link' : undefined"
        @click="onIssueClick(issue.nodeId)"
      >
        {{ issue.warning ? '⚠' : '✕' }} {{ issue.message || issue.code }}
        <span v-if="issue.nodeId"> · {{ issue.nodeId }}</span>
      </button>
    </q-banner>

    <!-- 五态：首屏加载无编排数据 → 骨架面板 -->
    <AppStatePanel v-if="loading" variant="loading" :rows="5" class="q-ma-md" />
    <!-- 五态：加载失败 → 只渲染可重试错误面板（工作台型页面不塞空态）。
         403 错误码未透出（useTeamOrchestratePage 仅暴露 message），forbidden 分支未接上。 -->
    <AppStatePanel
      v-else-if="error"
      variant="error"
      class="q-ma-md"
      :description="error"
      action-label="重试"
      action-icon="refresh"
      @action="reload"
    />
    <!-- 五态：成功但无编排数据 → 空态（区别于加载失败） -->
    <AppStatePanel
      v-else-if="!definition && !compiled"
      variant="empty"
      :title="$t('runObservatory.team.noOrchestration')"
      :description="$t('runObservatory.team.setupHint')"
      icon="account_tree"
      class="q-ma-md"
    />
    <template v-else>
      <q-tabs v-model="activeTab" dense align="left" class="team-orchestrate-page__tabs" active-color="primary">
        <q-tab name="canvas" :label="$t('teamsHub.orchestrate')" />
        <q-tab name="kanban" :label="liveMode ? $t('runObservatory.team.workBoard') : $t('runObservatory.team.membersBoard')" />
        <q-tab name="info" :label="$t('runObservatory.team.orchestrationInfo')" />
      </q-tabs>

      <div v-show="activeTab === 'canvas'" class="team-orchestrate-page__body graph-workbench__body">
        <GraphEditorCanvas
          v-model:graph-def="graphDef"
          :is-dark="isDark"
          :exec-node-states="execNodeStates"
          :selected-node-id="selectedNodeId"
          :focus-selected-node="liveMode"
          :read-only="true"
          :hide-tech-ids="true"
          :node-issues="canvasNodeIssues"
          @select-node="onSelectNode"
        />
        <TeamOrchestrateNodePanel
          :selected-node-id="selectedNodeId"
          :graph-def="graphDef"
          :compiled="compiled"
          :definition="definition"
          :read-only="readOnly"
          :live-state="selectedLiveState"
        />
      </div>

      <div v-show="activeTab === 'kanban'" class="team-orchestrate-page__kanban-pane">
        <OrchestrationKanban
          v-if="liveMode"
          :nodes="nodeList"
          :is-dark="isDark"
          :live-connected="liveConnected"
          :selected-node-id="selectedNodeId"
          @select-node="onKanbanSelectNode"
        />
        <TeamMemberKanban v-else :compiled="compiled" :definition="definition" :is-dark="isDark" />
      </div>

      <aside v-show="activeTab === 'info'" class="team-orchestrate-page__sidebar">
        <div class="text-subtitle2 q-mb-sm">{{ $t('runObservatory.team.executionMode') }}</div>
        <div class="text-body2 q-mb-md">{{ topologySummary || '—' }}</div>

        <div class="text-subtitle2 q-mb-sm">成员</div>
        <q-list v-if="memberRows.length" dense bordered separator class="rounded-borders q-mb-md">
          <q-item v-for="row in memberRows" :key="row.key">
            <q-item-section>
              <q-item-label>{{ row.name }}</q-item-label>
              <q-item-label caption>{{ row.roleLabel }}</q-item-label>
            </q-item-section>
          </q-item>
        </q-list>
        <div v-else class="text-caption app-text-secondary q-mb-md">{{ t('teamsPage.orchestrateNoMembers') }}</div>

        <q-separator class="q-my-md" />
        <TeamOrchestrateRuntimePanel :definition="definition" />
      </aside>
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import GraphEditorCanvas from '../components/graph/GraphEditorCanvas.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import OrchestrationKanban from '../components/orchestration/OrchestrationKanban.vue';
import TeamMemberKanban from '../components/teams/TeamMemberKanban.vue';
import TeamOrchestrateRuntimePanel from '../components/teams/TeamOrchestrateRuntimePanel.vue';
import TeamOrchestrateNodePanel from '../components/teams/TeamOrchestrateNodePanel.vue';
import { teamModeLabel } from '../components/teams/teamConstants';
import {
  teamMemberDisplayRows,
  teamTopologySummary,
  compileIssuesToNodeIssues,
} from '../features/orchestration/teamNodeDisplay';
import { useTeamOrchestratePage } from '../features/teams/useTeamOrchestratePage';

const activeTab = ref('canvas');
const { t } = useI18n();

const {
  isDark,
  loading,
  error,
  teamRow,
  compiled,
  definition,
  readOnly,
  selectedNodeId,
  activeRun,
  liveConnected,
  liveMode,
  nodeList,
  selectedLiveState,
  execNodeStates,
  graphDef,
  issues,
  reload,
  onSelectNode,
  openObservatory,
  openingGraphEditor,
  openInGraphEditor,
  goBack,
} = useTeamOrchestratePage();

// M53 Phase 11 F3：校验问题 → 画布节点错误态（同节点 error 优先于 warning）。
const canvasNodeIssues = computed(() => compileIssuesToNodeIssues(issues.value));

/** 校验问题联动：点击带 nodeId 的 issue → 选中节点并切回画布。 */
function onIssueClick(nodeId?: string) {
  const id = String(nodeId ?? '').trim();
  if (!id) return;
  onSelectNode(id);
  activeTab.value = 'canvas';
}

const topologySummary = computed(() => teamTopologySummary(compiled.value, definition.value));
const memberRows = computed(() => teamMemberDisplayRows(compiled.value, definition.value));

function onKanbanSelectNode(nodeId: string) {
  onSelectNode(nodeId);
  activeTab.value = 'canvas';
}
</script>
