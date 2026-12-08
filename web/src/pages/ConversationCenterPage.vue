<template>
  <!--
    工作台 › 对话：统一入口。界面上都是对话；执行层面每段对话都是一个任务——一件事交给了哪些执行者（同事、流程、编码工具），每次执行是一段过程，简单的聊天也一样。
    左：任务列表（搜索、视图页签、执行者胶囊、项目 / 排序）；右：任务详情（执行链 + 当前执行的对话）。
    设计：docs/aranea-agents/design/2026-11-17-三大模块重设计/07-会话中心.md §10
  -->
  <q-page
    ref="pageEl"
    class="app-standard-page cc-page"
    :class="{ 'cc-page--resizing': resizing }"
    :style="pageStyle"
    @dragenter="onDragEnter"
    @dragover.prevent
    @dragleave="onDragLeave"
    @drop.prevent="onDrop"
    @contextmenu="onPageContextMenu"
  >
    <Teleport defer to="#app-tab-actions">
      <q-btn
        flat
        dense
        no-caps
        class="cc-btn"
        icon="add"
        :label="t('cc.compose.newBtn')"
        :title="t('cc.compose.newKey')"
        @click="openNew()"
      />
    </Teleport>
    <div v-if="dragging" class="cc-dropall" aria-hidden="true">
      <div>{{ t(composer?.mode === 'new' ? 'cc.compose.dropAdd' : 'cc.compose.dropNew') }}</div>
    </div>
    <section
      ref="listEl"
      class="cc-panel cc-list"
      :class="{ 'cc-list--picking': picked.size }"
      :aria-label="t('cc.listLabel')"
    >
      <div class="cc-lh">
        <label class="cc-search">
          <q-icon name="search" size="18px" aria-hidden="true" />
          <span class="cc-sr">{{ t('cc.search') }}</span>
          <input ref="searchEl" v-model.trim="q" type="search" autocomplete="off" :placeholder="t('cc.search')" />
          <kbd>/</kbd>
        </label>
        <nav class="cc-views" :aria-label="t('cc.viewsLabel')">
          <button
            v-for="v in MAIN_VIEWS"
            :key="v"
            type="button"
            :class="{ 'cc-views--on': view === v && !q }"
            :aria-pressed="view === v && !q"
            @click="setView(v)"
          >
            {{ t(`cc.view.${v}`) }}<span class="cc-num" :class="countTone(v)">{{ counts[v] }}</span>
          </button>
          <q-btn-dropdown
            flat
            dense
            no-caps
            class="cc-views__more"
            :class="{ 'cc-views--on': MORE_VIEWS.includes(view) && !q }"
            :label="MORE_VIEWS.includes(view) ? `${t(`cc.view.${view}`)} ${counts[view]}` : t('cc.view.more')"
          >
            <q-list dense>
              <q-item v-for="v in MORE_VIEWS" :key="v" v-close-popup clickable @click="setView(v)">
                <q-item-section>{{ t(`cc.view.${v}`) }}</q-item-section>
                <q-item-section side class="cc-num">{{ counts[v] }}</q-item-section>
              </q-item>
            </q-list>
          </q-btn-dropdown>
        </nav>
        <div class="cc-fl" :class="{ 'cc-fl--on': executor }">
          <button
            v-for="g in executors"
            :key="g.key"
            type="button"
            class="cc-xf"
            :class="{ 'cc-xf--on': executor === g.key }"
            :aria-pressed="executor === g.key"
            :title="t('cc.executorCount', { name: g.name, n: g.count })"
            @click="executor = executor === g.key ? '' : g.key"
          >
            <CcGlyph
              :executor="g.key === 'ag' ? 'agent:' : g.key"
              :name="g.key === 'ag' ? t('cc.platformMono') : g.name"
              size="xs"
            />{{ g.count }}
          </button>
          <span class="cc-xf cc-xf--off" :title="t('cc.traeOff')">
            <CcGlyph executor="tr" name="Trae" size="xs" />
          </span>
          <span class="cc-fl__tools">
            <label
              class="cc-sel"
              :class="{ 'cc-sel--on': project }"
              :title="t('cc.projectTitle', { p: project || t('cc.allProjects') })"
            >
              <q-icon name="folder_open" size="18px" aria-hidden="true" />
              <select v-model="project" :aria-label="t('cc.projectLabel')">
                <option value="">{{ t('cc.allProjects') }}</option>
                <option v-for="p in projects" :key="p" :value="p">{{ p }}</option>
              </select>
            </label>
            <label class="cc-sel" :class="{ 'cc-sel--on': sort !== 'last' }" :title="t(`cc.sort.${sort}`)">
              <q-icon name="sort" size="18px" aria-hidden="true" />
              <select v-model="sort" :aria-label="t('cc.sortLabel')">
                <option v-for="s in SORTS" :key="s" :value="s">{{ t(`cc.sort.${s}`) }}</option>
              </select>
            </label>
          </span>
        </div>
        <div v-if="chips.length" class="cc-chips">
          <span v-for="c in chips" :key="c.key" class="cc-chip"
            >{{ c.label
            }}<button type="button" :aria-label="t('cc.unset', { what: c.label })" @click="unset(c.key)">
              <q-icon name="close" size="14px" /></button
          ></span>
        </div>
        <p v-if="cc.errors.value.length" class="cc-warn" role="status">
          {{ t('cc.partial', { sources: cc.errors.value.map((s) => t(`cc.sourceName.${s}`)).join('、') }) }}
        </p>
      </div>

      <div
        ref="rowsEl"
        class="cc-lb"
        role="listbox"
        :aria-label="t('cc.listLabel')"
        tabindex="0"
        @contextmenu.prevent.stop="openListContextMenu($event)"
      >
        <p v-if="!cc.loaded.value" class="cc-empty">{{ t('cc.loading') }}</p>
        <div v-else-if="!visible.length" class="cc-empty">
          <p>{{ t(q ? 'cc.noMatch' : view === 'now' ? 'cc.emptyNow' : 'cc.empty') }}</p>
          <q-btn
            v-if="!q && view === 'now' && counts.all"
            flat
            dense
            no-caps
            :label="t('cc.showAll', { n: counts.all })"
            @click="setView('all')"
          />
          <q-btn
            v-if="!q && !counts.all"
            flat
            dense
            no-caps
            icon="add"
            :label="t('cc.compose.newBtn')"
            @click="openNew()"
          />
        </div>
        <template v-for="g in grouped" v-else :key="g.key">
          <div class="cc-grp">
            <b>{{ t(`cc.group.${g.key}`) }}</b
            ><span class="cc-num">{{ g.items.length }}</span>
          </div>
          <div
            v-for="row in g.items"
            :id="`cc-row-${row.id}`"
            :key="row.id"
            class="cc-row"
            :class="{ 'cc-row--on': row.id === selId, 'cc-row--picked': picked.has(row.id) }"
            role="option"
            :aria-selected="row.id === selId"
            :title="keyLine(row).text || undefined"
            @click="onRow(row, $event)"
            @contextmenu.prevent.stop="openRowContextMenu($event, row)"
          >
            <span class="cc-row__lead">
              <template v-if="!isPureChat(row)">
                <button
                  v-if="rowLight(row) === 'done' && taskBucket(row) === 'active'"
                  type="button"
                  class="cc-row__light-btn"
                  :aria-label="t('cc.light.done')"
                  :disabled="busy"
                  @click.stop="approveRow(row)"
                >
                  <span class="cc-light cc-light--done" aria-hidden="true" />
                  <q-tooltip>{{ t('cc.light.done') }}</q-tooltip>
                </button>
                <span
                  v-else
                  class="cc-light"
                  :class="`cc-light--${rowLight(row)}`"
                  role="img"
                  :aria-label="t(`cc.light.${rowLight(row)}`)"
                >
                  <q-tooltip>{{ t(`cc.light.${rowLight(row)}`) }}</q-tooltip>
                </span>
              </template>
              <input
                type="checkbox"
                class="cc-row__check"
                :checked="picked.has(row.id)"
                :aria-label="t('cc.pick', { title: row.title })"
                @click.stop="togglePick(row.id)"
              />
            </span>
            <div class="cc-row__main">
              <div class="cc-row__top">
                <span class="cc-row__title">{{ row.title }}</span>
                <q-icon
                  v-if="taskPinned(row)"
                  name="star"
                  size="14px"
                  class="cc-row__pin"
                  :aria-label="t('cc.pinned')"
                />
                <span
                  v-if="rowLight(row) === 'running'"
                  class="cc-row__state cc-row__state--running"
                  :aria-label="t('cc.light.running')"
                >
                  <q-icon name="sync" size="13px" class="cc-row__spin" aria-hidden="true" />
                  <q-tooltip>{{ t('cc.light.running') }}</q-tooltip>
                </span>
                <span
                  v-else-if="rowLight(row) === 'waiting'"
                  class="cc-row__state cc-row__state--waiting"
                  :aria-label="t('cc.light.waiting')"
                >
                  <q-icon name="notifications_active" size="13px" aria-hidden="true" />
                  <q-tooltip>{{ t('cc.light.waiting') }}</q-tooltip>
                </span>
                <button
                  v-else-if="!isPureChat(row) && rowLight(row) === 'done' && taskBucket(row) === 'active'"
                  type="button"
                  class="cc-row__state cc-row__state--done cc-row__state-btn"
                  :aria-label="t('cc.light.done')"
                  :disabled="busy"
                  @click.stop="approveRow(row)"
                >
                  <q-icon name="check_circle" size="13px" aria-hidden="true" />
                  <q-tooltip>{{ t('cc.light.done') }}</q-tooltip>
                </button>
                <span v-else class="cc-row__time cc-num">{{ when(taskLast(row)) }}</span>
              </div>
              <div class="cc-row__foot">
                <span class="cc-stack">
                  <CcGlyph
                    v-for="e in uniqueExecutors(row).slice(0, 3)"
                    :key="e.executor"
                    :executor="e.executor"
                    :name="e.executorName"
                    size="sm"
                  />
                  <span v-if="uniqueExecutors(row).length > 3" class="cc-stack__more"
                    >+{{ uniqueExecutors(row).length - 3 }}</span
                  >
                </span>
                <span class="cc-row__meta">{{ rowMeta(row) }}</span>
              </div>
            </div>
            <!-- 悬停才出现：对整件事的操作 -->
            <div class="cc-row__acts" @click.stop>
              <q-btn
                v-if="taskBucket(row) === 'active'"
                flat
                dense
                round
                size="sm"
                icon="play_arrow"
                :aria-label="t('cc.action.next')"
                :title="t('cc.action.next')"
                @click="continueRow(row)"
              />
              <q-btn
                v-if="taskBucket(row) !== 'deleted'"
                flat
                dense
                round
                size="sm"
                icon="edit"
                :aria-label="t('cc.action.rename')"
                :title="t('cc.action.rename')"
                :disable="busy"
                @click="openRenameRow(row)"
              />
              <q-btn
                flat
                dense
                round
                size="sm"
                :icon="taskPinned(row) ? 'star' : 'star_border'"
                :aria-label="t(taskPinned(row) ? 'cc.action.unpin' : 'cc.action.pin')"
                :title="t(taskPinned(row) ? 'cc.action.unpin' : 'cc.action.pin')"
                :disable="busy"
                @click="pinRow(row)"
              />
              <q-btn
                v-if="taskBucket(row) === 'active'"
                flat
                dense
                round
                size="sm"
                icon="archive"
                :aria-label="t('cc.action.archive')"
                :title="t('cc.action.archive')"
                :disable="busy"
                @click="archiveTasks([row])"
              />
              <q-btn
                v-else
                flat
                dense
                round
                size="sm"
                :icon="taskBucket(row) === 'deleted' ? 'restore_from_trash' : 'unarchive'"
                :aria-label="t(taskBucket(row) === 'deleted' ? 'cc.action.restore' : 'cc.action.unarchive')"
                :title="t(taskBucket(row) === 'deleted' ? 'cc.action.restore' : 'cc.action.unarchive')"
                :disable="busy"
                @click="restoreTasks([row])"
              />
              <q-btn
                v-if="taskBucket(row) !== 'deleted'"
                flat
                dense
                round
                size="sm"
                icon="delete_outline"
                class="cc-row__del"
                :aria-label="t('cc.action.delete')"
                :title="t('cc.action.delete')"
                :disable="busy"
                @click="deleteTasks([row])"
              />
            </div>
          </div>
        </template>
        <!-- C1：分页读会话，超出已加载的部分明确提示「还有 N 条」 -->
        <div v-if="cc.loaded.value && !q && moreCount" class="cc-more" role="status">
          <span>{{ t('cc.moreSessions', { n: moreCount }) }}</span>
          <q-btn flat dense no-caps :label="t('cc.loadMore')" :loading="loadingMore" @click="loadMoreSessions" />
        </div>
      </div>

      <div v-if="picked.size" class="cc-batch" role="toolbar" :aria-label="t('cc.batchLabel')">
        <b>{{ t('cc.picked', { n: picked.size }) }}</b>
        <q-btn
          v-if="!MORE_VIEWS.includes(view) || view === 'pinned'"
          flat
          dense
          no-caps
          icon="archive"
          :label="t('cc.action.archive')"
          :disable="busy"
          @click="archiveTasks(pickedTasks)"
        />
        <q-btn
          v-else
          flat
          dense
          no-caps
          :label="t('cc.action.restore')"
          :disable="busy"
          @click="restoreTasks(pickedTasks)"
        />
        <q-btn
          v-if="view !== 'trash'"
          flat
          dense
          no-caps
          icon="delete_outline"
          :label="t('cc.action.delete')"
          :disable="busy"
          @click="deleteTasks(pickedTasks)"
        />
        <q-btn flat dense no-caps :label="t('cc.action.cancel')" @click="picked = new Set()" />
      </div>
    </section>

    <div
      class="cc-splitter"
      role="separator"
      aria-orientation="vertical"
      :aria-label="t('cc.resizeSidebar')"
      :aria-valuemin="LIST_MIN_W"
      :aria-valuemax="listMaxW"
      :aria-valuenow="effectiveListW"
      tabindex="0"
      @pointerdown="onSplitterDown"
      @dblclick="resetListWidth"
      @keydown="onSplitterKey"
    >
      <span class="cc-splitter__line" aria-hidden="true" />
      <span class="cc-splitter__grip" aria-hidden="true"> <i /><i /><i /> </span>
      <q-tooltip :delay="350">{{ t('cc.resizeSidebarTip') }}</q-tooltip>
    </div>

    <section class="cc-panel cc-right">
      <!-- 新任务 / 交给下一位：占右栏；新任务切走时只是藏起来，草稿留着 -->
      <CcComposer
        v-if="composer"
        v-show="composerOpen"
        ref="composerEl"
        :key="composer.key"
        :mode="composer.mode"
        :task="composer.mode === 'handoff' ? task : undefined"
        :files="composer.files"
        :to="composer.to"
        :prefer="composer.prefer"
        :reject="composer.reject"
        :recent="recent"
        :inputs="taskFiles.inputs.value"
        :outputs="taskFiles.outputs.value"
        :can-fleet="cc.canFleet.value"
        :presets="cc.presets.value"
        :workspaces="cc.workspaces.value"
        @close="composer = null"
        @sent="onSent"
      />
      <Teleport v-if="task && !(composer && composerOpen)" defer to=".cc-th__acts">
        <q-btn
          flat
          dense
          round
          icon="playlist_add"
          data-test="cc-add-to-eval"
          :aria-label="t('domains.ccEval.addToEvalBtn')"
          :loading="addingToEval"
          :disable="busy"
          @click="openCurrentTaskEvalDialog"
        >
          <q-tooltip>{{ t('domains.ccEval.addToEvalTip') }}</q-tooltip>
        </q-btn>
      </Teleport>
      <CcTaskDetail
        v-if="task && !(composer && composerOpen)"
        :task="task"
        :exec-id="execId"
        :tab="tab"
        :busy="busy"
        :libraries="cc.libraries.value"
        :workspace-lib-id="activeWorkspaceBinding.libId"
        :workspace-dir="activeWorkspaceBinding.dir"
        :workspace-name="activeWorkspaceBinding.name"
        :files-count="taskFilesCount"
        @select-exec="selectExec"
        @tab="tab = $event"
        @handover="handover"
        @approve="approve"
        @pin="pin"
        @archive="archiveTasks([task])"
        @restore="restoreTasks([task])"
        @delete="deleteTasks([task])"
        @select-workspace="onSelectWorkspace"
        @exec-contextmenu="openExecContextMenu"
      >
        <template #files>
          <CcFilesView
            :task="task"
            :inputs="taskFiles.inputs.value"
            :outputs="taskFiles.outputs.value"
            :loading="taskFiles.loading.value"
            :failed="taskFiles.failed.value"
            :libraries="cc.libraries.value"
            :workspaces="cc.workspaces.value"
            :workspace-lib-id="activeWorkspaceBinding.libId"
            :workspace-dir="activeWorkspaceBinding.dir"
            @select-workspace="onSelectWorkspace"
            @send-to-chat="onSendFileToChat"
            @refresh="taskFiles.reload()"
          />
        </template>
        <!-- 本平台会话：嵌入原来的对话引擎（只留对话区），会话由地址里的 session / agent 决定；一旦打开就留着，切走只是隐藏 -->
        <div v-if="chatMounted" v-show="exec?.kind === 'session'" class="cc-chat">
          <ChatWorkspace embedded />
        </div>
        <CcBridgeView v-if="exec?.kind === 'bridge'" :exec="exec" @changed="cc.refresh" />
        <CcTerminalView v-else-if="exec?.kind === 'terminal'" :exec="exec" />
        <CcFlowView v-else-if="exec?.kind === 'flow'" :exec="exec" @changed="cc.refresh" />
      </CcTaskDetail>
      <div v-else-if="!(composer && composerOpen)" class="cc-empty cc-empty--detail">
        <p>{{ t(cc.loaded.value ? 'cc.pickOne' : 'cc.loading') }}</p>
        <q-btn
          v-if="cc.loaded.value"
          flat
          dense
          no-caps
          icon="add"
          :label="t('cc.compose.newBtn')"
          @click="openNew()"
        />
      </div>
    </section>

    <AddEvalCaseDialog
      :open="evalCase.open.value"
      :mode="evalCase.mode.value"
      :dataset-id="evalCase.datasetId.value"
      :dataset-options="evalCase.datasetOptions.value"
      :datasets-loading="evalCase.datasetsLoading.value"
      :new-dataset-name="evalCase.newDatasetName.value"
      :input="evalCase.input.value"
      :expected-output="evalCase.expectedOutput.value"
      :rubric="evalCase.rubric.value"
      :submitting="evalCase.submitting.value"
      @update:open="evalCase.open.value = $event"
      @update:mode="evalCase.mode.value = $event"
      @update:dataset-id="evalCase.datasetId.value = $event"
      @update:new-dataset-name="evalCase.newDatasetName.value = $event"
      @update:input="evalCase.input.value = $event"
      @update:expected-output="evalCase.expectedOutput.value = $event"
      @update:rubric="evalCase.rubric.value = $event"
      @submit="evalCase.submit()"
    />

    <!-- 任务名称编辑弹框 -->
    <AppDialog v-model="renameDlg.open" :title="t('cc.rename.title')" size="sm" :loading="renameDlg.saving">
      <q-input
        v-model.trim="renameDlg.title"
        dense
        outlined
        autofocus
        :maxlength="120"
        :label="t('cc.rename.label')"
        :placeholder="t('cc.rename.placeholder')"
        @keydown.enter.prevent="submitRename"
      />
      <template #actions>
        <q-btn flat no-caps :label="t('cc.action.cancel')" @click="renameDlg.open = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :disable="!renameDlg.title.trim()"
          :loading="renameDlg.saving"
          :label="t('common.save')"
          @click="submitRename"
        />
      </template>
    </AppDialog>

    <AppContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :title="ctxMenuTitle"
      :meta="ctxMenuMeta"
      :items="ctxMenuItems"
      @select="onContextMenuAction"
      @close="closeContextMenu"
    />
  </q-page>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../i18n';

