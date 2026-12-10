<template>
  <component
    :is="as"
    class="ui-glass"
    :class="[
      tone ? `ui-tone--${tone}` : '',
      { 'ui-glass--focused': focused, 'ui-glass--interactive': interactive },
    ]"
  >
    <header v-if="title || $slots.header || $slots.actions" class="ui-panel-head">
      <div class="ui-panel-head__main">
        <span v-if="icon" class="ui-medallion" aria-hidden="true">
          <AppIcon :name="icon" :size="15" />
        </span>
        <h2 v-if="title" :id="headingId" class="ui-panel-title">{{ title }}</h2>
        <slot name="header" />
        <AppHintTip v-if="hint" :text="hint" />
      </div>
      <div v-if="$slots.actions" class="ui-panel-head__actions">
        <slot name="actions" />
      </div>
    </header>
    <slot />
  </component>
</template>

<script setup lang="ts">
import AppHintTip from './AppHintTip.vue';
import AppIcon from './AppIcon.vue';

export type UiTone = 'accent' | 'data' | 'run' | 'warn' | 'success' | 'ok' | 'danger' | 'ai' | 'info' | 'neutral';

withDefaults(
  defineProps<{
    as?: 'section' | 'article' | 'div' | 'aside';
    title?: string;
    headingId?: string;
    icon?: string;
    hint?: string;
    tone?: UiTone;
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
