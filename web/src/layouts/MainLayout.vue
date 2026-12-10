<template>
  <q-layout view="lHh LpR fFf" class="app-layout-root">
    <a href="#app-main-content" class="app-skip-link">{{ t('uiSystem.skipContent') }}</a>
    <!-- 顶栏只占一行：模块代号 · 模块名 › 页面，右边是日期和指令入口。工作台、看板的页签是它的第二行 -->
    <q-header :elevated="false" :class="isDark ? 'dark-header' : 'cream-header'">
      <q-toolbar class="app-topbar">
        <q-btn
          v-if="$q.screen.lt.md"
          flat
          dense
          round
          icon="menu"
          :aria-label="t('uiSystem.mainMenu')"
          :aria-expanded="drawerOpen"
          aria-controls="app-navigation"
          @click="drawerOpen = !drawerOpen"
        />
        <q-btn
          v-if="activeModule === 'harness' && !onShellPage && $q.screen.gt.sm"
          flat
          dense
          round
          :icon="drawerMini ? 'chevron_right' : 'chevron_left'"
          :aria-label="t('common.expandSidebar')"
          :aria-expanded="!drawerMini"
          @click="drawerMini = !drawerMini"
        />
        <div class="app-topbar__crumb">
          <span v-if="route.name === 'ceo-company'" class="kb-shell-brand">
            <img src="/assets/board-command-core.png" alt="" width="24" height="24" />Aranea
            <span aria-hidden="true">/</span>
          </span>
          <span v-if="crumb.code" class="app-topbar__code" aria-hidden="true">{{ crumb.code }}</span>
          <span>{{ crumb.module }}</span>
          <template v-if="crumb.page">
            <span aria-hidden="true">›</span>
            <strong>{{ crumb.page }}</strong>
          </template>
        </div>
        <q-space />
        <span class="app-topbar__date">{{ todayLabel }}</span>
        <div class="app-topbar__quick" role="group" :aria-label="t('shell.prefs.title')">
          <button
            type="button"
            class="app-topbar__pill"
            :class="{ 'app-topbar__pill--on': proMode }"
            :aria-pressed="proMode"
            :aria-label="t('shell.prefs.pro')"
            @click="toggleProMode"
          >
            <q-icon name="engineering" size="16px" aria-hidden="true" />
            <span>{{ proMode ? t('shell.prefs.modePro') : t('shell.prefs.modeStd') }}</span>
            <q-tooltip>{{ t('shell.prefs.pro') }} · {{ t('shell.prefs.proTip') }}</q-tooltip>
          </button>
          <button
            type="button"
            class="app-topbar__icon-btn"
            :aria-label="isDark ? t('shell.prefs.switchToLight') : t('shell.prefs.switchToDark')"
            @click="toggleDarkLight"
          >
            <q-icon :name="isDark ? 'light_mode' : 'dark_mode'" size="18px" aria-hidden="true" />
            <q-tooltip>{{ isDark ? t('shell.prefs.switchToLight') : t('shell.prefs.switchToDark') }}</q-tooltip>
          </button>
          <button
            type="button"
            class="app-topbar__icon-btn"
            :class="{ 'app-topbar__icon-btn--on': a11yPrefs.visualQuality === 'eco' }"
            :aria-pressed="a11yPrefs.visualQuality === 'eco'"
            :aria-label="t('shell.prefs.eco')"
            @click="toggleVisualQuality"
          >
            <q-icon name="eco" size="18px" aria-hidden="true" />
            <q-tooltip>{{ t('shell.prefs.eco') }}</q-tooltip>
          </button>
        </div>
        <button type="button" class="app-topbar__cmd" :aria-label="t('shell.command.open')" @click="openPalette()">
          <q-icon name="search" size="16px" aria-hidden="true" />
          <span>{{ t('shell.command.placeholder') }}</span>
          <kbd>{{ t('shell.command.hint') }}</kbd>
        </button>
      </q-toolbar>
      <AppDomainTabs :trail="domainTrail" :harness-domains="harnessDomains" />
    </q-header>

    <q-drawer v-model="drawerOpen" show-if-above :width="showDrail ? 292 : 68" :breakpoint="1023" class="app-sidebar">
      <div class="app-shellnav">
        <!-- 模块栏：上面三个模块，下面是通知、应用、设置、我 -->
        <nav id="app-navigation" class="app-rail" :aria-label="t('uiSystem.mainMenu')">
          <router-link to="/" class="app-rail__brand" :aria-label="t('common.appTitle')">AR</router-link>
          <template v-for="mod in visibleModules" :key="mod.key">
            <button
              type="button"
              class="app-rail__btn"
              :class="{ 'app-rail__btn--active': !onShellPage && activeModule === mod.key }"
              :aria-current="!onShellPage && activeModule === mod.key ? 'true' : undefined"
              @click="onModuleClick(mod.key)"
            >
              <span class="app-rail__icon">
                <q-icon :name="mod.icon" size="20px" aria-hidden="true" />
                <span
                  v-if="mod.key === 'workbench' && inboxBadge > 0"
                  class="app-sidebar-badge app-sidebar-badge--corner"
                  :aria-label="t('today.inbox.title') + ' ' + inboxBadge"
                  >{{ inboxBadge > 99 ? '99+' : inboxBadge }}</span
                >
              </span>
              <span>{{ t(`shell.nav.module.${mod.key}`) }}</span>
            </button>
            <template v-if="mod.key === 'board' && route.name === 'ceo-company'">
              <router-link
                v-for="entry in boardLinks"
                :key="entry.to"
                :to="entry.to"
                class="app-rail__btn kb-shell-link"
              >
                <q-icon :name="entry.icon" size="20px" /><span>{{ t(entry.label) }}</span>
              </router-link>
            </template>
          </template>
          <div class="app-rail__spacer" />
          <InboundNotificationBell
            :items="inboundStore.items"
            :unread-count="inboundStore.unreadCount"
            :office-items="officeNotifyItems"
            :office-loading="officeNotifyLoading"
            @open-session="onOpenInboundSession"
            @mark-read="inboundStore.markRead($event)"
            @mark-all-read="inboundStore.markAllRead()"
            @mark-office-read="onOfficeNotifyDismiss($event)"
            @mark-all-office-read="onOfficeNotifyMarkAll()"
            @refresh-office="officeNotifyRefresh(true)"
          />
          <QuickMailMenu
            v-if="canViewQuickMail"
            :items="quickMail.items.value"
            :accounts="quickMail.accounts.value"
            :unhealthy-accounts="quickMail.unhealthyAccounts.value"
            :active-tab="quickMail.activeTab.value"
            :inbox-unread="quickMail.inboxUnread.value"
            :action-needed="quickMail.actionNeeded.value"
            :flagged-count="quickMail.flaggedCount.value"
            :badge-tone="quickMail.badgeTone.value"
            :loading="quickMail.loading.value"
            :syncing="quickMail.syncing.value"
            :has-accounts="quickMail.hasAccounts.value"
            :loaded-accounts="quickMail.loadedAccounts.value"
            @open="quickMail.refreshPanel(true)"
            @sync="onQuickMailSync"
            @select-tab="quickMail.setTab($event)"
            @mark-read="onQuickMailAction(() => quickMail.markRead($event))"
            @toggle-flag="onQuickMailAction(() => quickMail.toggleFlag($event))"
            @archive="onQuickMailAction(() => quickMail.archive($event))"
            @trash="onQuickMailAction(() => quickMail.trash($event))"
            @mark-all-read="onQuickMailAction(() => quickMail.markAllUnreadRead())"
          />
          <button
            v-for="item in shellPages"
            :key="item.to"
            type="button"
            class="app-rail__btn"
            :class="{ 'app-rail__btn--active': activePrimaryPath === item.to }"
            :aria-current="activePrimaryPath === item.to ? 'page' : undefined"
            @click="navigateTo(item.to)"
          >
            <q-icon :name="item.icon" size="20px" aria-hidden="true" />
            <span>{{ t(item.tabLabelKey) }}</span>
          </button>
          <q-btn round flat dense :aria-label="t('uiSystem.accountMenu')">
            <q-avatar size="32px" class="app-header-avatar" font-size="14px">
              {{ auth.avatarLetter }}
            </q-avatar>
            <q-menu anchor="top right" self="bottom left" :offset="[8, 0]" class="app-account-menu">
              <AccountMenu
                :display-label="auth.displayLabel"
                :avatar-letter="auth.avatarLetter"
                :subtitle="accountSubtitle"
                :role-badge="accountRoleBadge"
                :theme-mode="themeMode"
                :locale="String(locale)"
                :locale-options="localeOptions"
                :pro-mode="proMode"
                :compact-density="a11yPrefs.density === 'compact'"
                :colorvision-safe="a11yPrefs.colorvision === 'safe'"
                :reduced-motion="a11yPrefs.motion === 'reduced'"
                :eco-visual="a11yPrefs.visualQuality === 'eco'"
                @open-pairing="pairingOpen = true"
                @open-shortcuts="shortcutsOpen = true"
                @set-theme="setTheme"
                @set-locale="locale = $event"
                @toggle-pro="toggleProMode"
                @toggle-density="toggleDensity"
                @toggle-colorvision="toggleColorvision"
                @toggle-motion="toggleMotion"
                @toggle-eco="toggleVisualQuality"
                @logout="onLogout"
              />
            </q-menu>
          </q-btn>
        </nav>

        <!-- AI 底座（Harness）的二级侧栏：领域 → 页面。手风琴，同时只展开一个领域；底部提供专业模式一键切换 -->
        <nav v-if="showDrail" class="app-drail" :aria-label="t('shell.nav.module.harness')">
          <p class="app-drail__head">{{ t('shell.nav.module.harness') }} · {{ t('shell.nav.domains') }}</p>
          <div class="app-sidebar-nav app-sidebar-domains app-drail__list">
            <div
              v-for="domain in harnessDomains"
              :key="domain.key"
              class="app-sidebar-domain"
              :class="{ 'app-sidebar-domain--active': activeDomainKey === domain.key }"
            >
              <button
                type="button"
                class="app-sidebar-domain__head"
                :aria-expanded="domain.primaries.length > 1 ? openDomain === domain.key : undefined"
                :aria-current="activeDomainKey === domain.key ? 'true' : undefined"
                @click="onDomainClick(domain)"
              >
                <span class="app-sidebar-domain__icon">
                  <q-icon :name="domain.icon" size="18px" aria-hidden="true" />
                </span>
                <span class="app-sidebar-domain__label">{{ t(domain.labelKey) }}</span>
                <span v-if="domain.primaries.length > 1" class="app-sidebar-domain__count">{{
                  domain.primaries.length
                }}</span>
              </button>
              <div
                v-if="domain.primaries.length > 1"
                v-show="openDomain === domain.key"
                class="app-sidebar-domain__items"
              >
                <q-item
                  v-for="(item, idx) in domain.primaries"
                  :key="item.to"
                  clickable
                  dense
                  class="app-sidebar-nav-item"
                  :title="domain.key === activeDomainKey && idx < 9 ? `Alt+${idx + 1}` : undefined"
                  :aria-keyshortcuts="domain.key === activeDomainKey && idx < 9 ? `Alt+${idx + 1}` : undefined"
                  :active="activePrimaryPath === item.to"
                  active-class="app-sidebar-item--active"
                  @click="navigateTo(item.to)"
                >
                  <q-item-section>{{ t(item.tabLabelKey) }}</q-item-section>
                </q-item>
              </div>
            </div>
          </div>
          <div class="app-drail__foot">
            <button
              type="button"
              class="app-drail__pro"
              :class="{ 'app-drail__pro--on': proMode }"
              :aria-pressed="proMode"
              :title="t('shell.prefs.proTip')"
              @click="toggleProMode"
            >
              <q-icon name="engineering" size="18px" aria-hidden="true" />
              <span class="app-drail__pro-label">{{ t('shell.prefs.proShort') }}</span>
              <span class="app-drail__pro-state">{{ proMode ? t('shell.prefs.proOn') : t('shell.prefs.proOff') }}</span>
            </button>
          </div>
        </nav>
      </div>
    </q-drawer>

    <q-page-container
      id="app-main-content"
      class="app-page-container"
      :data-layout="pageLayout"
      :data-visual="pageVisual"
      tabindex="-1"
    >
      <div v-if="!domainTrail && showBreadcrumbs" class="app-breadcrumb-bar">
        <AppBreadcrumbs />
      </div>
      <router-view />
    </q-page-container>

    <GlobalCommandPalette
      v-model="paletteOpen"
      :seed="paletteSeed"
      :is-path-visible="nav.isPathVisible"
      :pro-mode="proMode"
    />
    <AppShortcutHelpDialog v-model="shortcutsOpen" />
    <!-- 指令窗只管记任务 / 派给 AI；跳转与搜索走顶栏 Ctrl K 指令面板 -->
    <AppCommandDock v-if="showDock" :style="{ '--app-dock-offset': `${dockOffset}px` }" />
    <!-- 全站唯一的交办面板：指令条、任务页、看板节点打开的都是它 -->
    <AssignDialog />
    <!-- 全站唯一命令式确认框宿主：各页统一走 useAppConfirm 的 confirm()。 -->
    <AppConfirmHost />
    <!-- 全站唯一命令式输入框宿主：表单 prompt / 单选选择器统一走 useAppPrompt 的 prompt()。 -->
    <AppPromptHost />
    <PairingQrDialog v-model="pairingOpen" />
    <!-- 全局产物预览弹窗：目标由 artifactStore.previewTarget 驱动，
         会话页抽屉/工具产物卡片等任意深层组件均可触发（2026-09-01）。 -->
    <ArtifactPreviewDialog
      :model-value="artifactStore.dialogPreviewTarget"
      @update:model-value="artifactStore.closeArtifactPreview()"
      @download="onArtifactDownload"
    />
  </q-layout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { setQuasarLangFor } from '../i18n/quasar-lang';