import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { Notify } from 'quasar';
import ChatWorkspace from '../features/chat/ChatWorkspace.vue';
import { useProMode } from '../features/prefs/proMode';
import CcBridgeView from '../features/conversations/components/CcBridgeView.vue';
import CcFlowView from '../features/conversations/components/CcFlowView.vue';
import CcComposer, { type ComposerPick } from '../features/conversations/components/CcComposer.vue';
import CcFilesView from '../features/conversations/components/CcFilesView.vue';
import CcGlyph from '../components/conversations/CcGlyph.vue';
import CcTaskDetail, { type DetailTab } from '../components/conversations/CcTaskDetail.vue';
import AppDialog from '../components/common/AppDialog.vue';
import AppContextMenu, { type AppContextMenuItem } from '../components/common/AppContextMenu.vue';
import { shouldAllowNativeContextMenu } from '../composables/useContextMenuGuard';
import AddEvalCaseDialog from '../components/evaluation/AddEvalCaseDialog.vue';
import CcTerminalView from '../features/conversations/components/CcTerminalView.vue';
import { useAddToEvalDataset } from '../features/evaluation/useAddToEvalDataset';
import { useTaskFiles } from '../features/conversations/useTaskFiles';
import { confirm } from '../composables/useAppConfirm';
import {
  KNOWN_TOOLS,
  defaultExecution,
  executorGroup,
  flat,
  fromSession,
  inView,
  isPureChat,
  matches,
  needsReview,
  sameDay,
  sortTasks,
  sumOf,
  taskBucket,
  taskLast,
  taskLight,
  taskPinned,
  taskStatus,
  type ConvTask,
  type Bucket,
  type Execution,
  type View,
} from '../features/conversations/model';
import { useConversationCenter, type ActionResult } from '../features/conversations/useConversationCenter';
import { getSession, listSessionChatMessages } from '../features/session/api';
import { dayOrClock } from '../features/today/logic';
import { COMMAND_DONE_EVENT, type CommandDoneDetail } from '../features/today/useCommandRunner';
import { parseKratosApiError } from '../utils/kratosError';

