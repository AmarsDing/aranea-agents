<template>
  <!--
    今日页的两块任务（数据与任务页同源，按生命周期分）：
      part=tasks    我的任务 = 待办（随手记录收在列表下面；新任务在底部指令窗里写，标题旁的 + 把它打开）
      part=delegated 进行中 = 我在做的 + AI 在做 / 卡住 / 做完待验收的（有在跑的就每 10 秒对一次账）
  -->
  <section class="today-tasks">
    <template v-if="part === 'tasks'">
      <header class="today-panel__head">
        <h2 class="today-panel__title">
          {{ t('today.tasks.title') }}
          <span class="today-panel__count">{{ todo.length }}</span>
        </h2>
        <span class="today-panel__acts">
          <div v-if="todo.length > 0" class="today-tasks__filters" role="tablist">
            <button
              type="button"
              role="tab"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': taskFilter === 'all' }"
              :aria-selected="taskFilter === 'all'"
              @click="taskFilter = 'all'"
            >
              {{ t('today.tasks.filterAll') }}
            </button>
            <button
              v-if="dueTodayCount > 0"
              type="button"
              role="tab"
              class="today-projects__tab"
              :class="{ 'today-projects__tab--on': taskFilter === 'today' }"
              :aria-selected="taskFilter === 'today'"
              @click="taskFilter = 'today'"
            >
              {{ t('today.tasks.filterToday') }} {{ dueTodayCount }}
            </button>
            <button
              v-if="overdueCount > 0"
              type="button"
              role="tab"
              class="today-projects__tab today-projects__tab--danger"
              :class="{ 'today-projects__tab--on': taskFilter === 'overdue' }"
              :aria-selected="taskFilter === 'overdue'"
              @click="taskFilter = 'overdue'"
            >
              {{ t('today.tasks.filterOverdue') }} {{ overdueCount }}
            </button>
          </div>
          <q-btn flat dense round size="sm" icon="add" :aria-label="t('taskBoard.newTask')" @click="emit('create')">
            <q-tooltip>{{ t('taskBoard.newTask') }}</q-tooltip>
          </q-btn>
          <router-link class="today-link" to="/tasks">{{ t('today.delegated.viewAll') }}</router-link>
        </span>
      </header>

      <div class="today-tasks__body" @contextmenu.prevent.stop="emit('panelContextmenu', $event)">
        <p v-if="tasksStatus === 'error'" class="today-note today-note--danger" role="alert">
          {{ t('today.tasks.failed') }}
        </p>
        <p v-else-if="tasksStatus === 'ok' && visibleTodo.length === 0" class="today-empty">
          {{ t('today.tasks.empty') }}
        </p>
        <ul v-else class="tk-list">
          <li
            v-for="task in visibleTodo"
            :key="task.id"
            @contextmenu.prevent.stop="emit('itemContextmenu', $event, { kind: 'task', task })"
          >
            <TaskCard
              :task="task"
              :busy="taskBusy.has(task.id)"
              :now="now"
              @open="emit('open', task, null)"
              @complete="emit('complete', task)"
              @move="emit('move', task, $event)"
              @dispatch="emit('dispatch', task, $event)"
            />
          </li>
        </ul>
        <p v-if="lastDone" class="today-tasks__undo" role="status" aria-live="polite">
          {{ t('today.tasks.completed', { title: lastDone.title }) }}
          <button type="button" class="today-link" @click="emit('undo', lastDone)">{{ t('today.tasks.undo') }}</button>
        </p>

        <details v-if="notes.length > 0" class="today-notes">
          <summary class="today-notes__summary">{{ t('today.notes.title', { n: notes.length }) }}</summary>
          <ul class="today-tasks__list">
            <li
              v-for="item in notes"
              :key="item.id"
              class="today-tasks__row"
              @contextmenu.prevent.stop="emit('itemContextmenu', $event, { kind: 'note', note: item })"
            >
              <span class="today-tasks__title">{{ item.title }}</span>
              <button type="button" class="today-link" @click="emit('dismissNote', item)">
                {{ t('today.notes.dismiss') }}
              </button>
            </li>
          </ul>
        </details>
      </div>
    </template>

    <template v-else>
      <header class="today-panel__head">
        <h2 class="today-panel__title">
          {{ t('today.delegated.title') }}
          <span class="today-panel__count">{{ doing.length + delegated.length }}</span>
          <span v-if="running" class="tk-live-tag" :title="t('taskBoard.liveHint')">
            <span class="tk-live" aria-hidden="true" />{{ t('taskBoard.live') }}
          </span>
        </h2>
        <router-link class="today-link" to="/tasks">{{ t('today.delegated.viewAll') }}</router-link>
      </header>
      <p v-if="delegatedStatus === 'error'" class="today-note today-note--danger" role="alert">
        {{ t('today.delegated.failed') }}
      </p>
      <p
        v-else-if="delegatedStatus === 'ok' && tasksStatus !== 'loading' && doing.length + delegated.length === 0"
        class="today-empty"
      >
        {{ t('today.delegated.empty') }}
      </p>
      <ul v-else class="tk-list" aria-live="polite">
        <li
          v-for="row in visibleRuns"
          :key="row.id"
          @contextmenu.prevent.stop="emit('itemContextmenu', $event, { kind: 'run', task: aiTask(row), run: row })"
        >
          <TaskCard
            :task="aiTask(row)"
            :run="row"
            :busy="row.officeTaskId ? taskBusy.has(row.officeTaskId) : false"
            :now="now"
            @open="emit('open', aiTask(row), row)"
            @accept="emit('accept', row)"
          />
        </li>
        <li
          v-for="task in doing"
          :key="task.id"
          @contextmenu.prevent.stop="emit('itemContextmenu', $event, { kind: 'task', task })"
        >
          <TaskCard
            :task="task"
            :busy="taskBusy.has(task.id)"
            :now="now"
            @open="emit('open', task, null)"
            @complete="emit('complete', task)"
            @move="emit('move', task, $event)"
            @dispatch="emit('dispatch', task, $event)"
          />
        </li>
      </ul>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import TaskCard from '../tasks/TaskCard.vue';