import { findNavTrail } from '../config/navView';
import {
  buildNavDomains,
  findDomainTrail,
  moduleLanding,
  NAV_MODULES,
  type NavDomain,
  type NavDomainKey,
  type NavModuleKey,
} from '../config/navDomains';
import AppDomainTabs from '../components/layout/AppDomainTabs.vue';
import AppCommandDock from '../components/layout/AppCommandDock.vue';
import AccountMenu from '../components/layout/AccountMenu.vue';
import AssignDialog from '../features/conversations/components/AssignDialog.vue';
import { useProMode } from '../features/prefs/proMode';
import { useAuthStore } from '../stores/auth';
import { useNavStore } from '../stores/nav';
import { useInboundNotificationStore } from '../stores/inboundNotifications';
import InboundNotificationBell from '../components/layout/InboundNotificationBell.vue';
import QuickMailMenu from '../components/layout/QuickMailMenu.vue';
import AppBreadcrumbs from '../components/layout/AppBreadcrumbs.vue';
import AppConfirmHost from '../components/common/AppConfirmHost.vue';
import AppPromptHost from '../components/common/AppPromptHost.vue';
import GlobalCommandPalette from '../components/layout/GlobalCommandPalette.vue';
import AppShortcutHelpDialog from '../components/layout/AppShortcutHelpDialog.vue';
import { useOfficeNotifications } from '../features/office/useOfficeNotifications';
import { useQuickMail } from '../features/office/useQuickMail';
import { useInboxBadge } from '../features/today/useInboxBadge';
import { OPEN_COMMAND_EVENT } from '../features/today/useCommandRunner';
import PairingQrDialog from '../components/mobile/PairingQrDialog.vue';
import ArtifactPreviewDialog from '../components/artifact/ArtifactPreviewDialog.vue';
import { useArtifactStore } from '../stores/artifact';
import type { ArtifactMeta } from '../features/artifact/types';
import { useGlobalInboundNotifications } from '../composables/useGlobalInboundNotifications';
import { useTheme } from '../composables/useTheme';
import { useA11yPrefs } from '../composables/useA11yPrefs';
import { useNavPreferences } from '../composables/useNavPreferences';
import { resolveUiLayout, resolveUiVisual } from '../config/uiLayout';