const MAIN_VIEWS: View[] = ['now', 'waiting', 'today', 'all'];
const MORE_VIEWS: View[] = ['pinned', 'archived', 'trash'];
const SORTS = ['last', 'cost', 'turns'] as const;

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const cc = useConversationCenter();

const view = ref<View>('now');
const q = ref('');
const executor = ref('');
const project = ref('');
const sort = ref<(typeof SORTS)[number]>('last');
const selId = ref('');
const execId = ref('');
const { pro } = useProMode();
const tab = ref<DetailTab>('talk');
const picked = ref(new Set<string>());
const busy = ref(false);
const addingToEval = ref(false);
const evalCase = useAddToEvalDataset();
const chatMounted = ref(false);
const searchEl = ref<HTMLInputElement | null>(null);
const listEl = ref<HTMLElement | null>(null);

// ——— 左右分栏拖动调宽（持久到 localStorage，双击还原，键盘方向键可达） ———
const LIST_WIDTH_KEY = 'cc.list.width';
const LIST_MIN_W = 260;
const LIST_DEFAULT_W = 432;
const listMaxW = ref(640);
const listWidth = ref<number | null>(readSavedListWidth());
const resizing = ref(false);
let dragStartX = 0;
let dragStartW = LIST_DEFAULT_W;
let activePointerId: number | null = null;