import type { OfficeTaskRow } from '../../features/office/types';
import { dueState, sortMyTasks, type BoardColumn } from '../../features/tasks/board';
import type { Recipient } from '../../features/today/command';
import type { DelegatedRow } from '../../features/today/logic';
import type { BlockStatus } from '../../features/today/useTodaySide';

const MAX_RUN_ROWS = 8;

const props = defineProps<{
  /** tasks = 我的任务（待办）；delegated = 进行中 */
  part: 'tasks' | 'delegated';
  /** 我的任务：待办 + 我在做 */
  tasks: OfficeTaskRow[];
  tasksStatus: BlockStatus;
  taskBusy: Set<string>;
  /** 最近一次勾选完成的任务（提供撤销）；没有时为 null */
  lastDone: OfficeTaskRow | null;
  /** 最近几条随手记录 */
  notes: OfficeTaskRow[];
  /** AI 执行（派给 AI 的任务 + 编码任务） */
  delegated: DelegatedRow[];
  /** 派给 AI 的工作台任务原始行（按 id 配对） */
  aiTasks: OfficeTaskRow[];
  delegatedStatus: BlockStatus;
  now: Date;
}>();

export type TodayTaskContextTarget =
  | { kind: 'task'; task: OfficeTaskRow }
  | { kind: 'run'; task: OfficeTaskRow | null; run: DelegatedRow }
  | { kind: 'note'; note: OfficeTaskRow };

const emit = defineEmits<{
  create: [];
  open: [task: OfficeTaskRow | null, run: DelegatedRow | null];
  complete: [task: OfficeTaskRow];
  move: [task: OfficeTaskRow, to: BoardColumn];
  dispatch: [task: OfficeTaskRow, recipient: Recipient];
  undo: [task: OfficeTaskRow];
  dismissNote: [note: OfficeTaskRow];
  /** 待验收的验收通过 */
  accept: [row: DelegatedRow];
  itemContextmenu: [event: MouseEvent, target: TodayTaskContextTarget];
  panelContextmenu: [event: MouseEvent];
}>();

const { t } = useI18n();

const taskFilter = ref<'all' | 'today' | 'overdue'>('all');
const sorted = computed(() => sortMyTasks(props.tasks));
const todo = computed(() => sorted.value.filter((task) => task.status !== 'doing'));
const dueTodayCount = computed(() => todo.value.filter((tk) => dueState(tk.due_at, props.now) === 'today').length);
const overdueCount = computed(() => todo.value.filter((tk) => dueState(tk.due_at, props.now) === 'overdue').length);
const visibleTodo = computed(() => {
  if (taskFilter.value === 'today') return todo.value.filter((tk) => dueState(tk.due_at, props.now) === 'today');
  if (taskFilter.value === 'overdue') return todo.value.filter((tk) => dueState(tk.due_at, props.now) === 'overdue');
  return todo.value;
});
const doing = computed(() => sorted.value.filter((task) => task.status === 'doing'));
const visibleRuns = computed(() => props.delegated.slice(0, MAX_RUN_ROWS));
const running = computed(() => props.delegated.some((row) => row.state === 'running'));

const byId = computed(() => new Map(props.aiTasks.map((task) => [task.id, task])));
function aiTask(row: DelegatedRow): OfficeTaskRow | null {
  return (row.officeTaskId && byId.value.get(row.officeTaskId)) || null;
}
</script>