const { t, locale } = useI18n();
const $q = useQuasar();
const route = useRoute();
const router = useRouter();
const auth = useAuthStore();
const inboundStore = useInboundNotificationStore();
const artifactStore = useArtifactStore();
const drawerOpen = ref($q.screen.gt.sm);
// Harness 的二级侧栏收起 / 展开，按人记住
const MINI_KEY = 'nav:mini';
function readMini(): boolean {
  try {
    return localStorage.getItem(MINI_KEY) === '1';
  } catch {
    return false;
  }
}
const drawerMini = ref(readMini());
watch(drawerMini, (mini) => {
  try {
    localStorage.setItem(MINI_KEY, mini ? '1' : '0');
  } catch {
    // 存不了不影响本次会话
  }
});
const pairingOpen = ref(false);
const paletteOpen = ref(false);
const shortcutsOpen = ref(false);
// 指令面板打开时带上的一句话（从右下角指令窗发出时才有）
const paletteSeed = ref('');
function openPalette(seed = '') {
  paletteSeed.value = seed;
  paletteOpen.value = true;
}

// E 阶段 W1c：office 通知中心数据源（日程提醒/审批待办/系统通知统一并入上方铃铛；
// 邮件入口升级为下方直连 OfficeMailService 的实时快捷邮件速览）。
const {
  items: officeNotifyItems,
  loading: officeNotifyLoading,
  refresh: officeNotifyRefresh,
  dismiss: officeNotifyDismiss,
  markAll: officeNotifyMarkAll,
} = useOfficeNotifications();