function computeListMaxW() {
  if (typeof window === 'undefined') return 640;
  return Math.max(LIST_MIN_W, Math.min(640, Math.floor(window.innerWidth * 0.48)));
}
function clampListW(w: number) {
  return Math.round(Math.min(listMaxW.value, Math.max(LIST_MIN_W, w)));
}
function readSavedListWidth(): number | null {
  try {
    const raw = localStorage.getItem(LIST_WIDTH_KEY);
    if (!raw) return null;
    const n = Number(raw);
    return Number.isFinite(n) && n >= LIST_MIN_W ? Math.round(n) : null;
  } catch {
    return null;
  }
}
function saveListWidth(w: number | null) {
  try {
    if (w == null) localStorage.removeItem(LIST_WIDTH_KEY);
    else localStorage.setItem(LIST_WIDTH_KEY, String(w));
  } catch {
    // 忽略隐私模式存储限制
  }
}
const effectiveListW = computed(() =>
  listWidth.value != null ? clampListW(listWidth.value) : Math.min(LIST_DEFAULT_W, listMaxW.value),
);
const pageStyle = computed(() =>
  listWidth.value != null ? { '--cc-list-w': `${clampListW(listWidth.value)}px` } : undefined,
);
function onSplitterDown(event: PointerEvent) {
  if (event.button !== 0) return;
  event.preventDefault();
  listMaxW.value = computeListMaxW();
  dragStartX = event.clientX;
  dragStartW = listEl.value?.getBoundingClientRect().width || effectiveListW.value;
  resizing.value = true;
  activePointerId = event.pointerId;
  const target = event.currentTarget as HTMLElement | null;
  target?.setPointerCapture?.(event.pointerId);
  window.addEventListener('pointermove', onSplitterMove);
  window.addEventListener('pointerup', onSplitterUp);
  window.addEventListener('pointercancel', onSplitterUp);
}
function onSplitterMove(event: PointerEvent) {
  if (!resizing.value) return;
  if (activePointerId != null && event.pointerId !== activePointerId) return;
  listWidth.value = clampListW(dragStartW + (event.clientX - dragStartX));
}
function onSplitterUp(event?: PointerEvent) {
  if (!resizing.value) return;
  if (event && activePointerId != null && event.pointerId !== activePointerId) return;
  resizing.value = false;
  activePointerId = null;
  window.removeEventListener('pointermove', onSplitterMove);
  window.removeEventListener('pointerup', onSplitterUp);
  window.removeEventListener('pointercancel', onSplitterUp);
  if (listWidth.value != null) saveListWidth(clampListW(listWidth.value));
}
function resetListWidth() {
  listWidth.value = null;
  saveListWidth(null);
}
function onSplitterKey(event: KeyboardEvent) {
  listMaxW.value = computeListMaxW();
  const base = listEl.value?.getBoundingClientRect().width || effectiveListW.value;
  if (event.key === 'ArrowLeft') {
    event.preventDefault();
    listWidth.value = clampListW(base - 20);
    saveListWidth(listWidth.value);
  } else if (event.key === 'ArrowRight') {
    event.preventDefault();
    listWidth.value = clampListW(base + 20);
    saveListWidth(listWidth.value);
  } else if (event.key === 'Home') {
    event.preventDefault();
    resetListWidth();
  }
}
function onViewportResize() {
  listMaxW.value = computeListMaxW();
  if (listWidth.value != null) {
    listWidth.value = clampListW(listWidth.value);
  }
}
/** 从别处带着 ?session= 进来、但不在已加载列表里的会话，临时补成一个任务 */
const extra = ref<ConvTask[]>([]);

// 每分钟推进一次「现在」，驱动今天 / 时间显示
const now = ref(new Date());
let clockTimer: ReturnType<typeof setInterval> | null = null;

const allTasks = computed(() => [
  ...cc.tasks.value,
  ...extra.value.filter((x) => !cc.tasks.value.some((t) => t.id === x.id)),
]);
const counts = computed(
  () =>
    Object.fromEntries(
      [...MAIN_VIEWS, ...MORE_VIEWS].map((v) => [v, allTasks.value.filter((t) => inView(t, v, now.value)).length]),
    ) as Record<View, number>,
);
const countTone = (v: View) =>
  v === 'waiting' && counts.value.waiting ? 'cc-num--warn' : v === 'now' && counts.value.now ? 'cc-num--run' : '';
// 搜索时不受视图限制（找回的东西可能已经归档），只排除回收站
const pool = computed(() =>
  allTasks.value.filter(
    (t) =>
      (q.value ? taskBucket(t) !== 'deleted' && matches(t, q.value) : inView(t, view.value, now.value)) &&
      (!project.value || t.project === project.value),
  ),
);
const usesExecutor = (t: ConvTask, key: string) => flat(t).some((e) => executorGroup(e.executor) === key);
const visible = computed(() =>
  sortTasks(
    pool.value.filter((t) => !executor.value || usesExecutor(t, executor.value)),
    sort.value,
  ),
);

// 执行者胶囊：只列当前范围里出现过的；本平台智能体在前，然后是常见编码工具，其余按名字
const executors = computed(() => {
  const seen = new Map<string, { key: string; name: string; count: number }>();
  for (const task of pool.value) {
    const keys = new Set(flat(task).map((e) => executorGroup(e.executor)));
    for (const key of keys) {
      const e = flat(task).find((x) => executorGroup(x.executor) === key)!;
      const name = key === 'ag' ? t('cc.platform') : key === 'flow' ? t('cc.flow.group') : e.executorName;
      const item = seen.get(key) ?? { key, name, count: 0 };
      item.count++;
      seen.set(key, item);
    }
  }
  const order = ['ag', ...KNOWN_TOOLS];
  const rank = (k: string) => (order.includes(k) ? order.indexOf(k) : order.length);
  return [...seen.values()].sort((a, b) => rank(a.key) - rank(b.key) || a.name.localeCompare(b.name));
});
const projects = computed(() => [...new Set(allTasks.value.map((t) => t.project).filter(Boolean))].sort());

const chips = computed(() => {
  const out: { key: 'q' | 'executor' | 'project'; label: string }[] = [];
  if (q.value) out.push({ key: 'q', label: t('cc.chipSearch', { q: q.value }) });
  if (executor.value)
    out.push({ key: 'executor', label: executors.value.find((g) => g.key === executor.value)?.name ?? executor.value });
  if (project.value) out.push({ key: 'project', label: project.value });
  return out;
});
function unset(key: 'q' | 'executor' | 'project') {
  if (key === 'q') q.value = '';
  else if (key === 'executor') executor.value = '';
  else project.value = '';
}

