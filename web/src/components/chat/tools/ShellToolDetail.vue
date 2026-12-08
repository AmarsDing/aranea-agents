<template>
  <div class="tool-detail">
    <div v-if="command" class="tool-detail__row">
      <div class="tool-detail__label">{{ t('chat.toolDetail.command') }}</div>
      <pre class="tool-detail__code">{{ command }}</pre>
    </div>
    <div v-if="cwd" class="tool-detail__row">
      <div class="tool-detail__label">{{ t('chat.toolDetail.workingDirectory') }}</div>
      <code class="tool-detail__inline">{{ cwd }}</code>
    </div>
    <div v-if="stdout" class="tool-detail__row">
      <div class="tool-detail__label">stdout</div>
      <pre class="tool-detail__code">{{ stdout }}</pre>
    </div>
    <div v-if="stderr" class="tool-detail__row tool-detail__row--error">
      <div class="tool-detail__label">stderr</div>
      <pre class="tool-detail__code">{{ stderr }}</pre>
    </div>
    <div v-if="exitCode != null" class="tool-detail__row">
      <span class="tool-detail__label-inline">{{ t('chat.toolDetail.exitCode') }}</span>
      <code class="tool-detail__inline" :class="{ 'tool-detail__inline--error': exitCode !== 0 }">{{ exitCode }}</code>
    </div>
    <div v-if="step.ToolErrorCode" class="tool-detail__row tool-detail__row--error">
      <div class="tool-detail__label">{{ t('chat.toolDetail.error') }}</div>
      <pre class="tool-detail__code">{{ step.ToolErrorCode }}</pre>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Step } from '../../../features/chat/v2Types';
import { asRecord, asString, asNumber } from './toolDetailShared';

const { t } = useI18n();

const props = defineProps<{ step: Step }>();

const parsedArgs = computed(() => asRecord(props.step.ToolArgs));
const parsedResult = computed(() => asRecord(props.step.ToolResult));

const command = computed(() => asString(parsedArgs.value?.command) ?? asString(parsedArgs.value?.cmd) ?? '');
const cwd = computed(() => asString(parsedArgs.value?.cwd) ?? asString(parsedArgs.value?.workdir) ?? '');
const stdout = computed(() => asString(parsedResult.value?.stdout) ?? '');
const stderr = computed(() => asString(parsedResult.value?.stderr) ?? '');
const exitCode = computed(() => asNumber(parsedResult.value?.exit_code) ?? asNumber(parsedResult.value?.code));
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
    &--error
      color: var(--color-danger)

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