async function onOfficeNotifyDismiss(id: string) {
  try {
    await officeNotifyDismiss(id);
  } catch {
    $q.notify({ type: 'negative', message: t('notifyBell.markReadFailed') });
  }
}

async function onOfficeNotifyMarkAll() {
  try {
    await officeNotifyMarkAll();
  } catch {
    $q.notify({ type: 'negative', message: t('notifyBell.markReadFailed') });
  }
}

/** 产物预览弹窗的下载动作：统一走 artifactStore.download，失败提示。 */
async function onArtifactDownload(meta: ArtifactMeta) {
  try {
    await artifactStore.download(meta);
  } catch {
    $q.notify({ type: 'negative', message: t('artifact.page.downloadLinkFailed') });
  }
}

useGlobalInboundNotifications();

// B7: Theme management via useTheme composable (auto/dark/light modes).
const { themeMode, isDark, setTheme } = useTheme();

function toggleDarkLight() {
  setTheme(isDark.value ? 'light' : 'dark');
}

// 显示偏好：密度 / 色觉安全 / 动效 / 节能视觉，写入 <html data-*>，由 _nt-tokens.css 与 _visual-registers.sass 消费。
const { prefs: a11yPrefs, setDensity, setColorvision, setMotion, setVisualQuality } = useA11yPrefs();