// 分组：进行中 · 等你 / 今天 / 昨天 / 本周 / 更早
function groupOf(task: ConvTask): string {
  if (!MORE_VIEWS.includes(view.value) && ['waiting', 'running'].includes(taskStatus(task))) return 'live';
  const last = taskLast(task);
  if (sameDay(last, now.value)) return 'today';
  const days = (now.value.getTime() - Date.parse(last)) / 864e5;
  return days < 2 ? 'yesterday' : days < 7 ? 'week' : 'older';
}
const grouped = computed(() => {
  const out: { key: string; items: ConvTask[] }[] = [];
  for (const task of visible.value) {
    const key = groupOf(task);
    const g = out.find((x) => x.key === key);
    if (g) g.items.push(task);
    else out.push({ key, items: [task] });
  }
  return out;
});

const task = computed(() => allTasks.value.find((x) => x.id === selId.value));
const exec = computed<Execution | undefined>(() =>
  task.value ? flat(task.value).find((e) => e.id === execId.value) : undefined,
);
const pickedTasks = computed(() => allTasks.value.filter((x) => picked.value.has(x.id)));

const when = (iso: string) => (iso ? dayOrClock(iso, now.value) : '');
function keyLine(task: ConvTask): { text: string; tone: string } {
  const xs = flat(task);
  const waiting = xs.find((e) => e.status === 'waiting');
  if (waiting)
    return {
      text: t('cc.waitingLine', { who: waiting.executorName, what: t(`cc.reason.${waiting.reason || 'input'}`) }),
      tone: 'wait',
    };
  const latest = [...xs].sort((a, b) => a.last.localeCompare(b.last)).pop();
  if (needsReview(task)) return { text: t('cc.review.line', { who: latest?.executorName ?? '' }), tone: 'wait' };
  if (taskStatus(task) === 'failed') return { text: latest?.detail || t('cc.status.failed'), tone: 'fail' };
  return { text: latest?.detail || '', tone: '' };
}
function uniqueExecutors(task: ConvTask) {
  const seen = new Set<string>();
  return flat(task).filter((e) => !seen.has(e.executor) && seen.add(e.executor));
}
function rowMeta(task: ConvTask) {
  const names = uniqueExecutors(task).map((e) => e.executorName);
  const who =
    names.length > 2
      ? workflowI18n.global.t('runObservatory.team.additionalNames', {
          names: names.slice(0, 2).join('、'),
          count: names.length,
        })
      : names.join('、');
  const cost = sumOf(task, 'costUsd');
  return [who, task.project, pro.value && cost ? `$${cost.toFixed(2)}` : ''].filter(Boolean).join(' · ');
}

// ——— 五色状态灯：绿=进行中 · 黄=被打断待确认 · 蓝=执行完成（点击变灰已结束）· 灰=已结束 · 红=异常中断 ———
function rowLight(row: ConvTask) {
  return taskLight(row);
}

// ——— 选择 ———
function selectTask(id: string) {
  selId.value = id;
  const target = allTasks.value.find((x) => x.id === id);
  selectExec(target ? (defaultExecution(target)?.id ?? '') : '');
  tab.value = 'talk';
}
function selectExec(id: string) {
  execId.value = id;
  const e = task.value ? flat(task.value).find((x) => x.id === id) : undefined;
  if (e?.kind !== 'session') return;
  chatMounted.value = true;
  // 嵌入的对话引擎看地址里的 session / agent 决定显示哪段会话
  if (route.query.session !== e.refId)
    void router.replace({ query: { ...route.query, session: e.refId, agent: e.agentId || undefined } });
}
function onRow(task: ConvTask, event: MouseEvent) {
  if (event.shiftKey || picked.value.size) return togglePick(task.id);
  // 新任务的草稿藏起来留着；交给下一位是跟着当前任务的，换任务就不要了
  if (composer.value?.mode === 'handoff') composer.value = null;
  composerOpen.value = false;
  selectTask(task.id);
}
function togglePick(id: string) {
  const next = new Set(picked.value);
  if (!next.delete(id)) next.add(id);
  picked.value = next;
}
function setView(v: View) {
  viewTouched = true;
  view.value = v;
  q.value = '';
  picked.value = new Set();
}
// 选中的任务不在当前范围里了（切视图、归档了）→ 换成第一个
watch(visible, (list) => {
  if (!list.some((x) => x.id === selId.value)) selectTask(list[0]?.id ?? '');
  else if (task.value && !flat(task.value).some((e) => e.id === execId.value))
    selectExec(defaultExecution(task.value)?.id ?? '');
});
watch(view, (v) => {
  if (v === 'archived') void cc.ensureBucket('archived');
  if (v === 'trash') void cc.ensureBucket('deleted');
});
// C1：搜索走后端（标题 / 摘要 / 编号），输入停 300ms 再发；本地已加载的仍即时过滤
let searchTimer: ReturnType<typeof setTimeout> | null = null;
watch(q, (v) => {
  if (v) void cc.ensureBucket('archived');
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(() => void cc.searchRemote(v), v ? 300 : 0);
});
const moreBucket = computed<Bucket>(() =>
  view.value === 'archived' ? 'archived' : view.value === 'trash' ? 'deleted' : 'active',
);
const moreCount = computed(() => cc.moreSessions.value[moreBucket.value] ?? 0);
const loadingMore = ref(false);
async function loadMoreSessions() {
  loadingMore.value = true;
  try {
    await cc.loadMore(moreBucket.value);
  } finally {
    loadingMore.value = false;
  }
}
// C9：默认视图「现在」为空时落到「今天」，再空落到「全部」（只在首次加载完、用户还没动过视图时）
let viewTouched = false;
watch(
  () => cc.loaded.value,
  (ok) => {
    if (!ok || viewTouched || view.value !== 'now' || counts.value.now) return;
    view.value = counts.value.today ? 'today' : 'all';
  },
);

// 从别处带着 ?session= 进来（含页面已挂载时通过指令条/派单弹窗跳入新 session）：持续监听并自动刷新定位
let sessionLinkSeq = 0;

async function focusSessionDeepLink(sid: string) {
  const cleanId = sid.trim();
  if (!cleanId) return;
  const seq = ++sessionLinkSeq;
  if (composerOpen.value) composerOpen.value = false;

  // 若当前已经聚焦在该执行流上，仅确保对话区挂载展示，避免内部点选列表行时重复触发 refresh
  if (
    cc.loaded.value &&
    execId.value === `session:${cleanId}` &&
    task.value &&
    flat(task.value).some((e) => e.id === `session:${cleanId}`)
  ) {
    chatMounted.value = true;
    tab.value = 'talk';
    return;
  }

  let found = cc.loaded.value
    ? allTasks.value.find((x) => x.anchorId === cleanId || flat(x).some((e) => e.id === `session:${cleanId}`))
    : undefined;

  if (!found) {
    await cc.refresh();
    if (seq !== sessionLinkSeq) return;
    found = allTasks.value.find((x) => x.anchorId === cleanId || flat(x).some((e) => e.id === `session:${cleanId}`));
  }

  if (!found) {
    try {
      const s = await getSession(cleanId);
      if (seq !== sessionLinkSeq) return;
      const e = fromSession(s, { agentNames: cc.agentNames.value, teamNames: cc.teamNames.value });
      found = { id: `auto:${e.id}`, title: e.what || e.executorName, origin: 'auto', project: '', chain: [e] };
      extra.value = [found, ...extra.value.filter((item) => item.id !== found!.id)];
      if (e.bucket !== 'active') view.value = e.bucket === 'archived' ? 'archived' : 'trash';
      else view.value = 'all';
    } catch {
      return;
    }
  } else if (!visible.value.some((x) => x.id === found!.id)) {
    q.value = '';
    executor.value = '';
    project.value = '';
    if (!visible.value.some((x) => x.id === found!.id)) {
      view.value = 'all';
    }
  }

  await nextTick();
  if (seq !== sessionLinkSeq) return;
  if (flat(found).some((e) => e.id === `session:${cleanId}`)) {
    selId.value = found.id;
    tab.value = 'talk';
    selectExec(`session:${cleanId}`);
  } else {
    selectTask(found.id);
  }
}

