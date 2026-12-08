<template>
  <q-page :class="['team-run-observatory', { 'is-dark': isDark }]">
    <div class="team-run-observatory__toolbar">
      <q-btn flat dense round icon="arrow_back" @click="goBack" />
      <div>
        <div class="team-run-observatory__title">{{ $t('runObservatory.run.heading') }}</div>
        <div v-if="observatory" class="text-caption text-grey-7">
          {{ observatory.mode }} · {{ observatory.status }} · {{ runId }}
          <q-btn
            v-if="observatory.trace_id"
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="timeline"
            :label="`trace ${observatory.trace_id.slice(0, 8)}…`"
            class="q-ml-xs"
            @click="openTrace"
          />
        </div>
      </div>
      <q-space />
      <q-btn
        v-if="graphExecutionId"
        flat
        dense
        no-caps
        color="primary"
        icon="account_tree"
        :label="$t('runObservatory.run.graphPerspective')"
        class="q-mr-sm"
        :loading="graphRunViewLoading"
        data-test="open-graph-run-view"
        @click="openGraphRunView"
      >
        <q-tooltip>{{ $t('runObservatory.run.graphLink') }}</q-tooltip>
      </q-btn>
      <AppStatusChip v-if="observatory" :status="observatory.status" />
    </div>

    <!-- 五态：已有运行数据但刷新/局部请求失败 → 局部失败横幅，工作台照常渲染 -->
    <AppStatePanel
      v-if="error && observatory"
      variant="partial"
      dense
      class="q-mx-md q-mt-md"
      :description="error"
      action-label="重试"
      action-icon="refresh"
      @action="load"
    />
    <!-- 五态：加载失败且无运行数据 → 只渲染可重试错误面板（工作台型页面不塞空态）。
         403 错误码未透出（useTeamRunObservatoryPage 仅暴露 message），forbidden 分支未接上。 -->
    <AppStatePanel
      v-else-if="error"
      variant="error"
      class="q-mx-md q-mt-md"
      :description="error"
      action-label="重试"
      action-icon="refresh"
      @action="load"
    />

    <!-- 五态：首屏加载无运行数据 → 骨架面板 -->
    <AppStatePanel v-if="loading && !observatory" variant="loading" :rows="5" class="q-ma-md" />
    <!-- 五态：成功但无运行数据 → 空态 -->
    <AppStatePanel
      v-else-if="!loading && !error && !observatory"
      variant="empty"
      :title="$t('runObservatory.run.missing')"
      :description="$t('runObservatory.run.missingHint')"
      icon="timeline"
      class="q-ma-md"
    />
    <div v-else-if="observatory" class="team-run-observatory__body">
      <OrchestrationFailureBanner
        :nodes="nodeList"
        :run-status="observatory?.status"
        @review="onFailureReview"
        @retry="onFailureRetry"
        @fallback="onFailureFallback"
        @halt="onFailureHalt"
      />
      <section class="team-run-observatory__graph">
        <GraphEditorCanvas
          v-model:graph-def="graphDef"
          :is-dark="isDark"
          :exec-node-states="execNodeStates"
          :selected-node-id="selectedNodeId"
          :focus-selected-node="true"
          :read-only="true"
          @select-node="onSelectNode"
          @update-graph="() => {}"
        />
      </section>
      <section class="team-run-observatory__kanban">
        <q-tabs v-model="observatoryTab" dense align="left" class="q-mb-md">
          <q-tab name="agents" :label="$t('runObservatory.run.agentBoard')" />
          <q-tab name="timeline" label="Timeline (RPC)" />
          <q-tab name="summary" label="Summary" />
          <q-tab name="hitl" label="HITL" :disable="!waitingReviewNodes.length">
            <q-badge v-if="waitingReviewNodes.length" floating color="warning">{{ waitingReviewNodes.length }}</q-badge>
          </q-tab>
          <q-tab name="tasks" :label="$t('graphs.kanbanTitle')" :disable="!graphExecutionId" />
          <q-tab name="checkpoints" label="Checkpoint" :disable="!checkpointTabEnabled" />
        </q-tabs>
        <q-tab-panels v-model="observatoryTab" animated>
          <q-tab-panel name="agents" class="q-pa-none">
            <OrchestrationKanban
              :nodes="nodeList"
              :is-dark="isDark"
              :live-connected="streamConnected"
              :selected-node-id="selectedNodeId"
              @select-node="onKanbanSelectNode"
            />
          </q-tab-panel>
          <q-tab-panel name="timeline" class="q-pa-none">
            <OrchestrationActivityTimeline
              :rows="filteredTimelineRows"
              :loading="timelineLoading"
              :node-filter="timelineNodeFilter"
              :node-filter-options="timelineNodeFilterOptions"
              @update:node-filter="timelineNodeFilter = $event"
              @refresh="loadTimeline"
              @select-node="onKanbanSelectNode"
            />
          </q-tab-panel>
          <q-tab-panel name="summary" class="q-pa-none">
            <div v-if="summaryLoading" class="flex flex-center q-pa-md">
              <q-spinner color="primary" size="28px" />
            </div>
            <q-list v-else-if="runSummary" dense bordered separator class="rounded-borders">
              <q-item>
                <q-item-section>
                  <q-item-label caption>{{ $t('schedulePage.fieldStatus') }}</q-item-label>
                  <q-item-label>{{ runSummary.status }}</q-item-label>
                </q-item-section>
                <q-item-section side>
                  <q-item-label caption>{{ runSummary.duration_ms }}ms</q-item-label>
                </q-item-section>
              </q-item>
              <q-item v-if="runSummary.output_preview">
                <q-item-section>
                  <q-item-label caption>{{ $t('runObservatory.run.outputPreview') }}</q-item-label>
                  <q-item-label class="text-body2">{{ runSummary.output_preview }}</q-item-label>
                </q-item-section>
              </q-item>
              <q-item v-if="runSummary.error_message">
                <q-item-section>
                  <q-item-label caption>{{ $t('chat.toolError') }}</q-item-label>
                  <q-item-label class="text-negative">{{ runSummary.error_message }}</q-item-label>
                </q-item-section>
              </q-item>
              <q-item>
                <q-item-section>
                  <q-item-label caption>{{ $t('runObservatory.run.membersTools') }}</q-item-label>
                  <q-item-label
                    >{{ runSummary.member_count }} 成员 · {{ runSummary.tool_call_count }} 工具调用</q-item-label
                  >
                </q-item-section>
              </q-item>
            </q-list>
            <div v-else class="text-caption text-grey-7 q-pa-sm">{{ $t('runObservatory.run.noSummary') }}</div>
          </q-tab-panel>
          <q-tab-panel name="hitl" class="q-pa-none">
            <div v-if="!waitingReviewNodes.length" class="text-caption text-grey-7 q-pa-sm">{{ $t('runObservatory.run.noWaitingReview') }}</div>
            <q-list v-else dense bordered separator class="rounded-borders">
              <q-item
                v-for="node in waitingReviewNodes"
                :key="node.node_id"
                clickable
                @click="openHitlForNode(node.node_id)"
              >
                <q-item-section avatar>
                  <q-icon name="hourglass_empty" color="warning" />
                </q-item-section>
                <q-item-section>
                  <q-item-label>{{ node.agent_name || node.node_id }}</q-item-label>
                  <q-item-label caption>{{ node.error_message || node.output_preview || $t('runObservatory.run.reviewWaiting') }}</q-item-label>
                </q-item-section>
                <q-item-section side>
                  <q-btn
                    flat
                    dense
                    color="primary"
                    :label="t('teamsPage.observatoryReview')"
                    @click.stop="openHitlForNode(node.node_id)"
                  />
                </q-item-section>
              </q-item>
            </q-list>
          </q-tab-panel>
          <q-tab-panel name="tasks" class="q-pa-none">
            <GraphTaskKanban
              v-if="graphExecutionId"
              :tasks="taskList"
              :loading="tasksLoading"
              :live-connected="taskStreamConnected"
              :selected-task-id="selectedTaskId"
              :is-dark="isDark"
              admin-drag
              @refresh="loadObservatoryTasks"
              @select-task="onSelectTask"
              @admin-action="onKanbanAdminAction"
            />
            <div v-else class="text-caption text-grey-7 q-pa-sm">{{ t('teamsPage.observatoryNoGraphExecution') }}</div>
          </q-tab-panel>
          <q-tab-panel name="checkpoints" class="q-pa-md">
            <div class="row items-center q-gutter-sm q-mb-sm">
              <q-btn
                outline
                dense
                rounded
                color="primary"
                icon="play_arrow"
                :label="t('teamsPage.observatoryResumeExecution')"
                :loading="graphResumeLoading"
                data-test="graph-resume-execution"
                @click="onGraphResumeExecution"
              >
                <q-tooltip>{{ t('teamsPage.observatoryResumeExecutionTip') }}</q-tooltip>
              </q-btn>
            </div>
            <GraphCheckpointPanel
              :checkpoints="checkpoints"
              :loading="checkpointsLoading"
              :selected-checkpoint-id="selectedCheckpoint?.checkpointId"
              :state-snapshot="stateSnapshot"
              :restoring="editLoading"
              @refresh="refreshCheckpoints"
              @select="onSelectCheckpoint"
              @restore="onRestoreCheckpoint"
            />
            <GraphTimeTravelPanel
              :selected-checkpoint="selectedCheckpoint"
              :state-patch-json="statePatchJson"
              :snapshot-loading="snapshotLoading"
              :edit-loading="editLoading"
              :time-travel-loading="timeTravelLoading"
              :step-index="checkpointStepIndex"
              :max-step="checkpointMaxStep"
              @update:state-patch-json="updateStatePatchJson"
              @update:step-index="updateStepIndex"
              @time-travel="onCheckpointTimeTravel"
              @apply-edit="onApplyEditState"
            />
          </q-tab-panel>
        </q-tab-panels>
      </section>
    </div>

    <OrchestrationHitlReviewDialog
      v-model:open="hitlDialogOpen"
      v-model:advanced-json="hitlAdvancedJson"
      :node="hitlReviewNode"
      :loading="resumeLoading"
      @approve="onHitlApprove"
      @reject="onHitlReject($event)"
      @fallback="onHitlFallback"
    />
  </q-page>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import GraphEditorCanvas from '../components/graph/GraphEditorCanvas.vue';
