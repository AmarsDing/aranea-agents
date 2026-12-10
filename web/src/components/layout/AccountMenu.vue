<template>
  <div class="app-acct" role="region" :aria-label="t('uiSystem.accountMenu')">
    <!-- 身份头：头像徽章 + 账号名 + 邮箱/状态 + 可选角色标签 -->
    <header class="app-acct__head">
      <div class="app-acct__avatar" aria-hidden="true">{{ avatarLetter }}</div>
      <div class="app-acct__identity">
        <div class="app-acct__name">{{ displayLabel }}</div>
        <div class="app-acct__sub">{{ resolvedSubtitle }}</div>
      </div>
      <span v-if="roleBadge" class="app-acct__role">{{ roleBadge }}</span>
    </header>

    <!-- 快捷入口 -->
    <div class="app-acct__group">
      <button v-close-popup type="button" class="app-acct__action" @click="$emit('open-palette')">
        <q-icon name="search" size="18px" class="app-acct__icon" aria-hidden="true" />
        <span class="app-acct__action-label">{{ t('shell.command.open') }}</span>
        <kbd class="app-acct__kbd">{{ t('shell.command.hint') }}</kbd>
      </button>
      <button v-close-popup type="button" class="app-acct__action" @click="$emit('open-pairing')">
        <q-icon name="qr_code_2" size="18px" class="app-acct__icon" aria-hidden="true" />
        <span class="app-acct__action-label">{{ t('mobile.pairingMenuItem') }}</span>
        <q-icon name="chevron_right" size="16px" class="app-acct__chevron" aria-hidden="true" />
      </button>
      <button v-close-popup type="button" class="app-acct__action" @click="$emit('open-shortcuts')">
        <q-icon name="keyboard" size="18px" class="app-acct__icon" aria-hidden="true" />
        <span class="app-acct__action-label">{{ t('shell.shortcuts.title') }}</span>
        <kbd class="app-acct__kbd">?</kbd>
      </button>
    </div>

    <!-- 外观主题（三段切换）+ 界面语言（行内双段切换） -->
    <div class="app-acct__group app-acct__group--controls">
      <div class="app-acct__control-block">
        <span class="app-acct__section-label">{{ t('mobile.me.themeTitle') }}</span>
        <div class="app-acct__seg" role="radiogroup" :aria-label="t('mobile.me.themeTitle')">
          <button
            v-for="mode in themeModes"
            :key="mode.value"
            type="button"
            role="radio"
            class="app-acct__seg-btn"
            :class="{ 'app-acct__seg-btn--active': themeMode === mode.value }"
            :aria-checked="themeMode === mode.value"
            @click="$emit('set-theme', mode.value)"
          >
            <q-icon :name="mode.icon" size="14px" aria-hidden="true" />
            <span>{{ t(mode.labelKey) }}</span>
          </button>
        </div>
      </div>

      <div class="app-acct__inline-control">
        <span class="app-acct__inline-label">
          <q-icon name="translate" size="16px" class="app-acct__icon" aria-hidden="true" />
          <span>{{ t('mobile.me.languageTitle') }}</span>
        </span>
        <div class="app-acct__seg app-acct__seg--lang" role="radiogroup" :aria-label="t('mobile.me.languageTitle')">
          <button
            v-for="option in localeOptions"
            :key="option.value"
            type="button"
            role="radio"
            class="app-acct__seg-btn app-acct__seg-btn--compact"
            :class="{ 'app-acct__seg-btn--active': locale === option.value }"
            :aria-checked="locale === option.value"
            @click="$emit('set-locale', option.value)"
          >
            <span>{{ option.label }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- 显示偏好开关 -->
    <div class="app-acct__group app-acct__group--prefs">
      <div class="app-acct__section-label app-acct__section-label--inset">{{ t('shell.prefs.title') }}</div>
      <div
        v-for="pref in prefItems"
        :key="pref.key"
        class="app-acct__toggle-row"
        :class="{ 'app-acct__toggle-row--on': pref.on }"
        @click="pref.toggle()"
      >
        <q-icon :name="pref.icon" size="18px" class="app-acct__icon" aria-hidden="true" />
        <span class="app-acct__toggle-label-wrap">
          <span class="app-acct__toggle-label">{{ t(pref.labelKey) }}</span>
          <button v-if="pref.tipKey" type="button" class="app-hint-btn" :aria-label="t(pref.tipKey)" @click.stop>
            <q-icon name="error_outline" size="14px" aria-hidden="true" />
            <q-tooltip max-width="240px">{{ t(pref.tipKey) }}</q-tooltip>
          </button>
        </span>
        <button
          type="button"
          role="switch"
          class="app-acct__switch"
          :class="{ 'app-acct__switch--on': pref.on }"
          :aria-checked="pref.on"
          :aria-label="t(pref.labelKey)"
          @click.stop="pref.toggle()"
        >
          <span class="app-acct__switch-thumb" aria-hidden="true" />
        </button>
      </div>
    </div>

    <!-- 底部退出登录 -->
    <footer class="app-acct__foot">
      <button v-close-popup type="button" class="app-acct__action app-acct__action--danger" @click="$emit('logout')">
        <q-icon name="logout" size="18px" class="app-acct__icon" aria-hidden="true" />
        <span class="app-acct__action-label">{{ t('auth.logout') }}</span>
      </button>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ThemeMode } from '../../composables/useTheme';