watch(
  () => route.query.session,
  (rawSession) => {
    const sid = typeof rawSession === 'string' ? rawSession.trim() : '';
    if (sid) void focusSessionDeepLink(sid);
  },
  { immediate: true },
);

// 从任务页、看板带着 ?task= 进来（没有承载会话的任务，如派给流程 / 运行台的）：持续监听并选中这条任务
watch(
  [() => route.query.task, () => cc.loaded.value],
  async ([rawTask, loaded]) => {
    const targetTask = typeof rawTask === 'string' ? rawTask.trim() : '';
    if (!loaded || !targetTask) return;
    if (!allTasks.value.some((x) => x.id === targetTask)) {
      await cc.refresh();
    }
    if (!allTasks.value.some((x) => x.id === targetTask)) return;
    if (!visible.value.some((x) => x.id === targetTask)) view.value = 'all';
    await nextTick();
    selectTask(targetTask);
  },
  { immediate: true },
);

async function onCommandDone(ev: Event) {
  const detail = (ev as CustomEvent<CommandDoneDetail>).detail;
  await cc.refresh();
  const targetSession =
    detail?.intent === 'delegate'
      ? detail.task?.session_id ||
        detail.task?.source_ref ||
        (typeof route.query.session === 'string' && route.query.session.trim()) ||
        ''
      : '';
  if (targetSession && detail?.intent === 'delegate') {
    await focusSessionDeepLink(targetSession);
  }
}

async function openCurrentTaskEvalDialog() {
  const currentTask = task.value;
  if (!currentTask || addingToEval.value) return;
  const currentExec = exec.value ?? defaultExecution(currentTask);
  if (currentExec?.executor.startsWith('team:')) {
    await evalCase.openWith({ input: '', expected_output: '', is_team: true });
    return;
  }
  let inputText = currentExec?.hand || currentExec?.what || currentTask.title || '';
  let outputText = currentExec?.detail || '';
  const sessionId = currentExec?.kind === 'session' ? currentExec.refId : (currentTask.anchorId ?? '');

  if (sessionId) {
    addingToEval.value = true;
    try {
      const msgRes = await listSessionChatMessages(sessionId, 50);
      const lastUser = [...msgRes.items].reverse().find((m) => m.role === 'user' && m.content_markdown?.trim());
      const lastAssistant = [...msgRes.items]
        .reverse()
        .find((m) => m.role === 'assistant' && m.content_markdown?.trim());
      if (lastUser?.content_markdown?.trim()) inputText = lastUser.content_markdown.trim();
      if (lastAssistant?.content_markdown?.trim()) outputText = lastAssistant.content_markdown.trim();
    } catch {
      // 消息拉取失败时降级使用执行摘要与任务标题预填
    } finally {
      addingToEval.value = false;
    }
  }

  await evalCase.openWith({
    input: inputText,
    expected_output: outputText,
    source_task_id: currentTask.officeId || currentTask.id,
    source_session_id: sessionId || undefined,
  });
}

// ——— 操作 ———
function report(kind: 'archive' | 'restore' | 'delete', r: ActionResult, undo?: () => void) {
  const parts = [t(`cc.done.${kind}`, { n: r.done })];
  if (r.skipped) parts.push(t('cc.done.skipped', { n: r.skipped }));
  if (r.failed) parts.push(t('cc.done.failed', { n: r.failed }));
  Notify.create({
    type: r.failed ? 'warning' : 'positive',
    message: parts.join('；'),
    actions: undo && r.done ? [{ label: t('cc.action.undo'), color: 'white', handler: undo }] : [],
  });
}
async function guarded<T>(fn: () => Promise<T>): Promise<T | undefined> {
  busy.value = true;
  try {
    return await fn();
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
    return undefined;
  } finally {
    busy.value = false;
  }
}
async function undoRestoreSessions(sessionIds: string[]) {
  if (!sessionIds.length) return;
  const r = await guarded(() => cc.restoreSessionIds(sessionIds));
  if (r) report('restore', r);
}
async function archiveTasks(list: ConvTask[]) {
  const sessionIds = list
    .flatMap(flat)
    .filter((e) => e.kind === 'session' && e.bucket === 'active' && e.status !== 'running' && e.status !== 'waiting')
    .map((e) => e.refId);
  const r = await guarded(() => cc.archive(list));
  picked.value = new Set();
  if (r) {
    report('archive', r, sessionIds.length ? () => void undoRestoreSessions(sessionIds) : undefined);
  }
}
async function restoreTasks(list: ConvTask[]) {
  const r = await guarded(() => cc.restore(list));
  picked.value = new Set();
  if (r) report('restore', r);
}
async function deleteTasks(list: ConvTask[]) {
  const xs = list.flatMap(flat);
  const sessionIds = xs.filter((e) => e.kind === 'session' && e.bucket !== 'deleted').map((e) => e.refId);
  const n = (kind: Execution['kind']) => xs.filter((e) => e.kind === kind).length;
  const live = xs.filter((e) => e.kind === 'terminal' && (e.status === 'running' || e.status === 'waiting')).length;
  const lines = [
    n('session') ? t('cc.confirm.session', { n: n('session') }) : '',
    n('terminal') ? t('cc.confirm.terminal', { n: n('terminal') }) : '',
    live ? t('cc.confirm.live', { n: live }) : '',
    n('bridge') ? t('cc.confirm.bridge', { n: n('bridge') }) : '',
    n('flow') ? t('cc.confirm.flow', { n: n('flow') }) : '',
  ].filter(Boolean);
  const ok = await confirm({
    title: t('cc.confirm.title', { n: list.length, execs: xs.length }),
    message: lines.join('\n'),
    tone: 'danger',
    confirmLabel: t('cc.action.delete'),
  });
  if (!ok) return;
  const r = await guarded(() => cc.remove(list));
  picked.value = new Set();
  if (r) {
    report('delete', r, sessionIds.length ? () => void undoRestoreSessions(sessionIds) : undefined);
  }
}
async function pin() {
  if (task.value) await guarded(() => cc.togglePin(task.value!));
}
// ——— 新任务 / 交给下一位（右栏面板） ———
type ComposerState = {
  key: number;
  mode: 'new' | 'handoff';
  files?: File[];
  to?: ComposerPick;
  /** 预选的执行者：`agent:<id>` / `team:<id>` / 工具键 */
  prefer?: string;
  reject?: boolean;
};
const composer = ref<ComposerState | null>(null);
const composerOpen = ref(false);
const composerEl = ref<InstanceType<typeof CcComposer> | null>(null);
let composerSeq = 0;
const taskFiles = useTaskFiles(task);
watch(tab, (next) => {
  if (next === 'files') void taskFiles.reload();
});
const taskFilesCount = computed(
  () => taskFiles.inputs.value.length + taskFiles.outputs.value.reduce((acc, g) => acc + g.files.length, 0),
);

