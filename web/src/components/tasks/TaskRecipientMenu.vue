<template>
  <!-- 任务卡片（图3）与任务详情抽屉「派给 AI」弹出菜单：复用图4风格统一级联选择器 -->
  <q-menu
    ref="menuEl"
    v-model="menuOpen"
    class="tk-pick"
    anchor="bottom right"
    self="top right"
    :offset="[0, 6]"
    @before-show="onShow"
    @hide="onHide"
  >
    <TaskAssigneePopover ref="popoverEl" @pick="onPick" />
  </q-menu>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import type { QMenu } from 'quasar';
import type { Recipient } from '../../features/today/command';
import TaskAssigneePopover from './TaskAssigneePopover.vue';

const emit = defineEmits<{ pick: [recipient: Recipient] }>();

const menuOpen = ref(false);
const menuEl = ref<QMenu | null>(null);
const popoverEl = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);

function onShow() {
  popoverEl.value?.focusSearch();
}

function onHide() {
  popoverEl.value?.closeFlyoutNow();
}

function onPick(recipient: Recipient) {
  emit('pick', recipient);
  menuOpen.value = false;
  menuEl.value?.hide();
}
</script>