function toggleDensity() {
  setDensity(a11yPrefs.density === 'compact' ? 'comfortable' : 'compact');
}

function toggleColorvision() {
  setColorvision(a11yPrefs.colorvision === 'safe' ? 'default' : 'safe');
}

function toggleMotion() {
  setMotion(a11yPrefs.motion === 'reduced' ? 'full' : 'reduced');
}

function toggleVisualQuality() {
  setVisualQuality(a11yPrefs.visualQuality === 'eco' ? 'standard' : 'eco');
}

const localeOptions = computed(() => [
  { label: t('common.localeZhCN'), value: 'zh-CN' as const },
  { label: t('common.localeEnUS'), value: 'en-US' as const },
]);

watch(locale, (v) => {
  setQuasarLangFor(String(v));
  if (v === 'zh-CN' || v === 'en-US') {
    localStorage.setItem('locale', v);
  }
});

// P1-7：侧栏按后端下发的可见菜单过滤（仅展示；后端对每个 API 硬判）。
// 下发失败时 nav.isPathVisible 放行全部——可用性优先，安全由后端兜底。
const nav = useNavStore();
const mailVisible = computed(() => nav.isPathVisible('/mail'));
const quickMail = useQuickMail({ enabled: mailVisible });
const canViewQuickMail = computed(() => mailVisible.value && !quickMail.forbidden.value);