// ——— 任务工作空间绑定（与「工作台 › 资料」同源，落会话 metadata） ———
// C8：以服务端（会话 metadata）为准；本地只在写入进行中做乐观显示，失败提示并回退。
type WorkspaceBinding = { libId: string; dir: string; name: string };
const EMPTY_BINDING: WorkspaceBinding = { libId: '', dir: '', name: '' };
try {
  // 旧版把绑定长期缓存在本机并压过服务端，这里一次性清掉
  window.localStorage.removeItem('cc.task.workspace');
} catch {
  /* storage unavailable */
}
const pendingWorkspaceBinding = ref<{ taskId: string; binding: WorkspaceBinding } | null>(null);
const activeWorkspaceBinding = computed<WorkspaceBinding>(() => {
  const currentTask = task.value;
  if (!currentTask) return EMPTY_BINDING;
  const pending = pendingWorkspaceBinding.value;
  if (pending && pending.taskId === currentTask.id) return pending.binding;
  const sessionExec = flat(currentTask).find((e) => e.kind === 'session' && e.workspaceLibId);
  if (sessionExec) {
    return {
      libId: sessionExec.workspaceLibId ?? '',
      dir: sessionExec.workspaceDir ?? '',
      name: sessionExec.workspaceName ?? '',
    };
  }
  return EMPTY_BINDING;
});

async function onSelectWorkspace(binding: WorkspaceBinding) {
  const currentTask = task.value;
  if (!currentTask) return;
  pendingWorkspaceBinding.value = { taskId: currentTask.id, binding };
  try {
    await cc.bindWorkspace(currentTask, binding);
  } catch (err) {
    Notify.create({
      type: 'negative',
      message: t('cc.workspace.bindFailed', { msg: parseKratosApiError(err).message || String(err) }),
    });
  } finally {
    // bindWorkspace 已在写入后刷新；成功时服务端数据接手，失败时回到原绑定
    pendingWorkspaceBinding.value = null;
  }
}

function onSendFileToChat(payload: { name: string; path: string; source: 'library' | 'artifact' }) {
  tab.value = 'talk';
  window.dispatchEvent(new CustomEvent('aranea:chat-insert-ref', { detail: payload }));
}

// ——— 任务重命名（悬停浮动栏「编辑」） ———
const renameDlg = ref<{ open: boolean; target: ConvTask | null; title: string; saving: boolean }>({
  open: false,
  target: null,
  title: '',
  saving: false,
});

function openRenameRow(row: ConvTask) {
  renameDlg.value = { open: true, target: row, title: row.title, saving: false };
}

async function submitRename() {
  const target = renameDlg.value.target;
  const nextTitle = renameDlg.value.title.trim();
  if (!target || !nextTitle || renameDlg.value.saving) return;
  renameDlg.value.saving = true;
  try {
    const ok = await cc.rename(target, nextTitle);
    if (ok) {
      Notify.create({ type: 'positive', message: t('cc.rename.done') });
    }
    renameDlg.value.open = false;
  } catch (err) {
    Notify.create({ type: 'negative', message: parseKratosApiError(err).message });
  } finally {
    renameDlg.value.saving = false;
  }
}
// 最近用过的同事：任务里出现过的本平台智能体 / 团队，按最近动静排
const recent = computed(() => {
  const seen = new Map<string, string>();
  for (const e of allTasks.value.flatMap(flat))
    if (executorGroup(e.executor) === 'ag' && e.last > (seen.get(e.executor) ?? '')) seen.set(e.executor, e.last);
  return [...seen.entries()].sort((a, b) => b[1].localeCompare(a[1])).map(([k]) => k);
});

function openNew(files?: File[]) {
  // 藏起来的新任务草稿还在就接着写
  if (composer.value?.mode === 'new') {
    if (files?.length) composerEl.value?.addFiles(files);
  } else composer.value = { key: ++composerSeq, mode: 'new', files };
  composerOpen.value = true;
}
function openHandoff(to: ComposerPick, opts: { reject?: boolean; prefer?: string } = {}) {
  if (!task.value) return;
  composer.value = { key: ++composerSeq, mode: 'handoff', to, ...opts };
  composerOpen.value = true;
}
function handover(to: 'spirit' | 'agent' | 'tool') {
  openHandoff(to);
}
async function onSent(r: { anchorId: string; sessionId: string }) {
  composer.value = null;
  composerOpen.value = false;
  await cc.refresh();
  const hit = allTasks.value.find(
    (x) => x.anchorId === r.anchorId || flat(x).some((e) => e.kind === 'session' && e.refId === r.sessionId),
  );
  if (!hit) return;
  q.value = '';
  if (!visible.value.some((x) => x.id === hit.id)) view.value = 'all';
  await nextTick();
  selectTask(hit.id);
  if (r.sessionId && flat(hit).some((e) => e.id === `session:${r.sessionId}`)) selectExec(`session:${r.sessionId}`);
}
async function approve() {
  if (!task.value) return;
  const ok = await guarded(async () => {
    await cc.approve(task.value!);
    return true;
  });
  if (ok) Notify.create({ type: 'positive', message: t('cc.review.approved') });
}
async function approveRow(row: ConvTask) {
  const ok = await guarded(async () => {
    await cc.approve(row);
    return true;
  });
  if (ok) Notify.create({ type: 'positive', message: t('cc.review.approved') });
}
async function pinRow(row: ConvTask) {
  await guarded(() => cc.togglePin(row));
}
function continueRow(row: ConvTask) {
  selectTask(row.id);
  openHandoff('spirit');
}

// ——— 把文件拖到页面上：带着这些文件新建任务（新任务面板开着就加进去） ———
const dragging = ref(false);
let dragDepth = 0;
const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files');
function onDragEnter(e: DragEvent) {
  if (!hasFiles(e)) return;
  dragDepth++;
  dragging.value = true;
}
function onDragLeave(e: DragEvent) {
  if (!hasFiles(e)) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (!dragDepth) dragging.value = false;
}
function onDrop(e: DragEvent) {
  dragDepth = 0;
  dragging.value = false;
  const files = Array.from(e.dataTransfer?.files ?? []);
  if (files.length) openNew(files);
}

