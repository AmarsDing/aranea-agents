<template>
  <q-page
    class="app-standard-page apps-page"
    :class="{ 'apps-page--dragging': isDraggingOver }"
    @contextmenu="onPageContextMenu"
    @dragenter="onDragEnter"
    @dragover.prevent="onDragOver"
    @dragleave="onDragLeave"
    @drop.prevent="onDrop"
  >
    <!-- 隐藏文件选择器：便于手动挑选 .lnk/.url 快捷方式 -->
    <input
      ref="shortcutFileInput"
      type="file"
      class="apps-hidden-input"
      accept=".lnk,.url,.exe"
      multiple
      @change="onShortcutFilesPicked"
    />

    <!-- 单行内联工具栏（AGENTS.md §6 第 19/20 条） -->
    <div class="cap-bar cap-bar--inline apps-toolbar" role="search">
      <q-input
        v-model="search"
        class="cap-bar__search"
        dense
        outlined
        clearable
        debounce="120"
        :placeholder="t('appsPage.searchPlaceholder')"
        :aria-label="t('appsPage.searchPlaceholder')"
      >
        <template #prepend><q-icon name="search" size="18px" /></template>
      </q-input>

      <div class="cap-seg" role="group" :aria-label="t('appsPage.title')">
        <button
          v-for="opt in kindFilterOptions"
          :key="opt.value"
          type="button"
          class="apps-seg__btn"
          :class="{ 'is-active': kindFilter === opt.value }"
          :aria-pressed="kindFilter === opt.value"
          @click="kindFilter = opt.value"
        >
          {{ opt.label }}
        </button>
      </div>

      <span class="cap-bar__spacer" />

      <div class="cap-bar__actions">
        <span v-if="apps.length > 0" class="app-stat-chip mono">
          {{ t('appsPage.countShown', { shown: filteredApps.length, total: apps.length }) }}
        </span>

        <button type="button" class="app-hint-btn" :aria-label="t('appsPage.helpAria')">
          <q-icon name="error_outline" size="16px" aria-hidden="true" />
          <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="340px">
            {{ t('appsPage.helpTip') }}
          </q-tooltip>
        </button>

        <q-btn flat dense round icon="refresh" :loading="loading" :aria-label="t('appsPage.btnRefresh')" @click="load">
          <q-tooltip>{{ t('appsPage.btnRefresh') }}</q-tooltip>
        </q-btn>

        <q-btn
          outline
          dense
          no-caps
          icon="desktop_windows"
          :label="t('appsPage.btnLocalApps')"
          @click="openLocalPicker"
        />

        <q-btn unelevated dense no-caps color="primary" icon="add" :label="t('appsPage.btnNew')" @click="openCreate" />
      </div>
    </div>

    <AppStatePanel v-if="pageState === 'loading'" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="pageState === 'error'"
      variant="error"
      :title="pageError"
      :action-label="t('appsPage.retry')"
      action-icon="refresh"
      @action="load"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" variant="forbidden" />

    <!-- 空态：同时作为可视化拖入区 -->
    <section v-else-if="pageState === 'empty'" class="apps-empty-drop">
      <div class="apps-empty-drop__icon" aria-hidden="true">
        <q-icon name="apps" size="32px" />
      </div>
      <h2 class="apps-empty-drop__title">{{ t('appsPage.empty') }}</h2>
      <p class="apps-empty-drop__desc">{{ t('appsPage.emptyDropHint') }}</p>
      <div class="apps-empty-drop__actions">
        <q-btn unelevated dense no-caps color="primary" icon="add" :label="t('appsPage.btnNew')" @click="openCreate" />
        <q-btn
          outline
          dense
          no-caps
          icon="desktop_windows"
          :label="t('appsPage.btnLocalApps')"
          @click="openLocalPicker"
        />
        <q-btn outline dense no-caps icon="upload_file" :label="t('appsPage.btnPickFile')" @click="triggerFilePicker" />
      </div>
    </section>

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        class="q-mb-md"
        variant="partial"
        dense
        :description="pageError"
        :action-label="t('appsPage.retry')"
        action-icon="refresh"
        @action="load"
      />

      <AppStatePanel v-if="filteredApps.length === 0" variant="empty" :title="t('appsPage.emptyFilter')" />

      <section v-for="g in grouped" :key="g.name" class="apps-group">
        <header class="apps-group__head">
          <h2 class="apps-group__title">{{ g.name || t('appsPage.defaultGroup') }}</h2>
          <span class="apps-group__count mono">{{ g.items.length }}</span>
          <span class="apps-group__line" aria-hidden="true" />
        </header>

        <div class="apps-grid">
          <article
            v-for="app in g.items"
            :key="app.id"
            class="app-tile"
            :class="{
              'app-tile--desktop': app.kind === 'desktop',
              'app-tile--launching': launchingId === app.id,
            }"
            tabindex="0"
            role="button"
            :aria-label="t('appsPage.openAria', { name: app.name })"
            @click="openApp(app)"
            @keydown.enter.self.prevent="openApp(app)"
            @keydown.space.self.prevent="openApp(app)"
          >
            <!-- 左上角轻量化类型标记 -->
            <span
              class="app-tile__kind"
              :class="{ 'app-tile__kind--auth': usesManagedWebBrowser(app) }"
              aria-hidden="true"
            >
              <q-icon
                :name="app.kind === 'desktop' ? 'desktop_windows' : usesManagedWebBrowser(app) ? 'vpn_key' : 'language'"
                size="13px"
              />
            </span>

            <!-- 右上角操作菜单触发器（悬停/聚焦显示，避免遮挡主体图标） -->
            <q-btn
              class="app-tile__more"
              flat
              dense
              round
              size="xs"
              icon="more_vert"
              :aria-label="t('appsPage.moreActions')"
              @click.stop
            >
              <q-menu anchor="bottom right" self="top right" class="apps-context-menu">
                <q-list dense style="min-width: 156px">
                  <q-item v-close-popup clickable @click="openApp(app)">
                    <q-item-section avatar style="min-width: 28px">
                      <q-icon
                        :name="app.kind === 'desktop' || usesManagedWebBrowser(app) ? 'launch' : 'open_in_new'"
                        size="16px"
                      />
                    </q-item-section>
                    <q-item-section>
                      {{
                        app.kind === 'desktop' || usesManagedWebBrowser(app)
                          ? t('appsPage.openWindow')
                          : t('appsPage.open')
                      }}
                    </q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="refreshCardIcon(app)">
                    <q-item-section avatar style="min-width: 28px">
                      <q-icon name="image_search" size="16px" />
                    </q-item-section>
                    <q-item-section>{{ t('appsPage.refreshIcon') }}</q-item-section>
                  </q-item>
                  <q-item v-if="usesManagedWebBrowser(app)" v-close-popup clickable @click="clearSession(app)">
                    <q-item-section avatar style="min-width: 28px">
                      <q-icon name="logout" size="16px" />
                    </q-item-section>
                    <q-item-section>{{ t('appsPage.clearSession') }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="openEdit(app)">
                    <q-item-section avatar style="min-width: 28px">
                      <q-icon name="edit" size="16px" />
                    </q-item-section>
                    <q-item-section>{{ t('appsPage.edit') }}</q-item-section>
                  </q-item>
                  <q-separator />
                  <q-item v-close-popup clickable class="apps-menu-danger" @click="confirmDelete(app)">
                    <q-item-section avatar style="min-width: 28px">
                      <q-icon name="delete_outline" size="16px" />
                    </q-item-section>
                    <q-item-section>{{ t('appsPage.delete') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </q-btn>

            <!-- 居中应用图标座（Card 核心视觉） -->
            <div class="app-tile__seat" :class="{ 'app-tile__seat--img': hasValidIcon(app) }">
              <img
                v-if="hasValidIcon(app)"
                :src="app.icon_data"
                class="app-tile__img"
                alt=""
                draggable="false"
                @error="markIconBroken(app.id)"
              />
              <q-icon
                v-else-if="app.icon"
                :name="app.icon"
                size="28px"
                class="app-tile__fallback-icon"
                aria-hidden="true"
              />
              <span v-else class="app-tile__monogram" aria-hidden="true">{{ appMonogram(app.name) }}</span>

              <div v-if="launchingId === app.id || refreshingIconId === app.id" class="app-tile__spinner">
                <q-spinner size="22px" color="primary" />
              </div>
            </div>

            <!-- 仅显示第一行应用名称 -->
            <div class="app-tile__name">{{ app.name }}</div>

            <q-tooltip :delay="450" anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="320px">
              <div class="text-weight-medium">{{ app.name }}</div>
            </q-tooltip>

            <!-- 自定义右键上下文菜单（AGENTS.md §6 第 18 条） -->
            <q-menu touch-position context-menu class="apps-context-menu">
              <q-list dense style="min-width: 156px">
                <q-item v-close-popup clickable @click="openApp(app)">
                  <q-item-section avatar style="min-width: 28px">
                    <q-icon
                      :name="app.kind === 'desktop' || usesManagedWebBrowser(app) ? 'launch' : 'open_in_new'"
                      size="16px"
                    />
                  </q-item-section>
                  <q-item-section>
                    {{
                      app.kind === 'desktop' || usesManagedWebBrowser(app)
                        ? t('appsPage.openWindow')
                        : t('appsPage.open')
                    }}
                  </q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="refreshCardIcon(app)">
                  <q-item-section avatar style="min-width: 28px">
                    <q-icon name="image_search" size="16px" />
                  </q-item-section>
                  <q-item-section>{{ t('appsPage.refreshIcon') }}</q-item-section>
                </q-item>
                <q-item v-if="usesManagedWebBrowser(app)" v-close-popup clickable @click="clearSession(app)">
                  <q-item-section avatar style="min-width: 28px">
                    <q-icon name="logout" size="16px" />
                  </q-item-section>
                  <q-item-section>{{ t('appsPage.clearSession') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="openEdit(app)">
                  <q-item-section avatar style="min-width: 28px">
                    <q-icon name="edit" size="16px" />
                  </q-item-section>
                  <q-item-section>{{ t('appsPage.edit') }}</q-item-section>
                </q-item>
                <q-separator />
                <q-item v-close-popup clickable class="apps-menu-danger" @click="confirmDelete(app)">
                  <q-item-section avatar style="min-width: 28px">
                    <q-icon name="delete_outline" size="16px" />
                  </q-item-section>
                  <q-item-section>{{ t('appsPage.delete') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </article>
        </div>
      </section>
    </template>

    <!-- 全页拖放遮罩 -->
    <div v-if="isDraggingOver || importingDrop" class="apps-drop-overlay" aria-live="polite">
      <div class="apps-drop-overlay__box">
        <q-spinner v-if="importingDrop" size="34px" color="primary" />
        <q-icon v-else name="add_to_queue" size="36px" class="apps-drop-overlay__icon" />
        <div class="apps-drop-overlay__title">
          {{ importingDrop ? t('appsPage.dropImporting') : t('appsPage.dropOverlayTitle') }}
        </div>
        <div v-if="!importingDrop" class="apps-drop-overlay__sub">{{ t('appsPage.dropOverlaySub') }}</div>
      </div>
    </div>

    <!-- ============ 新建/编辑应用弹窗 ============ -->
    <AppDialog
      v-model="editorOpen"
      persistent
      size="sm"
      :title="editingId ? t('appsPage.editTitle') : t('appsPage.createTitle')"
    >
      <div class="apps-editor">
        <q-banner v-if="editorError" rounded class="app-page-error-banner" role="alert">
          {{ editorError }}
        </q-banner>

        <!-- 应用类型切换 -->
        <div class="cap-seg apps-editor__seg" role="group">
          <button
            type="button"
            class="apps-seg__btn"
            :class="{ 'is-active': form.kind === 'web' }"
            @click="form.kind = 'web'"
          >
            <q-icon name="language" size="15px" />
            <span>{{ t('appsPage.kindWeb') }}</span>
          </button>
          <button
            type="button"
            class="apps-seg__btn"
            :class="{ 'is-active': form.kind === 'desktop' }"
            @click="form.kind = 'desktop'"
          >
            <q-icon name="desktop_windows" size="15px" />
            <span>{{ t('appsPage.kindDesktop') }}</span>
          </button>
        </div>

        <!-- 图标实时预览 + 抓取按钮 -->
        <div class="apps-editor__icon-row">
          <div
            class="app-tile__seat app-tile__seat--preview"
            :class="{ 'app-tile__seat--img': Boolean(form.icon_data) }"
          >
            <img v-if="form.icon_data" :src="form.icon_data" class="app-tile__img" alt="" />
            <q-icon v-else-if="form.icon.trim()" :name="form.icon.trim()" size="26px" class="app-tile__fallback-icon" />
            <span v-else class="app-tile__monogram">{{
              appMonogram(form.name || (form.kind === 'desktop' ? 'A' : 'W'))
            }}</span>
          </div>
          <div class="apps-editor__icon-actions">
            <div class="row items-center q-gutter-xs no-wrap">
              <q-btn
                v-if="form.kind === 'web'"
                outline
                dense
                no-caps
                icon="image_search"
                :label="t('appsPage.fetchIconBtn')"
                :loading="fetchingEditorIcon"
                :disable="!form.url.trim()"
                @click="fetchEditorWebIcon"
              />
              <q-btn
                v-if="form.kind === 'desktop'"
                outline
                dense
                no-caps
                icon="upload_file"
                :label="t('appsPage.btnPickFile')"
                @click="triggerFilePicker"
              />
              <q-btn
                v-if="form.icon_data"
                flat
                dense
                round
                size="sm"
                icon="close"
                :aria-label="t('appsPage.clearIconBtn')"
                @click="form.icon_data = ''"
              >
                <q-tooltip>{{ t('appsPage.clearIconBtn') }}</q-tooltip>
              </q-btn>
              <button type="button" class="app-hint-btn" :aria-label="t('appsPage.fetchIconBtn')">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip max-width="280px">{{ t('appsPage.fetchIconTip') }}</q-tooltip>
              </button>
            </div>
            <q-input v-model="form.icon" outlined dense :label="t('appsPage.fieldIcon')" />
          </div>
        </div>

        <q-input
          v-if="form.kind === 'web'"
          v-model="form.url"
          outlined
          dense
          :label="t('appsPage.fieldUrl')"
          placeholder="https://…"
          autofocus
          @blur="onEditorUrlBlur"
        />
        <template v-else>
          <q-input
            v-model="form.target_path"
            outlined
            dense
            :label="t('appsPage.fieldTargetPath')"
            placeholder="C:\Program Files\...\app.exe"
            autofocus
          />
          <div class="apps-editor__grid2">
            <q-input v-model="form.launch_args" outlined dense :label="t('appsPage.fieldLaunchArgs')" />
            <q-input v-model="form.working_dir" outlined dense :label="t('appsPage.fieldWorkingDir')" />
          </div>
        </template>

        <q-input v-model="form.name" outlined dense :label="t('appsPage.fieldName')" />

        <div class="apps-editor__grid2">
          <q-input v-model="form.group_name" outlined dense :label="t('appsPage.fieldGroup')" />
          <q-input v-model.number="form.sort_order" outlined dense type="number" :label="t('appsPage.fieldSort')" />
        </div>

        <!-- 网页应用登录信息与独立会话配置 -->
        <div v-if="form.kind === 'web'" class="apps-auth-box">
          <div class="apps-auth-box__head">
            <div class="row items-center q-gutter-xs no-wrap">
              <span class="apps-auth-box__title">{{ t('appsPage.authSectionTitle') }}</span>
              <button type="button" class="app-hint-btn" :aria-label="t('appsPage.authSectionTitle')">
                <q-icon name="error_outline" size="15px" aria-hidden="true" />
                <q-tooltip max-width="340px">{{ t('appsPage.authHelpTip') }}</q-tooltip>
              </button>
            </div>
            <q-toggle v-model="form.persist_session" dense :label="t('appsPage.authPersistSession')" />
          </div>

          <div class="cap-seg apps-editor__seg" role="group">
            <button
              v-for="m in authModeOptions"
              :key="m.value"
              type="button"
              class="apps-seg__btn"
              :class="{ 'is-active': form.auth_mode === m.value }"
              @click="selectAuthMode(m.value)"
            >
              {{ m.label }}
            </button>
          </div>

          <template v-if="form.auth_mode === 'form'">
            <div class="apps-editor__grid2">
              <q-input v-model="form.auth_username" outlined dense :label="t('appsPage.authUsername')" />
              <q-input
                v-model="form.auth_secret"
                outlined
                dense
                type="password"
                autocomplete="new-password"
                :label="t('appsPage.authPassword')"
                :placeholder="form.has_auth_secret && !form.clear_auth_secret ? t('appsPage.authSecretSavedHint') : ''"
              />
            </div>
            <div class="row items-center justify-between no-wrap">
              <q-toggle v-model="form.auth_auto_submit" dense :label="t('appsPage.authAutoSubmit')" />
              <q-btn
                v-if="form.has_auth_secret && !form.clear_auth_secret"
                flat
                dense
                no-caps
                size="sm"
                color="negative"
                :label="t('appsPage.authClearSecret')"
                @click="clearEditorSecret"
              />
            </div>
            <q-expansion-item dense class="apps-auth-adv" :label="t('appsPage.authAdvanced')">
              <div class="apps-auth-adv__body">
                <q-input
                  v-model="form.auth_login_url"
                  outlined
                  dense
                  :label="t('appsPage.authLoginUrl')"
                  placeholder="https://…"
                />
                <q-input v-model="form.auth_user_selector" outlined dense :label="t('appsPage.authUserSelector')" />
                <q-input v-model="form.auth_pass_selector" outlined dense :label="t('appsPage.authPassSelector')" />
                <q-input v-model="form.auth_submit_selector" outlined dense :label="t('appsPage.authSubmitSelector')" />
              </div>
            </q-expansion-item>
          </template>

          <template v-else-if="form.auth_mode === 'cookie'">
            <q-input
              v-model="form.auth_secret"
              outlined
              dense
              type="textarea"
              :rows="3"
              :label="t('appsPage.authCookieValue')"
              :placeholder="
                form.has_auth_secret && !form.clear_auth_secret
                  ? t('appsPage.authSecretSavedHint')
                  : 'SID=xxx; token=yyy'
              "
            />
            <div v-if="form.has_auth_secret && !form.clear_auth_secret" class="row justify-end">
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="negative"
                :label="t('appsPage.authClearSecret')"
                @click="clearEditorSecret"
              />
            </div>
          </template>

          <template v-else-if="form.auth_mode === 'header'">
            <div class="apps-editor__grid2">
              <q-input
                v-model="form.auth_header_name"
                outlined
                dense
                :label="t('appsPage.authHeaderName')"
                placeholder="Authorization"
              />
              <q-input
                v-model="form.auth_secret"
                outlined
                dense
                type="password"
                autocomplete="new-password"
                :label="t('appsPage.authHeaderValue')"
                :placeholder="
                  form.has_auth_secret && !form.clear_auth_secret ? t('appsPage.authSecretSavedHint') : 'Bearer …'
                "
              />
            </div>
            <div v-if="form.has_auth_secret && !form.clear_auth_secret" class="row justify-end">
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="negative"
                :label="t('appsPage.authClearSecret')"
                @click="clearEditorSecret"
              />
            </div>
          </template>
        </div>
      </div>

      <template #actions>
        <q-btn flat no-caps :label="t('appsPage.cancel')" @click="editorOpen = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('appsPage.save')"
          :loading="saving"
          :disable="!canSave"
          @click="save"
        />
      </template>
    </AppDialog>

    <!-- ============ 本机应用快捷方式选择弹窗 ============ -->
    <AppDialog v-model="localPickerOpen" size="md" :title="t('appsPage.localPickerTitle')">
      <div class="apps-local-picker">
        <div class="apps-local-picker__bar">
          <q-input
            v-model="localSearch"
            class="col"
            outlined
            dense
            clearable
            :placeholder="t('appsPage.localPickerSearch')"
          >
            <template #prepend><q-icon name="search" size="16px" /></template>
          </q-input>
          <q-btn
            outline
            dense
            no-caps
            icon="upload_file"
            :label="t('appsPage.btnPickFile')"
            @click="triggerFilePicker"
          />
        </div>

        <AppStatePanel v-if="localLoading" variant="loading" :rows="4" />
        <AppStatePanel
          v-else-if="filteredLocalShortcuts.length === 0"
          variant="empty"
          :title="t('appsPage.localPickerEmpty')"
        />
        <div v-else class="apps-local-list">
          <div v-for="sc in filteredLocalShortcuts" :key="sc.shortcut_path" class="apps-local-row">
            <span class="apps-local-row__icon" aria-hidden="true">
              <q-icon :name="sc.source === 'desktop' ? 'desktop_windows' : 'apps'" size="18px" />
            </span>
            <div class="apps-local-row__body">
              <div class="apps-local-row__name">
                <span>{{ sc.name }}</span>
                <span class="apps-local-row__badge">
                  {{ sc.source === 'desktop' ? t('appsPage.localSourceDesktop') : t('appsPage.localSourceStartMenu') }}
                </span>
              </div>
              <div class="apps-local-row__path mono" :title="sc.target_path || sc.shortcut_path">
                {{ sc.target_path || sc.shortcut_path }}
              </div>
            </div>
            <q-btn
              unelevated
              dense
              no-caps
              color="primary"
              :label="isShortcutAlreadyAdded(sc) ? t('appsPage.localAdded') : t('appsPage.localAdd')"
              :disable="isShortcutAlreadyAdded(sc)"
              :loading="importingLocalPath === sc.shortcut_path"
              @click="addLocalShortcut(sc)"
            />
          </div>
        </div>
      </div>

      <template #actions>
        <q-btn flat no-caps :label="t('appsPage.cancel')" @click="localPickerOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { confirm } from '../composables/useAppConfirm';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import {
  clearAppSession,
  deleteApp,
  fetchAppWebIcon,
  importAppShortcut,
  launchDesktopApp,
  listApps,
  listLocalShortcuts,
  upsertApp,
} from '../features/office/api';
import {
  appMonogram,
  extractDroppedWebUrl,
  fallbackNameFromUrl,
  hasDroppablePayload,
  isEditableContextTarget,
  shouldReadShortcutContent,
  usesManagedWebBrowser,
} from '../features/office/appsHelper';
import type { LocalShortcutRow, OfficeAppAuthMode, OfficeAppKind, OfficeAppRow } from '../features/office/types';
import { isForbiddenApiError } from '../utils/kratosError';
import { resolvePageState } from './pageState';

const $q = useQuasar();
const { t } = useI18n();

const apps = ref<OfficeAppRow[]>([]);
const loading = ref(false);
const pageError = ref('');
const forbidden = ref(false);

const search = ref('');
const kindFilter = ref<'all' | OfficeAppKind>('all');
const launchingId = ref('');
const refreshingIconId = ref('');
const brokenIcons = reactive<Record<string, boolean>>({});
const backfilledIds = new Set<string>();

const kindFilterOptions = computed(() => [
  { value: 'all' as const, label: t('appsPage.filterAll') },
  { value: 'web' as const, label: t('appsPage.filterWeb') },
  { value: 'desktop' as const, label: t('appsPage.filterDesktop') },
]);

const authModeOptions = computed(() => [
  { value: 'none' as const, label: t('appsPage.authModeNone') },
  { value: 'form' as const, label: t('appsPage.authModeForm') },
  { value: 'cookie' as const, label: t('appsPage.authModeCookie') },
  { value: 'header' as const, label: t('appsPage.authModeHeader') },
]);

const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: pageError.value,
    count: apps.value.length,
    forbidden: forbidden.value,
  }),
);

const filteredApps = computed(() => {
  const q = search.value.trim().toLowerCase();
  return apps.value.filter((a) => {
    if (kindFilter.value !== 'all' && a.kind !== kindFilter.value) return false;
    if (!q) return true;
    return (
      a.name.toLowerCase().includes(q) ||
      a.url.toLowerCase().includes(q) ||
      a.target_path.toLowerCase().includes(q) ||
      a.group_name.toLowerCase().includes(q)
    );
  });
});

const grouped = computed(() => {
  const map = new Map<string, OfficeAppRow[]>();
  for (const a of filteredApps.value) {
    const key = a.group_name.trim();
    const arr = map.get(key);
    if (arr) arr.push(a);
    else map.set(key, [a]);
  }
  return [...map.entries()]
    .sort((a, b) => {
      if (!a[0] && b[0]) return 1;
      if (a[0] && !b[0]) return -1;
      return a[0].localeCompare(b[0]);
    })
    .map(([name, items]) => ({ name, items }));
});

function hasValidIcon(app: OfficeAppRow): boolean {
  return Boolean(app.icon_data && !brokenIcons[app.id]);
}

function markIconBroken(id: string) {
  brokenIcons[id] = true;
}

function onPageContextMenu(event: MouseEvent) {
  if (isEditableContextTarget(event.target)) return;
  event.preventDefault();
}

async function load() {
  loading.value = true;
  pageError.value = '';
  forbidden.value = false;
  try {
    apps.value = await listApps();
    void backfillMissingWebIcons(apps.value);
  } catch (e) {
    forbidden.value = isForbiddenApiError(e);
    pageError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
}

/** 存量网页应用缺少持久化图标时，后台静默补抓一次（限并发 3，避免卡顿）。 */
async function backfillMissingWebIcons(rows: OfficeAppRow[]) {
  const missing = rows.filter((a) => a.kind === 'web' && !a.icon_data && a.url && !backfilledIds.has(a.id));
  if (missing.length === 0) return;
  for (const a of missing) backfilledIds.add(a.id);

  const queue = [...missing];
  const worker = async () => {
    while (queue.length > 0) {
      const item = queue.shift();
      if (!item) break;
      try {
        const res = await fetchAppWebIcon(item.url);
        if (!res.icon_data) continue;
        const saved = await upsertApp(item.id, {
          name: item.name,
          url: item.url,
          icon: item.icon,
          group_name: item.group_name,
          sort_order: item.sort_order,
          kind: item.kind,
          icon_data: res.icon_data,
          auth_mode: item.auth_mode,
          auth_username: item.auth_username,
          persist_session: item.persist_session,
          auth_login_url: item.auth_login_url,
          auth_user_selector: item.auth_user_selector,
          auth_pass_selector: item.auth_pass_selector,
          auth_submit_selector: item.auth_submit_selector,
          auth_header_name: item.auth_header_name,
          auth_auto_submit: item.auth_auto_submit,
        });
        const idx = apps.value.findIndex((r) => r.id === item.id);
        if (idx >= 0) {
          apps.value[idx] = saved;
          delete brokenIcons[item.id];
        }
      } catch {
        // 后台补抓失败静默忽略，保留回退图标
      }
    }
  };
  await Promise.all(Array.from({ length: Math.min(3, queue.length) }, () => worker()));
}

// ---------- 打开应用（普通网页新标签 / 本机应用或携带登录态网页走宿主机拉起窗口） ----------

async function openApp(a: OfficeAppRow) {
  if (a.kind === 'desktop' || usesManagedWebBrowser(a)) {
    if (launchingId.value === a.id) return;
    launchingId.value = a.id;
    try {
      await launchDesktopApp(a.id);
      $q.notify({ type: 'positive', message: t('appsPage.launchSuccess', { name: a.name }), timeout: 1800 });
    } catch (e) {
      const reason = e instanceof Error ? e.message : String(e);
      $q.notify({ type: 'negative', message: t('appsPage.launchFailed', { name: a.name, reason }), timeout: 3500 });
    } finally {
      launchingId.value = '';
    }
    return;
  }
  window.open(a.url, '_blank', 'noopener,noreferrer');
}

async function clearSession(a: OfficeAppRow) {
  try {
    await clearAppSession(a.id);
    $q.notify({ type: 'positive', message: t('appsPage.clearSessionSuccess', { name: a.name }), timeout: 2200 });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

async function refreshCardIcon(a: OfficeAppRow) {
  refreshingIconId.value = a.id;
  try {
    let iconData = '';
    if (a.kind === 'web') {
      const res = await fetchAppWebIcon(a.url);
      iconData = res.icon_data;
    }
    const saved = await upsertApp(a.id, {
      name: a.name,
      url: a.url,
      icon: a.icon,
      group_name: a.group_name,
      sort_order: a.sort_order,
      kind: a.kind,
      target_path: a.target_path,
      launch_args: a.launch_args,
      working_dir: a.working_dir,
      icon_data: iconData,
      auth_mode: a.auth_mode,
      auth_username: a.auth_username,
      persist_session: a.persist_session,
      auth_login_url: a.auth_login_url,
      auth_user_selector: a.auth_user_selector,
      auth_pass_selector: a.auth_pass_selector,
      auth_submit_selector: a.auth_submit_selector,
      auth_header_name: a.auth_header_name,
      auth_auto_submit: a.auth_auto_submit,
    });
    const idx = apps.value.findIndex((r) => r.id === a.id);
    if (idx >= 0) {
      apps.value[idx] = saved;
    }
    delete brokenIcons[a.id];
    $q.notify({
      type: saved.icon_data ? 'positive' : 'info',
      message: saved.icon_data ? t('appsPage.iconFetched', { name: a.name }) : t('appsPage.iconFetchEmpty'),
      timeout: 2000,
    });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    refreshingIconId.value = '';
  }
}

// ---------- 全页拖入快捷方式 / 网页链接 ----------

const isDraggingOver = ref(false);
const importingDrop = ref(false);
let dragDepth = 0;

function onDragEnter(e: DragEvent) {
  if (!hasDroppablePayload(e.dataTransfer)) return;
  dragDepth += 1;
  isDraggingOver.value = true;
}

function onDragOver(e: DragEvent) {
  if (!hasDroppablePayload(e.dataTransfer)) return;
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  isDraggingOver.value = true;
}

function onDragLeave() {
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) {
    isDraggingOver.value = false;
  }
}

async function onDrop(e: DragEvent) {
  dragDepth = 0;
  isDraggingOver.value = false;
  const dt = e.dataTransfer;
  if (!dt) return;

  const files = Array.from(dt.files ?? []);
  if (files.length > 0) {
    await importFiles(files);
    return;
  }

  const droppedUrl = extractDroppedWebUrl(dt.getData('text/uri-list') || '', dt.getData('text/plain') || '');
  if (droppedUrl) {
    await importDroppedWebUrl(droppedUrl);
  }
}

async function importFiles(files: File[]) {
  importingDrop.value = true;
  let addedCount = 0;
  let lastAddedName = '';
  try {
    for (const file of files) {
      try {
        const readContent = shouldReadShortcutContent(file);
        const created = await importAppShortcut({
          filename: file.name,
          file: readContent ? file : undefined,
        });
        addedCount += 1;
        lastAddedName = created.name;
      } catch (e) {
        const reason = e instanceof Error ? e.message : String(e);
        $q.notify({
          type: 'negative',
          message: t('appsPage.importFailed', { name: file.name, reason }),
          timeout: 4000,
        });
      }
    }
    if (addedCount > 0) {
      await load();
      $q.notify({
        type: 'positive',
        message:
          addedCount === 1
            ? t('appsPage.importSuccess', { name: lastAddedName })
            : t('appsPage.importBatchSuccess', { count: addedCount }),
        timeout: 2400,
      });
    }
  } finally {
    importingDrop.value = false;
  }
}

async function importDroppedWebUrl(rawUrl: string) {
  importingDrop.value = true;
  try {
    let pageTitle = '';
    let iconData = '';
    let resolved = rawUrl;
    try {
      const res = await fetchAppWebIcon(rawUrl);
      pageTitle = res.page_title;
      iconData = res.icon_data;
      if (res.resolved_url) resolved = res.resolved_url;
    } catch {
      // 抓取失败时仍继续创建网页应用
    }
    const created = await upsertApp('', {
      name: pageTitle || fallbackNameFromUrl(resolved),
      url: resolved,
      icon: '',
      group_name: '',
      sort_order: 0,
      kind: 'web',
      icon_data: iconData,
    });
    await load();
    $q.notify({ type: 'positive', message: t('appsPage.importSuccess', { name: created.name }), timeout: 2200 });
  } catch (e) {
    const reason = e instanceof Error ? e.message : String(e);
    $q.notify({ type: 'negative', message: t('appsPage.importFailed', { name: rawUrl, reason }), timeout: 3500 });
  } finally {
    importingDrop.value = false;
  }
}

const shortcutFileInput = ref<HTMLInputElement | null>(null);

function triggerFilePicker() {
  shortcutFileInput.value?.click();
}

async function onShortcutFilesPicked(e: Event) {
  const input = e.target as HTMLInputElement;
  const files = Array.from(input.files ?? []);
  input.value = '';
  if (files.length === 0) return;
  editorOpen.value = false;
  localPickerOpen.value = false;
  await importFiles(files);
}

// Tauri 桌面壳原生文件路径拖放支持（仅在 Tauri 环境下按需挂载）
let unlistenTauriDrop: (() => void) | null = null;

async function setupTauriNativeDrop() {
  if (typeof window === 'undefined' || !('__TAURI_INTERNALS__' in window)) return;
  try {
    const { getCurrentWebview } = await import('@tauri-apps/api/webview');
    const unlisten = await getCurrentWebview().onDragDropEvent(async (event) => {
      if (event.payload.type === 'enter' || event.payload.type === 'over') {
        isDraggingOver.value = true;
      } else if (event.payload.type === 'leave') {
        isDraggingOver.value = false;
      } else if (event.payload.type === 'drop') {
        isDraggingOver.value = false;
        const paths = event.payload.paths ?? [];
        if (paths.length === 0) return;
        importingDrop.value = true;
        let added = 0;
        let last = '';
        try {
          for (const p of paths) {
            try {
              const created = await importAppShortcut({ local_path: p });
              added += 1;
              last = created.name;
            } catch (err) {
              const reason = err instanceof Error ? err.message : String(err);
              $q.notify({ type: 'negative', message: t('appsPage.importFailed', { name: p, reason }) });
            }
          }
          if (added > 0) {
            await load();
            $q.notify({
              type: 'positive',
              message:
                added === 1
                  ? t('appsPage.importSuccess', { name: last })
                  : t('appsPage.importBatchSuccess', { count: added }),
            });
          }
        } finally {
          importingDrop.value = false;
        }
      }
    });
    unlistenTauriDrop = unlisten;
  } catch {
    // 非 Tauri 环境或权限未启用时走浏览器 HTML5 Drag & Drop
  }
}

onMounted(() => {
  void load();
  void setupTauriNativeDrop();
});

onUnmounted(() => {
  unlistenTauriDrop?.();
  unlistenTauriDrop = null;
});

// ---------- 新建/编辑弹窗 ----------

const editorOpen = ref(false);
const editorError = ref('');
const saving = ref(false);
const fetchingEditorIcon = ref(false);
const editingId = ref('');

const form = ref({
  name: '',
  url: '',
  icon: '',
  group_name: '',
  sort_order: 0,
  kind: 'web' as OfficeAppKind,
  target_path: '',
  launch_args: '',
  working_dir: '',
  icon_data: '',
  auth_mode: 'none' as OfficeAppAuthMode,
  auth_username: '',
  auth_secret: '',
  has_auth_secret: false,
  clear_auth_secret: false,
  persist_session: false,
  auth_login_url: '',
  auth_user_selector: '',
  auth_pass_selector: '',
  auth_submit_selector: '',
  auth_header_name: '',
  auth_auto_submit: true,
});

function selectAuthMode(mode: OfficeAppAuthMode) {
  form.value.auth_mode = mode;
  if (mode !== 'none') {
    form.value.persist_session = true;
  }
}

function clearEditorSecret() {
  form.value.auth_secret = '';
  form.value.clear_auth_secret = true;
}

const canSave = computed(() => {
  if (!form.value.name.trim()) return false;
  if (form.value.kind === 'desktop') return Boolean(form.value.target_path.trim());
  return Boolean(form.value.url.trim());
});

function openCreate() {
  editingId.value = '';
  editorError.value = '';
  form.value = {
    name: '',
    url: '',
    icon: '',
    group_name: '',
    sort_order: 0,
    kind: 'web',
    target_path: '',
    launch_args: '',
    working_dir: '',
    icon_data: '',
    auth_mode: 'none',
    auth_username: '',
    auth_secret: '',
    has_auth_secret: false,
    clear_auth_secret: false,
    persist_session: false,
    auth_login_url: '',
    auth_user_selector: '',
    auth_pass_selector: '',
    auth_submit_selector: '',
    auth_header_name: '',
    auth_auto_submit: true,
  };
  editorOpen.value = true;
}

function openEdit(a: OfficeAppRow) {
  editingId.value = a.id;
  editorError.value = '';
  form.value = {
    name: a.name,
    url: a.url,
    icon: a.icon,
    group_name: a.group_name,
    sort_order: a.sort_order,
    kind: a.kind,
    target_path: a.target_path,
    launch_args: a.launch_args,
    working_dir: a.working_dir,
    icon_data: a.icon_data,
    auth_mode: a.auth_mode,
    auth_username: a.auth_username,
    auth_secret: '',
    has_auth_secret: a.has_auth_secret,
    clear_auth_secret: false,
    persist_session: a.persist_session,
    auth_login_url: a.auth_login_url,
    auth_user_selector: a.auth_user_selector,
    auth_pass_selector: a.auth_pass_selector,
    auth_submit_selector: a.auth_submit_selector,
    auth_header_name: a.auth_header_name,
    auth_auto_submit: a.auth_auto_submit,
  };
  editorOpen.value = true;
}

async function onEditorUrlBlur() {
  const raw = form.value.url.trim();
  if (!raw || form.value.icon_data) return;
  if (!/^https?:\/\/.+/i.test(raw)) return;
  await fetchEditorWebIcon();
}

async function fetchEditorWebIcon() {
  const raw = form.value.url.trim();
  if (!raw || fetchingEditorIcon.value) return;
  fetchingEditorIcon.value = true;
  editorError.value = '';
  try {
    const res = await fetchAppWebIcon(raw);
    if (res.icon_data) {
      form.value.icon_data = res.icon_data;
    }
    if (!form.value.name.trim() && res.page_title) {
      form.value.name = res.page_title;
    }
  } catch (e) {
    editorError.value = e instanceof Error ? e.message : String(e);
  } finally {
    fetchingEditorIcon.value = false;
  }
}

async function save() {
  saving.value = true;
  editorError.value = '';
  try {
    await upsertApp(editingId.value, {
      name: form.value.name.trim(),
      url: form.value.url.trim(),
      icon: form.value.icon.trim(),
      group_name: form.value.group_name.trim(),
      sort_order: form.value.sort_order || 0,
      kind: form.value.kind,
      target_path: form.value.target_path.trim(),
      launch_args: form.value.launch_args.trim(),
      working_dir: form.value.working_dir.trim(),
      icon_data: form.value.icon_data.trim(),
      auth_mode: form.value.auth_mode,
      auth_username: form.value.auth_username.trim(),
      auth_secret: form.value.auth_secret,
      clear_auth_secret: form.value.clear_auth_secret,
      persist_session: form.value.persist_session,
      auth_login_url: form.value.auth_login_url.trim(),
      auth_user_selector: form.value.auth_user_selector.trim(),
      auth_pass_selector: form.value.auth_pass_selector.trim(),
      auth_submit_selector: form.value.auth_submit_selector.trim(),
      auth_header_name: form.value.auth_header_name.trim(),
      auth_auto_submit: form.value.auth_auto_submit,
    });
    editorOpen.value = false;
    await load();
  } catch (e) {
    editorError.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}

async function confirmDelete(a: OfficeAppRow) {
  const ok = await confirm({
    title: t('appsPage.deleteConfirmTitle'),
    message: t('appsPage.deleteConfirmBody', { name: a.name }),
    tone: 'danger',
  });
  if (!ok) return;
  try {
    await deleteApp(a.id);
    await load();
  } catch (e) {
    pageError.value = e instanceof Error ? e.message : String(e);
  }
}

// ---------- 本机快捷方式选择弹窗 ----------

const localPickerOpen = ref(false);
const localLoading = ref(false);
const localSearch = ref('');
const localShortcuts = ref<LocalShortcutRow[]>([]);
const importingLocalPath = ref('');

const filteredLocalShortcuts = computed(() => {
  const q = localSearch.value.trim().toLowerCase();
  if (!q) return localShortcuts.value;
  return localShortcuts.value.filter(
    (s) => s.name.toLowerCase().includes(q) || s.target_path.toLowerCase().includes(q),
  );
});

function isShortcutAlreadyAdded(sc: LocalShortcutRow): boolean {
  const target = (sc.target_path || sc.shortcut_path).toLowerCase();
  return apps.value.some(
    (a) =>
      (a.kind === 'desktop' && a.target_path.toLowerCase() === target) ||
      (a.kind === 'web' && a.url.toLowerCase() === target),
  );
}

async function openLocalPicker() {
  localPickerOpen.value = true;
  localSearch.value = '';
  localLoading.value = true;
  try {
    localShortcuts.value = await listLocalShortcuts();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
    localShortcuts.value = [];
  } finally {
    localLoading.value = false;
  }
}

async function addLocalShortcut(sc: LocalShortcutRow) {
  importingLocalPath.value = sc.shortcut_path;
  try {
    const created = await importAppShortcut({
      filename: `${sc.name}.lnk`,
      local_path: sc.shortcut_path,
    });
    await load();
    $q.notify({ type: 'positive', message: t('appsPage.importSuccess', { name: created.name }), timeout: 2000 });
  } catch (e) {
    const reason = e instanceof Error ? e.message : String(e);
    $q.notify({ type: 'negative', message: t('appsPage.importFailed', { name: sc.name, reason }) });
  } finally {
    importingLocalPath.value = '';
  }
}
</script>

<style scoped lang="sass">
// 令牌只取 --nt-*（AGENTS.md §6）；URL/路径/计数一律等宽 + tabular-nums。
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums

.apps-page
  position: relative

.apps-hidden-input
  position: fixed
  width: 1px
  height: 1px
  opacity: 0
  pointer-events: none

.apps-toolbar
  margin-bottom: var(--nt-space-4)
  flex-wrap: nowrap

  @media (max-width: 760px)
    flex-wrap: wrap

.apps-seg__btn
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  height: 28px
  padding: 0 var(--nt-space-3)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  cursor: pointer
  white-space: nowrap
  transition: background-color var(--nt-transition), color var(--nt-transition), border-color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)
    background: var(--nt-tile-hover)

  &.is-active
    background: var(--nt-tab-active-bg)
    border-color: var(--nt-tab-active-border)
    color: var(--nt-accent)

  &:focus-visible
    outline: none
    box-shadow: 0 0 0 2px var(--nt-focus-ring)

// 紧凑分组标题栏（32-40px，AGENTS.md §6 第 21 条）
.apps-group
  margin-bottom: var(--nt-space-5)

.apps-group__head
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  height: 32px
  margin-bottom: var(--nt-space-3)

.apps-group__title
  margin: 0
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35
  color: var(--nt-text-1)
  white-space: nowrap

.apps-group__count
  display: inline-flex
  align-items: center
  justify-content: center
  min-width: 22px
  height: 20px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.apps-group__line
  flex: 1
  height: 1px
  background: var(--nt-border-0)

// 应用图标卡片网格
.apps-grid
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(148px, 1fr))
  gap: var(--nt-space-3)

.app-tile
  position: relative
  display: flex
  flex-direction: column
  align-items: center
  text-align: center
  padding: var(--nt-space-4) var(--nt-space-3) var(--nt-space-3)
  border-radius: var(--nt-radius-l)
  background: var(--nt-bg-1)
  border: 1px solid var(--nt-border-1)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)
  cursor: pointer
  user-select: none
  transition: transform var(--nt-transition), border-color var(--nt-transition), background-color var(--nt-transition), box-shadow var(--nt-transition)

  &:hover
    transform: translateY(-2px)
    background: var(--nt-bg-2)
    border-color: var(--nt-accent-border)
    box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-glow-soft)

    .app-tile__more
      opacity: 1

  &:active
    transform: translateY(0) scale(0.985)

  &:focus-visible
    outline: none
    border-color: var(--nt-warn)
    box-shadow: 0 0 0 2px var(--nt-focus-ring)

    .app-tile__more
      opacity: 1

.app-tile--launching
  border-color: var(--nt-accent-border)

.app-tile__kind
  position: absolute
  top: var(--nt-space-2)
  left: var(--nt-space-2)
  display: inline-flex
  align-items: center
  justify-content: center
  width: 22px
  height: 22px
  border-radius: var(--nt-radius-s)
  color: var(--nt-text-3)
  opacity: 0.72

.app-tile__kind--auth
  color: var(--nt-accent)
  opacity: 0.92

.app-tile__more
  position: absolute
  top: var(--nt-space-1)
  right: var(--nt-space-1)
  opacity: 0
  color: var(--nt-text-2)
  transition: opacity var(--nt-transition), color var(--nt-transition)

  &:hover
    color: var(--nt-accent)

// 居中图标座（56x56 圆角 8px 同心收敛，内嵌 40x40 真实图标）
.app-tile__seat
  position: relative
  display: flex
  align-items: center
  justify-content: center
  width: 56px
  height: 56px
  margin-top: var(--nt-space-1)
  margin-bottom: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  border: 1px solid var(--nt-border-1)
  overflow: hidden
  flex-shrink: 0

.app-tile__seat--img
  background: var(--nt-tile-bg)

.app-tile__seat--preview
  margin: 0

.app-tile__img
  width: 40px
  height: 40px
  object-fit: contain
  display: block

.app-tile__fallback-icon
  color: var(--nt-accent)

.app-tile__monogram
  font-size: var(--nt-fs-title)
  font-weight: 700
  color: var(--nt-accent)
  line-height: 1

.app-tile__spinner
  position: absolute
  inset: 0
  display: flex
  align-items: center
  justify-content: center
  background: var(--nt-scrim-light)

.app-tile__name
  width: 100%
  font-size: var(--nt-fs-body)
  font-weight: 600
  line-height: 1.35
  color: var(--nt-text-0)
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.apps-menu-danger
  color: var(--nt-danger)

// 空态拖放引导卡片
.apps-empty-drop
  display: flex
  flex-direction: column
  align-items: center
  justify-content: center
  text-align: center
  min-height: 300px
  padding: var(--nt-space-8) var(--nt-space-5)
  border-radius: var(--nt-radius-l)
  border: 1.5px dashed var(--nt-border-2)
  background: var(--nt-bg-1)

.apps-empty-drop__icon
  display: flex
  align-items: center
  justify-content: center
  width: 56px
  height: 56px
  margin-bottom: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)

.apps-empty-drop__title
  margin: 0 0 var(--nt-space-2)
  font-size: var(--nt-fs-title)
  font-weight: 600
  color: var(--nt-text-0)

.apps-empty-drop__desc
  margin: 0 0 var(--nt-space-5)
  max-width: 48ch
  font-size: var(--nt-fs-body)
  color: var(--nt-text-2)

.apps-empty-drop__actions
  display: flex
  flex-wrap: wrap
  justify-content: center
  gap: var(--nt-space-2)

// 全页拖放反馈遮罩
.apps-drop-overlay
  position: fixed
  inset: 0
  z-index: 4000
  display: flex
  align-items: center
  justify-content: center
  background: var(--nt-scrim)
  backdrop-filter: var(--nt-glass-filter)
  pointer-events: none

.apps-drop-overlay__box
  display: flex
  flex-direction: column
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-6) var(--nt-space-8)
  border-radius: var(--nt-radius-l)
  border: 2px dashed var(--nt-accent)
  background: var(--nt-glass-bg)
  box-shadow: var(--nt-shadow-depth), var(--nt-glow-accent)

