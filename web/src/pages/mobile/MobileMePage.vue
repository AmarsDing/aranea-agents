<template>
  <q-page class="mobile-me-page column no-wrap">
    <q-scroll-area class="col">
      <div class="mobile-me__content">
        <section class="mobile-me__card mobile-me__profile" :aria-label="t('mobile.me.accountTitle')">
      <q-avatar size="40px" class="app-header-avatar mobile-me__avatar" font-size="16px">
        {{ auth.avatarLetter }}
      </q-avatar>
      <div class="mobile-me__identity">
        <h1 class="mobile-me__name">{{ auth.displayLabel }}</h1>
        <p class="mobile-me__sub">{{ t('mobile.me.accountSubtitle') }}</p>
      </div>
    </section>

    <section class="mobile-me__card" :aria-label="t('shell.nav.prefs')">
      <h2 class="mobile-me__section-title">{{ t('shell.nav.prefs') }}</h2>

      <div class="mobile-me__row">
        <div class="mobile-me__row-text">
          <span class="mobile-me__row-label">{{ t('shell.prefs.proShort') }}</span>
          <span class="mobile-me__row-hint">{{ t('mobile.me.proHint') }}</span>
        </div>
        <q-toggle
          :model-value="proMode"
          :aria-label="t('shell.prefs.proShort')"
          @update:model-value="toggleProMode"
        />
      </div>

      <div class="mobile-me__group">
        <span class="mobile-me__row-label">{{ t('mobile.me.themeTitle') }}</span>
        <div class="mobile-me__seg">
          <button
            v-for="mode in themeModes"
            :key="mode.value"
            type="button"
            class="mobile-me__seg-btn"
            :class="{ 'mobile-me__seg-btn--active': themeMode === mode.value }"
            :aria-pressed="themeMode === mode.value"
            @click="setTheme(mode.value)"
          >
            <q-icon :name="mode.icon" size="16px" aria-hidden="true" />
            <span>{{ t(mode.labelKey) }}</span>
          </button>
        </div>
      </div>

      <div class="mobile-me__group">
        <span class="mobile-me__row-label">{{ t('mobile.me.languageTitle') }}</span>
        <div class="mobile-me__seg">
          <button
            v-for="opt in localeOptions"
            :key="opt.value"
            type="button"
            class="mobile-me__seg-btn"
            :class="{ 'mobile-me__seg-btn--active': locale === opt.value }"
            :aria-pressed="locale === opt.value"
            @click="setLocale(opt.value)"
          >
            <span>{{ opt.label }}</span>
          </button>
        </div>
      </div>
    </section>

    <section class="mobile-me__card mobile-me__actions" :aria-label="t('mobile.me.actionsTitle')">
      <q-btn
        outline
        no-caps
        icon="space_dashboard"
        class="mobile-me__action-btn"
        :label="t('mobile.me.openWorkbench')"
        @click="openWorkbench"
      />
      <q-btn
        outline
        no-caps
        icon="dns"
        class="mobile-me__action-btn"
        :label="t('mobile.me.serverSetup')"
        @click="openServerSetup"
      />
      <q-btn
        unelevated
        no-caps
        color="negative"
        icon="logout"
        class="mobile-me__action-btn"
        :label="t('auth.logout')"
        @click="onLogout"
      />
        </section>
      </div>
    </q-scroll-area>
  </q-page>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { useTheme } from '../../composables/useTheme';
import { useProMode } from '../../features/prefs/proMode';
import { setQuasarLangFor } from '../../i18n/quasar-lang';
import { useAuthStore } from '../../stores/auth';

const { t, locale } = useI18n();
const router = useRouter();
const auth = useAuthStore();
const { themeMode, setTheme } = useTheme();
const { pro: proMode, toggle: toggleProMode } = useProMode();

const themeModes = [
  { value: 'auto', icon: 'brightness_auto', labelKey: 'common.autoMode' },
  { value: 'light', icon: 'light_mode', labelKey: 'common.lightMode' },
  { value: 'dark', icon: 'dark_mode', labelKey: 'common.darkMode' },
] as const;

const localeOptions = computed(() => [
  { value: 'zh-CN' as const, label: t('common.localeZhCN') },
  { value: 'en-US' as const, label: t('common.localeEnUS') },
]);

function setLocale(next: 'zh-CN' | 'en-US') {
  locale.value = next;
  setQuasarLangFor(next);
  try {
    localStorage.setItem('locale', next);
  } catch {
    // Ignore storage error in private mode
  }
}

function openWorkbench() {
  void router.push('/workbench');
}

function openServerSetup() {
  void router.push('/mobile/server-setup');
}

async function onLogout() {
  await auth.logout();
  await router.push('/login');
}
</script>

<style scoped>
.mobile-me-page {
  min-height: 0;
  background: var(--nt-bg-0);
  color: var(--nt-text-1);
}

.mobile-me__content {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-4);
  padding: var(--nt-space-4);
}

.mobile-me__card {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
}

.mobile-me__profile {
  flex-direction: row;
  align-items: center;
  gap: var(--nt-space-3);
}

.mobile-me__avatar {
  flex: none;
}

.mobile-me__identity {
  min-width: 0;
  flex: 1;
}

.mobile-me__name {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  color: var(--nt-text-0);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mobile-me__sub {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.mobile-me__section-title {
  margin: 0;
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  color: var(--nt-text-2);
}

.mobile-me__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  min-height: 44px;
}

.mobile-me__row-text {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.mobile-me__row-label {
  font-size: var(--nt-fs-body);
  font-weight: 500;
  color: var(--nt-text-0);
}

.mobile-me__row-hint {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.mobile-me__group {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-0);
}

.mobile-me__seg {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(84px, 1fr));
  gap: var(--nt-space-2);
}

.mobile-me__seg-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--nt-space-1);
  min-height: 44px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-2);
  font: inherit;
  font-size: var(--nt-fs-caption);
  cursor: pointer;
}

.mobile-me__seg-btn--active {
  background: var(--nt-accent-soft);
  border-color: var(--nt-accent-border);
  color: var(--nt-text-0);
  font-weight: 600;
}

.mobile-me__seg-btn:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.mobile-me__actions {
  gap: var(--nt-space-2);
}

.mobile-me__action-btn {
  width: 100%;
  min-height: 44px;
}
</style>