type LocaleCode = 'zh-CN' | 'en-US';

const props = defineProps<{
  displayLabel: string;
  avatarLetter: string;
  subtitle?: string;
  roleBadge?: string;
  themeMode: ThemeMode;
  locale: string;
  localeOptions: ReadonlyArray<{ label: string; value: LocaleCode }>;
  proMode: boolean;
  compactDensity: boolean;
  colorvisionSafe: boolean;
  reducedMotion: boolean;
  ecoVisual: boolean;
}>();

const emit = defineEmits<{
  'open-palette': [];
  'open-pairing': [];
  'open-shortcuts': [];
  'set-theme': [mode: ThemeMode];
  'set-locale': [locale: LocaleCode];
  'toggle-pro': [];
  'toggle-density': [];
  'toggle-colorvision': [];
  'toggle-motion': [];
  'toggle-eco': [];
  logout: [];
}>();

const { t } = useI18n();

const resolvedSubtitle = computed(() => props.subtitle?.trim() || t('mobile.me.accountSubtitle'));

const themeModes: ReadonlyArray<{ value: ThemeMode; icon: string; labelKey: string }> = [
  { value: 'auto', icon: 'brightness_auto', labelKey: 'common.autoMode' },
  { value: 'light', icon: 'light_mode', labelKey: 'common.lightMode' },
  { value: 'dark', icon: 'dark_mode', labelKey: 'common.darkMode' },
];

const prefItems = computed(() => [
  {
    key: 'pro',
    icon: 'engineering',
    labelKey: 'shell.prefs.pro',
    tipKey: 'shell.prefs.proTip',
    on: props.proMode,
    toggle: () => emit('toggle-pro'),
  },
  {
    key: 'density',
    icon: 'compress',
    labelKey: 'shell.prefs.density',
    tipKey: '',
    on: props.compactDensity,
    toggle: () => emit('toggle-density'),
  },
  {
    key: 'colorvision',
    icon: 'visibility',
    labelKey: 'shell.prefs.colorvision',
    tipKey: '',
    on: props.colorvisionSafe,
    toggle: () => emit('toggle-colorvision'),
  },
  {
    key: 'motion',
    icon: 'animation',
    labelKey: 'shell.prefs.motion',
    tipKey: '',
    on: props.reducedMotion,
    toggle: () => emit('toggle-motion'),
  },
  {
    key: 'eco',
    icon: 'eco',
    labelKey: 'shell.prefs.eco',
    tipKey: '',
    on: props.ecoVisual,
    toggle: () => emit('toggle-eco'),
  },
]);
</script>
