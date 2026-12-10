<template>
  <!--
    全局统一新建与交办任务弹框：
    从任务页、今日页、看板节点、底部指令窗「转为任务」等任意入口触发 openAssign 时，
    统一打开居中模态框 TaskCreateDialog（内置公共级联对象选择面板 AppTargetPickerPopover），不再弹出旧版右侧抽屉。
  -->
  <TaskCreateDialog
    :open="open"
    :initial-prefix="req?.text || ''"
    :initial-files="req?.files || []"
    :initial-mode="resolvedMode"
    :initial-to="req?.to || ''"
    :initial-prefer="req?.prefer || ''"
    @close="onClose"
    @created="onCreated"
  />
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import TaskCreateDialog from '../../../components/tasks/TaskCreateDialog.vue';
import { CC_REFRESH_EVENT } from '../../chat/composables/useComposerDispatch';
import type { OfficeTaskRow } from '../../office/types';
import type { Recipient } from '../../today/command';
import { COMMAND_DONE_EVENT, type CommandDoneDetail } from '../../today/useCommandRunner';
import { OPEN_ASSIGN_EVENT, pushRecent, type AssignRequest } from '../assign';

const router = useRouter();
const open = ref(false);
const req = ref<AssignRequest | null>(null);

const resolvedMode = computed<'todo' | 'ai'>(() => {
  if (req.value?.to || req.value?.prefer) return 'ai';
  return 'todo';
});

function onOpen(event: Event) {
  req.value = (event as CustomEvent<AssignRequest>).detail ?? {};
  open.value = true;
}

function onClose() {
  open.value = false;
  req.value = null;
}

async function onCreated(payload: {
  task: OfficeTaskRow;
  dispatched: boolean;
  link?: string;
  warning?: string;
  recipient?: Recipient | null;
}) {
  if (payload.recipient && (payload.recipient.kind === 'agent' || payload.recipient.kind === 'team')) {
    pushRecent(`${payload.recipient.kind}:${payload.recipient.id}`);
  }
  open.value = false;
  req.value = null;

  window.dispatchEvent(
    new CustomEvent<CommandDoneDetail>(COMMAND_DONE_EVENT, {
      detail: { intent: payload.dispatched ? 'delegate' : 'task', task: payload.task },
    }),
  );
  window.dispatchEvent(new CustomEvent(CC_REFRESH_EVENT));

  if (payload.dispatched && payload.link && payload.recipient?.kind !== 'tool') {
    const qIndex = payload.link.indexOf('?');
    const params = new URLSearchParams(qIndex >= 0 ? payload.link.slice(qIndex + 1) : '');
    const sid = params.get('session');
    if (sid) {
      await router.push({ name: 'chat', query: { session: sid } });
    }
  }
}

onMounted(() => window.addEventListener(OPEN_ASSIGN_EVENT, onOpen));
onBeforeUnmount(() => window.removeEventListener(OPEN_ASSIGN_EVENT, onOpen));
</script>
