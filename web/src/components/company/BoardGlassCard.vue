<template>
  <component
    :is="as"
    class="kb-glass"
    :class="[
      tone ? `kb-tone--${tone}` : '',
      { 'kb-glass--focused': focused, 'kb-glass--interactive': interactive },
    ]"
  >
    <header v-if="title || $slots.header || $slots.actions" class="kb-glass__head">
      <div class="kb-glass__title-wrap">
        <span v-if="icon" class="kb-medallion" aria-hidden="true">
          <BoardIcon :name="icon" :size="15" />
        </span>
        <h2 v-if="title" :id="headingId" class="kb-glass__title">{{ title }}</h2>
        <slot name="header" />
        <AppHintTip v-if="hint" :text="hint" />
      </div>
      <div v-if="$slots.actions" class="kb-glass__actions">
        <slot name="actions" />
      </div>
    </header>
    <slot />
  </component>
</template>

<script setup lang="ts">
import AppHintTip from '../common/AppHintTip.vue';
import BoardIcon from './BoardIcon.vue';

withDefaults(
  defineProps<{
    as?: 'section' | 'article' | 'div' | 'aside';
    title?: string;
    headingId?: string;
    icon?: string;
    hint?: string;
    tone?: 'accent' | 'run' | 'warn' | 'success' | 'danger' | 'ai';
    focused?: boolean;
    interactive?: boolean;
  }>(),
  {
    as: 'section',
    title: '',
    headingId: undefined,
    icon: '',
    hint: '',
    tone: undefined,
    focused: false,
    interactive: false,
  },
);
</script>