import GraphTaskKanban from '../components/graph/GraphTaskKanban.vue';
import GraphCheckpointPanel from '../components/graph/GraphCheckpointPanel.vue';
import GraphTimeTravelPanel from '../components/graph/GraphTimeTravelPanel.vue';
import OrchestrationActivityTimeline from '../components/orchestration/OrchestrationActivityTimeline.vue';
import OrchestrationFailureBanner from '../components/orchestration/OrchestrationFailureBanner.vue';
import OrchestrationHitlReviewDialog from '../components/orchestration/OrchestrationHitlReviewDialog.vue';
import OrchestrationKanban from '../components/orchestration/OrchestrationKanban.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import { useTeamRunObservatoryPage } from '../features/teams/useTeamRunObservatoryPage';

const { t } = useI18n();

const {
  isDark,
  runId,
  loading,
  error,
  load,
  observatory,
  observatoryTab,
  selectedNodeId,
  selectedTaskId,
  graphDef,
  streamConnected,
  taskStreamConnected,
  nodeList,
  taskList,
  tasksLoading,
  graphExecutionId,
  execNodeStates,
  timelineLoading,
  timelineNodeFilter,
  timelineNodeFilterOptions,
  filteredTimelineRows,
  runSummary,
  summaryLoading,
  waitingReviewNodes,
  hitlDialogOpen,
  hitlReviewNode,
  hitlAdvancedJson,
  resumeLoading,
  checkpointTabEnabled,
  checkpoints,
  checkpointsLoading,
  selectedCheckpoint,
  stateSnapshot,
  statePatchJson,
  snapshotLoading,
  editLoading,
  timeTravelLoading,
  checkpointStepIndex,
  checkpointMaxStep,
  graphResumeLoading,
  graphRunViewLoading,
  onSelectCheckpoint,
  onCheckpointTimeTravel,
  onApplyEditState,
  onRestoreCheckpoint,
  updateStatePatchJson,
  updateStepIndex,
  onGraphResumeExecution,
  openGraphRunView,
  refreshCheckpoints,
  loadTimeline,
  onSelectNode,
  onSelectTask,
  onKanbanAdminAction,
  loadObservatoryTasks,
  goBack,
  onFailureReview,
  onFailureRetry,
  onFailureFallback,
  onFailureHalt,
  onHitlApprove,
  onHitlReject,
  onHitlFallback,
} = useTeamRunObservatoryPage();

const router = useRouter();

function openTrace() {
  if (!observatory.value?.trace_id) return;
  router.push({ name: 'monitor-logs', query: { trace_id: observatory.value.trace_id } });
}

function onKanbanSelectNode(nodeId: string) {
  onSelectNode(nodeId);
}

function openHitlForNode(nodeId: string) {
  onFailureReview(nodeId);
}
</script>