async function onQuickMailAction(run: () => Promise<void>) {
  try {
    await run();
  } catch {
    $q.notify({ type: 'negative', message: t('quickMail.actionFailed') });
  }
}

async function onQuickMailSync() {
  try {
    const { imported } = await quickMail.syncNow();
    $q.notify({
      type: imported > 0 ? 'positive' : 'info',
      message: imported > 0 ? t('quickMail.syncDone', { n: imported }) : t('quickMail.syncNone'),
      timeout: 2200,
    });
  } catch {
    $q.notify({ type: 'negative', message: t('quickMail.actionFailed') });
  }
}
// 侧栏「工作台」角标：与工作台列表同一个服务端口径（/v1/inbox/summary）。
const { count: inboxBadge, refresh: refreshInboxBadge } = useInboxBadge();
// 换页时顺手对一次账：在工作台处理完事项后，角标不用等下一轮轮询。
watch(
  () => route.path,
  () => void refreshInboxBadge(),
);

const { pro: proMode, toggle: toggleProMode } = useProMode();
const allNavDomains = computed(() => buildNavDomains(nav.isPathVisible, { proMode: true }));
const navDomains = computed(() => buildNavDomains(nav.isPathVisible, { proMode: proMode.value }));
const domainTrail = computed(
  () => findDomainTrail(route.path, navDomains.value) ?? findDomainTrail(route.path, allNavDomains.value),
);
const activeDomainKey = computed(() => domainTrail.value?.domain.key ?? '');
const activePrimaryPath = computed(() => domainTrail.value?.primary.to ?? '');

// 当前模块跟着页面走；在壳层页面（设置、应用）或导航之外的页面时，保持上一个模块
const activeModule = ref<NavModuleKey>('workbench');
watch(
  () => domainTrail.value?.domain.module,
  (mod) => {
    if (mod && mod !== 'shell') activeModule.value = mod;
  },
  { immediate: true },
);
const visibleModules = computed(() =>
  NAV_MODULES.filter((mod) => navDomains.value.some((domain) => domain.module === mod.key)),
);
const boardLinks = computed(() =>
  [
    { to: '/projects', icon: 'folder_open', label: 'shell.nav.tab.projects' },
    { to: '/tasks', icon: 'assignment_turned_in', label: 'shell.nav.tab.tasks' },
  ].filter((link) => nav.isPathVisible(link.to)),
);
const harnessDomains = computed(() => navDomains.value.filter((domain) => domain.module === 'harness'));
// 模块栏底部的壳层入口：应用、设置
const shellPages = computed(() => navDomains.value.find((domain) => domain.module === 'shell')?.primaries ?? []);
// 二级侧栏只在 Harness 下出现；宽屏可以收起，窄屏的抽屉里始终带上
// 在应用、设置这类壳层页面上，模块不高亮，二级侧栏也不出现
const onShellPage = computed(() => domainTrail.value?.domain.module === 'shell');
const showDrail = computed(
  () => activeModule.value === 'harness' && !onShellPage.value && !($q.screen.gt.sm && drawerMini.value),
);
function onModuleClick(key: NavModuleKey) {
  activeModule.value = key;
  const to = moduleLanding(key, navDomains.value);
  if (to) void navigateTo(to);
}

// 手风琴：同时只展开一个领域；换页时跟着展开当前领域
const openDomain = ref<NavDomainKey | ''>('');
watch(
  activeDomainKey,
  (key) => {
    if (key) openDomain.value = key;
  },
  { immediate: true },
);
function onDomainClick(domain: NavDomain) {
  // 只有一个页面的领域（基座总览）直接进页面
  if (domain.primaries.length === 1) {
    void navigateTo(domain.primaries[0].to);
    return;
  }
  openDomain.value = openDomain.value === domain.key ? '' : domain.key;
}

