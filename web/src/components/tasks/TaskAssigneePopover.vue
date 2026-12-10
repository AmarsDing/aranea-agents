<template>
  <!-- 任务模块复用全局公共 AppTargetPickerPopover 级联对象选择面板 -->
  <AppTargetPickerPopover
    ref="innerRef"
    :selected-key="selectedKey"
    :project="project"
    :autofocus="autofocus"
    :show-tools="showTools"
    @pick="emit('pick', $event)"
  />
</template>

<script setup lang="ts">
import { ref } from 'vue';
import type { Recipient } from '../../features/today/command';
import AppTargetPickerPopover from '../common/AppTargetPickerPopover.vue';

withDefaults(
  defineProps<{
    selectedKey?: string;
    project?: string;
    autofocus?: boolean;
    showTools?: boolean;
  }>(),
  {
    selectedKey: '',
    project: '',
    autofocus: true,
    showTools: true,
  },
);

const emit = defineEmits<{
  pick: [recipient: Recipient];
}>();

const innerRef = ref<{ focusSearch: () => void; closeFlyoutNow: () => void } | null>(null);

defineExpose({
  focusSearch: () => innerRef.value?.focusSearch(),
  closeFlyoutNow: () => innerRef.value?.closeFlyoutNow(),
});
</script>
