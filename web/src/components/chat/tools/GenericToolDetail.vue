<template>
  <div class="tool-detail">
    <div class="tool-detail__row">
      <span class="tool-detail__label-inline">{{ t('chat.toolDetail.toolName') }}</span>
      <code class="tool-detail__inline">{{ step.ToolName }}</code>
    </div>
    <div v-if="step.ToolArgs != null" class="tool-detail__row">
      <div class="tool-detail__label">{{ t('chat.toolDetail.args') }}</div>
      <pre class="tool-detail__code">{{ formatToolData(step.ToolArgs) }}</pre>
    </div>
    <div v-if="step.ToolResult != null" class="tool-detail__row">
      <div class="tool-detail__label">{{ t('chat.toolDetail.result') }}</div>
      <pre class="tool-detail__code">{{ formatToolData(step.ToolResult) }}</pre>
    </div>
    <div v-if="step.ToolErrorCode" class="tool-detail__row tool-detail__row--error">
      <div class="tool-detail__label">{{ t('chat.toolDetail.error') }}</div>
      <pre class="tool-detail__code">{{ step.ToolErrorCode }}</pre>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import type { Step } from '../../../features/chat/v2Types';
import { formatToolData } from './toolDetailShared';

const { t } = useI18n();

defineProps<{ step: Step }>();
</script>

<style lang="sass" scoped>
.tool-detail
  &__row
    margin-bottom: var(--nt-space-2)
    &--error
      .tool-detail__code
        border-color: var(--color-danger)

  &__label
    font-size: var(--nt-fs-micro)
    color: var(--color-text-secondary)
    margin-bottom: calc(var(--nt-space-1) / 2)

  &__label-inline
    font-size: var(--nt-fs-caption)
    color: var(--color-text-secondary)

  &__inline
    font-size: var(--nt-fs-caption)
    background: var(--glass-surface)
    border: 1px solid var(--glass-border)
    border-radius: var(--nt-radius-s)
    padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
    word-break: break-all

  &__code
    font-size: var(--nt-fs-caption)
    background: var(--glass-surface)
    border: 1px solid var(--glass-border)
    border-radius: 6px
    padding: var(--nt-space-1) var(--nt-space-2)
    overflow-x: auto
    max-height: 240px
    overflow-y: auto
    margin: 0
    white-space: pre-wrap
    word-break: break-word
</style>
