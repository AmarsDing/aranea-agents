<template>
  <q-dialog v-model="open" transition-show="fade" transition-hide="fade" class="app-shortcuts-dialog">
    <q-card class="app-shortcuts__card" role="dialog" aria-modal="true" :aria-label="t('shell.shortcuts.title')">
      <header class="app-shortcuts__head">
        <div class="app-shortcuts__title-wrap">
          <span class="app-shortcuts__icon" aria-hidden="true">
            <q-icon name="keyboard" size="20px" />
          </span>
          <div>
            <h2 class="app-shortcuts__title">{{ t('shell.shortcuts.title') }}</h2>
            <p class="app-shortcuts__subtitle">{{ t('shell.shortcuts.subtitle') }}</p>
          </div>
        </div>
        <q-btn
          flat
          dense
          round
          icon="close"
          :aria-label="t('shell.common.close')"
          @click="open = false"
        />
      </header>

      <div class="app-shortcuts__grid">
        <section v-for="group in groups" :key="group.key" class="app-shortcuts__group">
          <h3 class="app-shortcuts__group-title">{{ t(group.titleKey) }}</h3>
          <dl class="app-shortcuts__list">
            <div v-for="item in group.items" :key="item.labelKey" class="app-shortcuts__row">
              <dt class="app-shortcuts__label">{{ t(item.labelKey) }}</dt>
              <dd class="app-shortcuts__keys">
                <kbd v-for="k in item.keys" :key="k" class="app-shortcuts__kbd">{{ k }}</kbd>
              </dd>
            </div>
          </dl>
        </section>
      </div>

      <footer class="app-shortcuts__foot">
        <span>{{ t('shell.shortcuts.footerHint') }}</span>
      </footer>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';

const props = defineProps<{ modelValue: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>();

const { t } = useI18n();

const open = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
});

interface ShortcutItem {
  labelKey: string;
  keys: string[];
}

interface ShortcutGroup {
  key: string;
  titleKey: string;
  items: ShortcutItem[];
}

const groups: ShortcutGroup[] = [
  {
    key: 'global',
    titleKey: 'shell.shortcuts.groups.global',
    items: [
      { labelKey: 'shell.shortcuts.items.commandPalette', keys: ['Ctrl', 'K'] },
      { labelKey: 'shell.shortcuts.items.switchTab', keys: ['Alt', '1–9'] },
      { labelKey: 'shell.shortcuts.items.openHelp', keys: ['?'] },
      { labelKey: 'shell.shortcuts.items.closeOverlay', keys: ['Esc'] },
    ],
  },
  {
    key: 'workbench',
    titleKey: 'shell.shortcuts.groups.workbench',
    items: [
      { labelKey: 'shell.shortcuts.items.inboxMove', keys: ['↑', '↓'] },
      { labelKey: 'shell.shortcuts.items.inboxAct', keys: ['Enter'] },
      { labelKey: 'shell.shortcuts.items.inboxReject', keys: ['R'] },
      { labelKey: 'shell.shortcuts.items.inboxOpen', keys: ['O'] },
    ],
  },
  {
    key: 'mail',
    titleKey: 'shell.shortcuts.groups.mail',
    items: [
      { labelKey: 'shell.shortcuts.items.mailMove', keys: ['J', 'K'] },
      { labelKey: 'shell.shortcuts.items.mailReply', keys: ['R'] },
      { labelKey: 'shell.shortcuts.items.mailArchive', keys: ['E'] },
      { labelKey: 'shell.shortcuts.items.mailSearch', keys: ['/'] },
    ],
  },
  {
    key: 'schedule',
    titleKey: 'shell.shortcuts.groups.schedule',
    items: [
      { labelKey: 'shell.shortcuts.items.scheduleToday', keys: ['T'] },
      { labelKey: 'shell.shortcuts.items.scheduleNav', keys: ['PageUp', 'PageDown'] },
      { labelKey: 'shell.shortcuts.items.scheduleNew', keys: ['N'] },
    ],
  },
  {
    key: 'library',
    titleKey: 'shell.shortcuts.groups.library',
    items: [
      { labelKey: 'shell.shortcuts.items.librarySearch', keys: ['/'] },
      { labelKey: 'shell.shortcuts.items.libraryOpen', keys: ['Enter'] },
      { labelKey: 'shell.shortcuts.items.libraryClose', keys: ['Esc'] },
    ],
  },
  {
    key: 'canvas',
    titleKey: 'shell.shortcuts.groups.canvas',
    items: [
      { labelKey: 'shell.shortcuts.items.canvasUndo', keys: ['Ctrl', 'Z'] },
      { labelKey: 'shell.shortcuts.items.canvasRedo', keys: ['Ctrl', 'Shift', 'Z'] },
      { labelKey: 'shell.shortcuts.items.canvasDelete', keys: ['Del'] },
      { labelKey: 'shell.shortcuts.items.fleetJump', keys: ['Ctrl', 'J'] },
    ],
  },
];
</script>

<style scoped>
.app-shortcuts__card {
  width: min(760px, calc(100vw - 32px));
  max-width: 100%;
  max-height: 84vh;
  display: flex;
  flex-direction: column;
  padding: var(--nt-space-4);
  gap: var(--nt-space-4);
  background: var(--nt-glass-bg);
  border: 1px solid var(--nt-glass-border);
  border-radius: var(--nt-radius-l);
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth);
  backdrop-filter: var(--nt-glass-filter);
  color: var(--nt-text-1);
}

.app-shortcuts__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--nt-space-3);
  padding-bottom: var(--nt-space-3);
  border-bottom: 1px solid var(--nt-border-1);
}

.app-shortcuts__title-wrap {
  display: flex;
  align-items: flex-start;
  gap: var(--nt-space-3);
  min-width: 0;
}

.app-shortcuts__icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-accent-soft);
  border: 1px solid var(--nt-accent-border);
  color: var(--nt-accent);
}

.app-shortcuts__title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.3;
  color: var(--nt-text-0);
}

.app-shortcuts__subtitle {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.app-shortcuts__grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--nt-space-3);
  overflow-y: auto;
}

.app-shortcuts__group {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.app-shortcuts__group-title {
  margin: 0;
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  letter-spacing: 0.04em;
  color: var(--nt-accent);
}

.app-shortcuts__list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  margin: 0;
}

.app-shortcuts__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.app-shortcuts__label {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-1);
}

.app-shortcuts__keys {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: var(--nt-space-1);
  margin: 0;
}

.app-shortcuts__kbd {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 24px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-s);
  background: var(--nt-data-inset);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-0);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  font-variant-numeric: tabular-nums;
}

.app-shortcuts__foot {
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-1);
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-3);
}

@media (width <= 640px) {
  .app-shortcuts__grid {
    grid-template-columns: 1fr;
  }
}
</style>