// 顶栏左边：模块代号 · 模块名 › 页面（Harness 多带一层领域名）
const crumb = computed(() => {
  const trail = domainTrail.value;
  if (!trail) return { code: '', module: t('common.appTitle'), page: '' };
  const leaf = t((trail.child ?? trail.primary).tabLabelKey);
  const mod = NAV_MODULES.find((m) => m.key === trail.domain.module);
  if (!mod) return { code: '', module: leaf, page: '' };
  const parts = [leaf];
  if (trail.child) parts.unshift(t(trail.primary.tabLabelKey));
  if (trail.domain.module === 'harness' && trail.domain.primaries.length > 1) parts.unshift(t(trail.domain.labelKey));
  return { code: mod.code, module: t(trail.domain.moduleLabelKey), page: parts.join(' › ') };
});
const todayLabel = computed(() =>
  new Intl.DateTimeFormat(String(locale.value), { month: 'long', day: 'numeric', weekday: 'short' }).format(new Date()),
);

// 「我」菜单身份副标题与角色标签
const accountSubtitle = computed(() => {
  const email = auth.user?.email?.trim();
  if (email && email !== auth.displayLabel) return email;
  return '';
});
const accountRoleBadge = computed(() => {
  const access = auth.user?.access?.trim();
  if (!access || access.toLowerCase() === auth.displayLabel.trim().toLowerCase()) return '';
  return access;
});

// 当前路由在导航树中的位置：用于高亮、自动展开与面包屑归属。
const navTrail = computed(() => findNavTrail(route.path));
const activeNavPath = computed(() => navTrail.value?.item.to ?? '');

const showBreadcrumbs = computed(() => route.meta.breadcrumb !== false);
// 指令窗：全屏类页面（对话、实时运转等）底部有自己的输入区，不去挡它
const showDock = computed(() => pageLayout.value !== 'immersive' && pageLayout.value !== 'canvas');
// 指令入口居中在内容区（去掉左侧常驻栏后的宽度）里，而不是整个窗口里
const dockOffset = computed(() => ($q.screen.lt.md || !drawerOpen.value ? 0 : showDrail.value ? 292 : 68));
const pageLayout = computed(() => resolveUiLayout(route.meta.uiLayout));
// 视觉档位：指挥舱（deck）保留光效与网格底，其余为安静的工作区
const pageVisual = computed(() => resolveUiVisual(route.meta.uiVisual));
const { recordVisit } = useNavPreferences();

watch(
  activeNavPath,
  (path) => {
    if (path) recordVisit(path);
  },
  { immediate: true },
);

const onOpenCommand = (event: Event) => openPalette(String((event as CustomEvent<string>).detail ?? ''));
onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown);
  window.addEventListener(OPEN_COMMAND_EVENT, onOpenCommand);
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown);
  window.removeEventListener(OPEN_COMMAND_EVENT, onOpenCommand);
});

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return target.isContentEditable || Boolean(target.closest('[contenteditable="true"], .xterm'));
}

function onGlobalKeydown(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault();
    openPalette();
    return;
  }
  if (
    !event.ctrlKey &&
    !event.metaKey &&
    !event.altKey &&
    event.key === '?' &&
    !isEditableTarget(event.target) &&
    !document.querySelector('.q-dialog, .q-menu')
  ) {
    event.preventDefault();
    shortcutsOpen.value = !shortcutsOpen.value;
  }
}

watch(
  () => route.path,
  () => {
    if ($q.screen.lt.md) drawerOpen.value = false;
  },
);

watch(
  () => auth.user?.id ?? null,
  async (id) => {
    if (id !== null) await nav.ensureMenus();
  },
  { immediate: true },
);

async function navigateTo(path: string) {
  if ($q.screen.lt.md) drawerOpen.value = false;
  if (route.path === path) return;
  await router.push(path);
}

function onOpenInboundSession(sessionId: string, agentId: string) {
  void router.push({ name: 'chat', query: { session: sessionId, agent: agentId } });
}

async function onLogout() {
  await auth.logout();
  await router.push('/login');
}
</script>