.apps-drop-overlay__icon
  color: var(--nt-accent)

.apps-drop-overlay__title
  font-size: var(--nt-fs-title)
  font-weight: 600
  color: var(--nt-text-0)

.apps-drop-overlay__sub
  font-size: var(--nt-fs-caption)
  color: var(--nt-text-2)

// 新建/编辑弹窗表单
.apps-editor
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%

.apps-editor__seg
  align-self: flex-start

.apps-editor__icon-row
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)

.apps-editor__icon-actions
  flex: 1
  min-width: 0
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.apps-editor__grid2
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-3)

  @media (max-width: 520px)
    grid-template-columns: 1fr

// 登录配置区块
.apps-auth-box
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)

.apps-auth-box__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  min-height: 28px

.apps-auth-box__title
  font-size: var(--nt-fs-caption)
  font-weight: 600
  color: var(--nt-text-1)

.apps-auth-adv
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-1)
  border: 1px solid var(--nt-border-0)

.apps-auth-adv__body
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3) var(--nt-space-3)

// 本机应用快捷方式选择弹窗
.apps-local-picker
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  width: 100%

.apps-local-picker__bar
  display: flex
  align-items: center
  gap: var(--nt-space-2)

.apps-local-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  max-height: 420px
  overflow-y: auto
  padding-right: var(--nt-space-1)

.apps-local-row
  display: flex
  align-items: center
  gap: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)

.apps-local-row__icon
  display: inline-flex
  align-items: center
  justify-content: center
  width: 32px
  height: 32px
  border-radius: var(--nt-radius-s)
  background: var(--nt-accent-soft)
  color: var(--nt-accent)
  flex-shrink: 0

.apps-local-row__body
  flex: 1
  min-width: 0

.apps-local-row__name
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-body)
  font-weight: 500
  color: var(--nt-text-0)

.apps-local-row__badge
  display: inline-flex
  align-items: center
  height: 18px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  flex-shrink: 0

.apps-local-row__path
  margin-top: 2px
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis
</style>