// ——— 键盘：/ 搜索，列表获焦时 J / K 换任务，[ ] 换执行，X 勾选，Shift+E 归档（带确认），Esc 退出勾选 ———
function onKey(event: KeyboardEvent) {
  if (event.ctrlKey || event.metaKey || event.altKey) return;
  const activeEl = document.activeElement as HTMLElement | null;
  const tag = activeEl?.tagName ?? '';
  if (/INPUT|TEXTAREA|SELECT/.test(tag) || activeEl?.isContentEditable) {
    if (event.key === 'Escape' && activeEl === searchEl.value) searchEl.value?.blur();
    return;
  }
  // 对话区、新任务面板里的按键不抢
  if (activeEl?.closest('.cc-chat, .cc-xview__term, .cc-np')) return;
  if (event.key === 'Escape' && composer.value && composerOpen.value) {
    composer.value = null;
    return;
  }
  if (event.key === '/') {
    event.preventDefault();
    searchEl.value?.focus();
    return;
  }
  if (event.key === 'Escape' && picked.value.size) {
    picked.value = new Set();
    return;
  }
  // 单键列表操作仅在左侧任务列表区域获焦时生效，防止焦点失配时误触
  if (!activeEl?.closest('.cc-lb')) return;
  if (event.key === 'n') {
    event.preventDefault();
    openNew();
    return;
  }
  const list = visible.value;
  const i = list.findIndex((x) => x.id === selId.value);
  const move = (d: number) => {
    const next = list[Math.min(list.length - 1, Math.max(0, i + d))];
    if (!next) return;
    selectTask(next.id);
    document.getElementById(`cc-row-${next.id}`)?.scrollIntoView({ block: 'nearest' });
  };
  if (event.key === 'j' || event.key === 'ArrowDown') move(1);
  else if (event.key === 'k' || event.key === 'ArrowUp') move(-1);
  else if ((event.key === '[' || event.key === ']') && task.value) {
    const xs = flat(task.value);
    const j = xs.findIndex((e) => e.id === execId.value) + (event.key === ']' ? 1 : -1);
    if (xs[j]) selectExec(xs[j].id);
  } else if (event.key === 'x' && selId.value) togglePick(selId.value);
  else if (event.key === 'E' && event.shiftKey && task.value && taskBucket(task.value) === 'active') {
    const target = task.value;
    void confirm({
      title: t('cc.action.archive'),
      message: target.title || target.id,
      tone: 'primary',
      confirmLabel: t('cc.action.archive'),
    }).then((ok) => {
      if (ok) void archiveTasks([target]);
    });
  }
}
onMounted(() => {
  listMaxW.value = computeListMaxW();
  if (listWidth.value != null) listWidth.value = clampListW(listWidth.value);
  window.addEventListener('keydown', onKey);
  window.addEventListener('resize', onViewportResize);
  window.addEventListener(COMMAND_DONE_EVENT, onCommandDone);
  clockTimer = setInterval(() => (now.value = new Date()), 60_000);
});
onUnmounted(() => {
  onSplitterUp();
  window.removeEventListener('keydown', onKey);
  window.removeEventListener('resize', onViewportResize);
  window.removeEventListener(COMMAND_DONE_EVENT, onCommandDone);
  if (clockTimer) clearInterval(clockTimer);
});

type CcCtxTarget =
  | { kind: 'row'; row: ConvTask }
  | { kind: 'exec'; exec: Execution }
  | { kind: 'list' };

const ctxMenu = ref<{ visible: boolean; x: number; y: number; target: CcCtxTarget | null }>({
  visible: false,
  x: 0,
  y: 0,
  target: null,
});

function closeContextMenu() {
  ctxMenu.value.visible = false;
  ctxMenu.value.target = null;
}

function onPageContextMenu(event: MouseEvent) {
  if (shouldAllowNativeContextMenu(event)) return;
  event.preventDefault();
  closeContextMenu();
}

function openRowContextMenu(event: MouseEvent, row: ConvTask) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'row', row } };
}

function openExecContextMenu(event: MouseEvent, execItem: Execution) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'exec', exec: execItem } };
}

function openListContextMenu(event: MouseEvent) {
  ctxMenu.value = { visible: true, x: event.clientX, y: event.clientY, target: { kind: 'list' } };
}

const ctxMenuTitle = computed(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return '';
  if (tgt.kind === 'row') return tgt.row.title;
  if (tgt.kind === 'exec') return tgt.exec.executorName;
  return t('cc.listLabel');
});

const ctxMenuMeta = computed(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return '';
  if (tgt.kind === 'row') return rowMeta(tgt.row);
  if (tgt.kind === 'exec') return tgt.exec.what;
  return '';
});

const ctxMenuItems = computed<AppContextMenuItem[]>(() => {
  const tgt = ctxMenu.value.target;
  if (!tgt) return [];

  if (tgt.kind === 'list') {
    return [
      { key: 'newConv', label: t('workbenchCtx.newConversation'), icon: 'add' },
      { key: 'refresh', label: t('workbenchCtx.refresh'), icon: 'refresh' },
    ];
  }

  if (tgt.kind === 'exec') {
    const items: AppContextMenuItem[] = [
      { key: 'viewTalk', label: t('workbenchCtx.viewTalk'), icon: 'chat_bubble_outline' },
      { key: 'viewFiles', label: t('workbenchCtx.viewFiles'), icon: 'folder_open' },
      { key: 'copyExec', label: t('workbenchCtx.copyContent'), icon: 'content_copy', dividerBefore: true },
    ];
    if (task.value && taskBucket(task.value) === 'active') {
      items.push({ key: 'handoverNext', label: t('cc.action.next'), icon: 'play_arrow', dividerBefore: true });
    }
    return items;
  }

  const row = tgt.row;
  const bucket = taskBucket(row);
  const pinned = taskPinned(row);
  const items: AppContextMenuItem[] = [];

  if (bucket === 'active') {
    items.push({ key: 'continue', label: t('cc.action.next'), icon: 'play_arrow' });
    if (!isPureChat(row) && rowLight(row) === 'done') {
      items.push({ key: 'approve', label: t('cc.light.done'), icon: 'check_circle_outline', disabled: busy.value });
    }
  }
  if (bucket !== 'deleted') {
    items.push({ key: 'rename', label: t('cc.action.rename'), icon: 'edit', disabled: busy.value });
    items.push({
      key: 'pin',
      label: t(pinned ? 'cc.action.unpin' : 'cc.action.pin'),
      icon: pinned ? 'star' : 'star_border',
      disabled: busy.value,
    });
  }
  items.push({ key: 'copyTitle', label: t('workbenchCtx.copyTitle'), icon: 'content_copy', dividerBefore: items.length > 0 });
  if (bucket === 'active') {
    items.push({
      key: 'archive',
      label: t('cc.action.archive'),
      icon: 'archive',
      disabled: busy.value,
      dividerBefore: true,
    });
  } else {
    items.push({
      key: 'restore',
      label: t(bucket === 'deleted' ? 'cc.action.restore' : 'cc.action.unarchive'),
      icon: bucket === 'deleted' ? 'restore_from_trash' : 'unarchive',
      disabled: busy.value,
      dividerBefore: true,
    });
  }
  if (bucket !== 'deleted') {
    items.push({
      key: 'delete',
      label: t('cc.action.delete'),
      icon: 'delete_outline',
      danger: true,
      disabled: busy.value,
    });
  }
  return items;
});

async function copyText(text: string) {
  if (!text) return;
  try {
    await navigator.clipboard?.writeText(text);
    Notify.create({ type: 'positive', message: t('workbenchCtx.copied'), timeout: 1600 });
  } catch {
    // ignore clipboard errors in restricted contexts
  }
}

function onContextMenuAction(action: string) {
  const tgt = ctxMenu.value.target;
  if (!tgt) return;

  if (tgt.kind === 'list') {
    if (action === 'newConv') openNew();
    else if (action === 'refresh') void cc.refresh();
    return;
  }

  if (tgt.kind === 'exec') {
    if (action === 'viewTalk') {
      selectExec(tgt.exec.id);
      tab.value = 'talk';
    } else if (action === 'viewFiles') {
      selectExec(tgt.exec.id);
      tab.value = 'files';
    } else if (action === 'copyExec') {
      void copyText(tgt.exec.what || tgt.exec.executorName);
    } else if (action === 'handoverNext') {
      handover('spirit');
    }
    return;
  }

  const row = tgt.row;
  if (action === 'continue') continueRow(row);
  else if (action === 'approve') void approveRow(row);
  else if (action === 'rename') openRenameRow(row);
  else if (action === 'pin') void pinRow(row);
  else if (action === 'copyTitle') void copyText(row.title);
  else if (action === 'archive') void archiveTasks([row]);
  else if (action === 'restore') void restoreTasks([row]);
  else if (action === 'delete') void deleteTasks([row]);
}
</script>
