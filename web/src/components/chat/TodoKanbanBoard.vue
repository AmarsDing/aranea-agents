<template>
  <div v-if="boardState && boardState.todos.length > 0" class="todo-kanban">
    <div
      class="todo-kanban__header"
      role="button"
      tabindex="0"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
      @keydown.enter.prevent="expanded = !expanded"
      @keydown.space.prevent="expanded = !expanded"
    >
      <template v-if="!expanded">
        <span class="todo-kanban__summary">
          <q-icon name="checklist" size="14px" class="todo-kanban__summary-icon" />
          {{ pendingCount }} {{ t('chat.todo.pending') }} · {{ inProgressCount }} {{ t('chat.todo.inProgress') }} ·
          {{ completedCount }} {{ t('chat.todo.completed') }}
        </span>
      </template>
      <template v-else>
        <span class="todo-kanban__title">
          <q-icon name="checklist" size="14px" class="todo-kanban__title-icon" />
          {{ t('chat.todo.summary') }}
        </span>
      </template>
      <q-icon
        name="expand_more"
        size="16px"
        class="todo-kanban__toggle"
        :class="{ 'todo-kanban__toggle--expanded': expanded }"
      />
    </div>

    <div v-if="expanded" class="todo-kanban__columns">
      <TodoColumn :title="t('chat.todo.pending')" :items="pendingItems" column-key="pending" />
      <TodoColumn :title="t('chat.todo.inProgress')" :items="inProgressItems" column-key="in_progress" />
      <TodoColumn :title="t('chat.todo.completed')" :items="completedItems" column-key="completed" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { TodoBoardState, TodoItem } from '../../features/chat/agentTreeTypes';
import TodoColumn from './TodoColumn.vue';

const props = defineProps<{
  boardState: TodoBoardState | null;
}>();

const { t } = useI18n();
const expanded = ref(false);

const pendingItems = computed<TodoItem[]>(() => props.boardState?.todos.filter((t) => t.status === 'pending') ?? []);

const inProgressItems = computed<TodoItem[]>(
  () => props.boardState?.todos.filter((t) => t.status === 'in_progress') ?? [],
);

const completedItems = computed<TodoItem[]>(
  () => props.boardState?.todos.filter((t) => t.status === 'completed') ?? [],
);

const pendingCount = computed(() => pendingItems.value.length);
const inProgressCount = computed(() => inProgressItems.value.length);
const completedCount = computed(() => completedItems.value.length);
</script>

<style scoped lang="sass">
.todo-kanban
  border: 1px solid var(--glass-border)
  border-radius: 12px
  background: color-mix(in srgb, var(--glass-surface) 55%, transparent)
  margin-bottom: var(--nt-space-3)
  overflow: hidden

.todo-kanban__header
  display: flex
  align-items: center
  padding: var(--nt-space-2) var(--nt-space-3)
  cursor: pointer
  user-select: none
  transition: background 0.15s ease

  &:hover
    background: color-mix(in srgb, var(--glass-surface-hover) 50%, transparent)

.todo-kanban__summary
  font-size: var(--nt-fs-caption)
  color: var(--color-text-secondary)
  flex: 1
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.todo-kanban__summary-icon
  color: var(--color-text-secondary)

.todo-kanban__title
  font-size: var(--nt-fs-caption)
  font-weight: 600
  color: var(--color-text-secondary)
  flex: 1
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.todo-kanban__title-icon
  color: var(--color-accent)

.todo-kanban__toggle
  color: var(--color-text-secondary)
  transition: transform 0.2s ease

.todo-kanban__toggle--expanded
  transform: rotate(180deg)

.todo-kanban__columns
  display: flex
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3) var(--nt-space-3)
</style>
