<template>
  <!-- 工作台 › 邮件：三栏（视图与账户 · 列表 · 阅读），设计 docs/aranea-agents/design/2026-11-17-三大模块重设计/09-邮件.md §3 -->
  <q-page class="app-standard-page ml-page" :class="{ 'ml-page--reading': !!selectedId }">
    <Teleport defer to="#app-tab-actions">
      <q-btn
        flat
        dense
        round
        icon="sync"
        :aria-label="t('mailPage.fetch')"
        :loading="fetching || refreshing"
        @click="fetchNow()"
      >
        <q-tooltip>{{ t('mailPage.fetchHint') }}</q-tooltip>
      </q-btn>
    </Teleport>

    <AppStatePanel v-if="forbidden" class="ml-forbidden" variant="forbidden" />

    <template v-else>
      <!-- ============ 左：写信 · 收信 / 视图 / 账户 / 底部工具栏 ============ -->
      <nav class="ml-panel ml-nav" :aria-label="t('mailPage.navAria')">
        <div class="ml-nav__top">
          <button type="button" class="ml-nav__btn ml-nav__compose" @click="startCompose('new')">
            <svg
              class="ml-svg-ic"
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M12 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6" />
              <path d="M18.38 3.62a2.12 2.12 0 0 1 3 3L12.5 15.5 9 16.5l1-3.5 8.38-9.38Z" />
            </svg>
            <span>{{ t('mailPage.compose') }}</span>
          </button>
          <button
            type="button"
            class="ml-nav__btn ml-nav__fetch"
            :disabled="fetching"
            :aria-busy="fetching"
            @click="fetchNow()"
          >
            <svg
              class="ml-svg-ic"
              :class="{ 'ml-svg-ic--spin': fetching }"
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M21 12a9 9 0 0 0-15.36-6.36L3 8" />
              <path d="M3 3v5h5" />
              <path d="M3 12a9 9 0 0 0 15.36 6.36L21 16" />
              <path d="M21 21v-5h-5" />
            </svg>
            <span>{{ t('mailPage.fetch') }}</span>
            <q-tooltip>{{ t('mailPage.fetchHint') }}</q-tooltip>
          </button>
        </div>

        <div class="ml-nav__body">
          <button
            v-for="v in VIEWS"
            :key="v"
            type="button"
            class="ml-nv"
            :class="{ 'ml-nv--on': (view === v || (v === 'inbox' && view === 'unread')) && !label }"
            :aria-current="(view === v || (v === 'inbox' && view === 'unread')) && !label ? 'page' : undefined"
            @click="setView(v)"
          >
            <q-icon :name="VIEW_ICON[v]" size="18px" aria-hidden="true" />
            <span>{{ t(`mailPage.view.${v}`) }}</span>
            <span v-if="viewCount(v)" class="ml-nv__n ml-num">{{ viewCount(v) }}</span>
            <q-menu touch-position context-menu @contextmenu.stop>
              <q-list dense class="ml-ctx">
                <q-item v-close-popup clickable @click="setView(v)">
                  <q-item-section avatar><q-icon :name="VIEW_ICON[v]" size="18px" /></q-item-section>
                  <q-item-section>{{ t(`mailPage.view.${v}`) }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="fetchNow()">
                  <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.fetch') }}</q-item-section>
                </q-item>
                <q-item
                  v-if="v !== 'sent' && v !== 'drafts' && v !== 'trash'"
                  v-close-popup
                  clickable
                  @click="markViewReadFor(v, accountFilter, '')"
                >
                  <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
                </q-item>
                <template v-if="v === 'trash' || v === 'spam'">
                  <q-separator />
                  <q-item v-close-popup clickable class="text-negative" @click="emptySpecificView(v)">
                    <q-item-section avatar><q-icon name="delete_forever" size="18px" /></q-item-section>
                    <q-item-section>{{
                      t(v === 'trash' ? 'mailPage.emptyTrash' : 'mailPage.emptySpam')
                    }}</q-item-section>
                  </q-item>
                </template>
              </q-list>
            </q-menu>
          </button>

          <div class="ml-sect ml-sect--acct">
            <span>{{ t('mailPage.accounts') }}</span>
            <span v-if="!activeAccount && hasBadAccount" class="ml-dot ml-dot--bad" aria-hidden="true" />
          </div>
          <div class="ml-acct-box" @contextmenu.stop>
            <button
              type="button"
              class="ml-acct-sel"
              :class="{ 'ml-acct-sel--filtered': !!activeAccount, 'ml-acct-sel--open': acctMenuOpen }"
              :aria-label="t('mailPage.accountFilterAria')"
              :aria-expanded="acctMenuOpen"
              aria-haspopup="listbox"
              :title="activeAccount ? accountAddress(activeAccount) : t('mailPage.allAccounts')"
            >
              <template v-if="activeAccount">
                <span class="ml-dot" :class="`ml-dot--${dotOf(activeAccount)}`" aria-hidden="true" />
                <span class="ml-acct-sel__text ml-acct-sel__text--addr">{{ accountAddress(activeAccount) }}</span>
                <span
                  v-if="activeAccount.status === 'auth_failed' || activeAccount.status === 'unreachable'"
                  class="ml-nv__n ml-nv__n--bad"
                >
                  {{ t(`mailPage.status.${activeAccount.status}`) }}
                </span>
                <span v-else-if="summary?.accounts[activeAccount.id]" class="ml-nv__n ml-num">
                  {{ summary.accounts[activeAccount.id] }}
                </span>
              </template>
              <template v-else>
                <svg
                  class="ml-svg-ic ml-acct-sel__ic"
                  width="16"
                  height="16"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.75"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  aria-hidden="true"
                >
                  <rect x="3" y="4" width="18" height="11" rx="2" />
                  <path d="M3 11h5l1.5 2h5L16 11h5" />
                  <path d="M5 19h14" />
                </svg>
                <span class="ml-acct-sel__text">{{ t('mailPage.allAccounts') }}</span>
                <span v-if="summary?.inbox_unread" class="ml-nv__n ml-num">{{ summary.inbox_unread }}</span>
              </template>
              <svg
                class="ml-svg-ic ml-acct-sel__chev"
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="m6 9 6 6 6-6" />
              </svg>
            </button>

            <q-menu v-model="acctMenuOpen" anchor="bottom left" self="top left" :offset="[0, 6]" class="ml-acct-pop">
              <div class="ml-acct-list" role="listbox" :aria-label="t('mailPage.accounts')">
                <button
                  type="button"
                  role="option"
                  class="ml-acct-opt"
                  :class="{ 'ml-acct-opt--on': !accountFilter }"
                  :aria-selected="!accountFilter"
                  @click="selectAccount('')"
                >
                  <svg
                    class="ml-svg-ic ml-acct-opt__ic"
                    width="16"
                    height="16"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.75"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    aria-hidden="true"
                  >
                    <rect x="3" y="4" width="18" height="11" rx="2" />
                    <path d="M3 11h5l1.5 2h5L16 11h5" />
                    <path d="M5 19h14" />
                  </svg>
                  <span class="ml-acct-opt__info">
                    <span class="ml-acct-opt__title">{{ t('mailPage.allAccounts') }}</span>
                  </span>
                  <span v-if="summary?.inbox_unread" class="ml-nv__n ml-num">{{ summary.inbox_unread }}</span>
                </button>

                <div v-if="accounts.length" class="ml-acct-sep" role="separator" />

                <div
                  v-for="a in accounts"
                  :key="a.id"
                  class="ml-acct-row"
                  :class="{ 'ml-acct-row--on': accountFilter === a.id }"
                  @contextmenu.stop
                >
                  <button
                    type="button"
                    role="option"
                    class="ml-acct-opt"
                    :class="{ 'ml-acct-opt--on': accountFilter === a.id }"
                    :aria-selected="accountFilter === a.id"
                    :title="accountAddress(a)"
                    @click="selectAccount(a.id)"
                  >
                    <span class="ml-dot" :class="`ml-dot--${dotOf(a)}`" aria-hidden="true" />
                    <span class="ml-acct-opt__info">
                      <span class="ml-acct-opt__addr">{{ accountAddress(a) }}</span>
                      <span v-if="accountSubLabel(a)" class="ml-acct-opt__sub">{{ accountSubLabel(a) }}</span>
                    </span>
                    <span
                      v-if="a.status === 'auth_failed' || a.status === 'unreachable'"
                      class="ml-nv__n ml-nv__n--bad"
                    >
                      {{ t(`mailPage.status.${a.status}`) }}
                    </span>
                    <span v-else-if="summary?.accounts[a.id]" class="ml-nv__n ml-num">
                      {{ summary.accounts[a.id] }}
                    </span>
                  </button>
                  <q-menu touch-position context-menu>
                    <q-list dense class="ml-ctx">
                      <q-item v-close-popup="2" clickable @click="fetchNow([a])">
                        <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.syncNow') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup="2" clickable @click="syncAccountContacts(a)">
                        <q-item-section avatar><q-icon name="contacts" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.syncAccountContacts') }}</q-item-section>
                      </q-item>
                      <q-item v-if="a.smtp_host" v-close-popup="2" clickable @click="composeWithAccount(a)">
                        <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.composeWithAccount') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup="2" clickable @click="markViewReadFor('inbox', a.id, '')">
                        <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
                      </q-item>
                      <q-separator />
                      <q-item v-close-popup="2" clickable @click="openSettings(a.id)">
                        <q-item-section avatar><q-icon name="tune" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.settings.accountEntry') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup="2" clickable @click="testAccount(a)">
                        <q-item-section avatar><q-icon name="network_check" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.testConn') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup="2" clickable @click="editAccount(a)">
                        <q-item-section avatar><q-icon name="edit_note" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.editAccount') }}</q-item-section>
                      </q-item>
                      <q-separator />
                      <q-item v-close-popup="2" clickable class="text-negative" @click="removeAccount(a)">
                        <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.deleteAccount') }}</q-item-section>
                      </q-item>
                    </q-list>
                  </q-menu>
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    icon="more_horiz"
                    class="ml-acct-row__more"
                    :aria-label="t('mailPage.accountMenu', { name: accountAddress(a) })"
                    @click.stop
                  >
                    <q-menu anchor="bottom right" self="top right">
                      <q-list dense class="ml-ctx">
                        <q-item v-close-popup="2" clickable @click="fetchNow([a])">
                          <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.syncNow') }}</q-item-section>
                        </q-item>
                        <q-item v-if="a.smtp_host" v-close-popup="2" clickable @click="composeWithAccount(a)">
                          <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.composeWithAccount') }}</q-item-section>
                        </q-item>
                        <q-item v-close-popup="2" clickable @click="markViewReadFor('inbox', a.id, '')">
                          <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
                        </q-item>
                        <q-separator />
                        <q-item v-close-popup="2" clickable @click="openSettings(a.id)">
                          <q-item-section avatar><q-icon name="tune" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.settings.accountEntry') }}</q-item-section>
                        </q-item>
                        <q-item v-close-popup="2" clickable @click="testAccount(a)">
                          <q-item-section avatar><q-icon name="network_check" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.testConn') }}</q-item-section>
                        </q-item>
                        <q-item v-close-popup="2" clickable @click="editAccount(a)">
                          <q-item-section avatar><q-icon name="edit_note" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.editAccount') }}</q-item-section>
                        </q-item>
                        <q-separator />
                        <q-item v-close-popup="2" clickable class="text-negative" @click="removeAccount(a)">
                          <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                          <q-item-section>{{ t('mailPage.deleteAccount') }}</q-item-section>
                        </q-item>
                      </q-list>
                    </q-menu>
                  </q-btn>
                </div>
              </div>
            </q-menu>

            <q-menu v-if="activeAccount" touch-position context-menu>
              <q-list dense class="ml-ctx">
                <q-item v-close-popup clickable @click="fetchNow([activeAccount])">
                  <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.syncNow') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="syncAccountContacts(activeAccount)">
                  <q-item-section avatar><q-icon name="contacts" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.syncAccountContacts') }}</q-item-section>
                </q-item>
                <q-item
                  v-if="activeAccount.smtp_host"
                  v-close-popup
                  clickable
                  @click="composeWithAccount(activeAccount)"
                >
                  <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.composeWithAccount') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="markViewReadFor('inbox', activeAccount.id, '')">
                  <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
                </q-item>
                <q-separator />
                <q-item v-close-popup clickable @click="openSettings(activeAccount.id)">
                  <q-item-section avatar><q-icon name="tune" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.settings.accountEntry') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="testAccount(activeAccount)">
                  <q-item-section avatar><q-icon name="network_check" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.testConn') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="editAccount(activeAccount)">
                  <q-item-section avatar><q-icon name="edit_note" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.editAccount') }}</q-item-section>
                </q-item>
                <q-separator />
                <q-item v-close-popup clickable class="text-negative" @click="removeAccount(activeAccount)">
                  <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.deleteAccount') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </div>

          <template v-if="summary?.labels.length">
            <div class="ml-sect">{{ t('mailPage.labels') }}</div>
            <button
              v-for="l in summary.labels"
              :key="l.name"
              type="button"
              class="ml-nv"
              :class="{ 'ml-nv--on': label === l.name }"
              :aria-current="label === l.name ? 'page' : undefined"
              @click="setLabel(l.name)"
            >
              <q-icon name="label_outline" size="18px" aria-hidden="true" />
              <span class="ml-nv__name">{{ l.name }}</span>
              <span class="ml-nv__n ml-num">{{ l.count }}</span>
              <q-menu touch-position context-menu @contextmenu.stop>
                <q-list dense class="ml-ctx">
                  <q-item v-close-popup clickable @click="setLabel(l.name)">
                    <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                    <q-item-section>{{ label === l.name ? t('mailPage.clearLabel') : l.name }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="markViewReadFor('inbox', accountFilter, l.name)">
                    <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                    <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
                  </q-item>
                </q-list>
              </q-menu>
            </button>
          </template>
        </div>

        <div class="ml-nav__tools" role="toolbar" :aria-label="t('mailPage.navMore')">
          <button type="button" class="ml-tool-btn" :aria-label="t('mailPage.addAccount')" @click="addAccount">
            <svg
              class="ml-svg-ic"
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.65"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M21 12.5V7a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h7.5" />
              <path d="m3.5 6.5 7.4 5.15a1.9 1.9 0 0 0 2.2 0l7.4-5.15" />
              <path d="M18.5 15.5v6" />
              <path d="M15.5 18.5h6" />
            </svg>
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]">
              {{ t('mailPage.addAccountHint') }}
            </q-tooltip>
          </button>

          <button
            type="button"
            class="ml-tool-btn"
            :aria-label="t('mailPage.contactsTitle')"
            @click="openContacts(null)"
          >
            <svg
              class="ml-svg-ic"
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.65"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <rect x="5" y="3" width="15" height="18" rx="2" />
              <path d="M3 7h2" />
              <path d="M3 12h2" />
              <path d="M3 17h2" />
              <circle cx="12.5" cy="10" r="2.5" />
              <path d="M8.8 16.5a4 4 0 0 1 7.4 0" />
            </svg>
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]">
              {{ t('mailPage.contactsHint') }}
            </q-tooltip>
          </button>

          <button
            type="button"
            class="ml-tool-btn"
            :aria-label="t('mailPage.settings.title')"
            @click="openSettings('')"
          >
            <svg
              class="ml-svg-ic"
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.65"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <circle cx="12" cy="12" r="3" />
              <path
                d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1.08-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1.08 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"
              />
            </svg>
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]">
              {{ t('mailPage.settingsHint') }}
            </q-tooltip>
          </button>

          <button type="button" class="ml-tool-btn" :aria-label="t('mailPage.importEml')" @click="emlPicker?.click()">
            <svg
              class="ml-svg-ic"
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.65"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M14 3H7a2 2 0 0 0-2 2v4" />
              <path d="M5 17v2a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8l-5-5Z" />
              <path d="M14 3v5h5" />
              <path d="M3 13h9" />
              <path d="m9 10 3 3-3 3" />
            </svg>
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]">
              {{ t('mailPage.importEmlHint') }}
            </q-tooltip>
          </button>
        </div>

        <input ref="emlPicker" type="file" accept=".eml,message/rfc822" multiple class="ml-sr" @change="onEmlPicked" />
        <q-menu touch-position context-menu>
          <q-list dense class="ml-ctx">
            <q-item v-close-popup clickable @click="startCompose('new')">
              <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.compose') }}</q-item-section>
            </q-item>
            <q-item v-close-popup clickable @click="fetchNow()">
              <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.fetch') }}</q-item-section>
            </q-item>
            <q-separator />
            <q-item v-close-popup clickable @click="addAccount">
              <q-item-section avatar><q-icon name="add" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.addAccount') }}</q-item-section>
            </q-item>
            <q-item v-close-popup clickable @click="openContacts(null)">
              <q-item-section avatar><q-icon name="contacts" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.contactsTitle') }}</q-item-section>
            </q-item>
            <q-item v-close-popup clickable @click="openSettings('')">
              <q-item-section avatar><q-icon name="tune" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.settings.title') }}</q-item-section>
            </q-item>
            <q-item v-close-popup clickable @click="emlPicker?.click()">
              <q-item-section avatar><q-icon name="upload_file" size="18px" /></q-item-section>
              <q-item-section>{{ t('mailPage.importEml') }}</q-item-section>
            </q-item>
          </q-list>
        </q-menu>
      </nav>

      <!-- ============ 中：搜索 + 列表 ============ -->
      <section
        class="ml-panel ml-list"
        :class="{ 'ml-list--drop': dragging }"
        :aria-label="t('mailPage.listAria')"
        @dragover.prevent="onDragOver"
        @dragleave="dragging = false"
        @drop.prevent="onDrop"
      >
        <div class="ml-list__head">
          <div class="ml-list__bar">
            <label class="ml-search">
              <q-icon name="search" size="18px" aria-hidden="true" />
              <span class="ml-sr">{{ t('mailPage.search') }}</span>
              <input
                ref="searchInput"
                v-model="keyword"
                type="search"
                :placeholder="t('mailPage.searchPlaceholder')"
                @keydown.esc="keyword = ''"
              />
            </label>
            <q-btn
              flat
              dense
              round
              icon="edit"
              class="ml-list__compose"
              :aria-label="t('mailPage.compose')"
              @click="startCompose('new')"
            />
            <q-btn flat dense round icon="more_vert" class="ml-list__navmenu" :aria-label="t('mailPage.navMore')">
              <q-menu anchor="bottom right" self="top right">
                <q-list dense>
                  <q-item v-close-popup clickable @click="addAccount">
                    <q-item-section avatar><q-icon name="add" size="18px" /></q-item-section>
                    <q-item-section>{{ t('mailPage.addAccount') }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="openSettings('')">
                    <q-item-section avatar><q-icon name="tune" size="18px" /></q-item-section>
                    <q-item-section>{{ t('mailPage.settings.title') }}</q-item-section>
                  </q-item>
                  <q-item v-close-popup clickable @click="emlPicker?.click()">
                    <q-item-section avatar><q-icon name="upload_file" size="18px" /></q-item-section>
                    <q-item-section>{{ t('mailPage.importEml') }}</q-item-section>
                  </q-item>
                  <template v-if="summary?.labels.length">
                    <q-separator />
                    <q-item v-for="l in summary.labels" :key="l.name" v-close-popup clickable @click="setLabel(l.name)">
                      <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ l.name }} ({{ l.count }})</q-item-section>
                    </q-item>
                  </template>
                </q-list>
              </q-menu>
            </q-btn>
          </div>
          <div class="ml-list__bar" :class="{ 'ml-list__bar--bulk': selected.size }">
            <q-checkbox
              dense
              size="sm"
              class="ml-list__all"
              :model-value="allState"
              :disable="!rows.length"
              :aria-label="t('mailPage.selectAll')"
              @update:model-value="toggleAll"
            >
              <q-tooltip>{{ t('mailPage.selectAll') }}</q-tooltip>
            </q-checkbox>
            <!-- 选中了信：这一行换成批量操作 -->
            <template v-if="selected.size">
              <span class="ml-hint ml-num ml-list__seln" aria-live="polite">{{
                t('mailPage.selectedN', { n: selected.size })
              }}</span>
              <span class="ml-sp" />
              <q-btn
                v-for="b in bulkButtons"
                :key="b.key"
                flat
                dense
                round
                size="sm"
                :icon="b.icon"
                :color="b.danger ? 'negative' : undefined"
                :aria-label="b.label"
                :disable="acting"
                @click="bulk(b.key)"
              >
                <q-tooltip>{{ b.label }}</q-tooltip>
              </q-btn>
              <q-btn
                v-if="view !== 'trash'"
                flat
                dense
                round
                size="sm"
                icon="label_outline"
                :aria-label="t('mailPage.addLabel')"
              >
                <q-tooltip>{{ t('mailPage.addLabel') }}</q-tooltip>
                <q-menu anchor="bottom right" self="top right">
                  <q-list dense>
                    <q-item
                      v-for="l in summary?.labels ?? []"
                      :key="l.name"
                      v-close-popup
                      clickable
                      @click="applyLabel([...selected], l.name)"
                    >
                      <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ l.name }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="newLabel([...selected])">
                      <q-item-section avatar><q-icon name="new_label" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.newLabel') }}</q-item-section>
                    </q-item>
                  </q-list>
                </q-menu>
              </q-btn>
              <q-btn flat dense round size="sm" icon="close" :aria-label="t('mailPage.clearSel')" @click="clearSel">
                <q-tooltip>{{ t('mailPage.clearSel') }}</q-tooltip>
              </q-btn>
            </template>
            <template v-else>
              <q-select
                v-model="narrowView"
                class="ml-list__viewsel"
                dense
                borderless
                emit-value
                map-options
                :options="narrowOptions"
                :aria-label="t('mailPage.navAria')"
              />
              <q-btn-toggle
                v-if="view === 'inbox' || view === 'unread'"
                :model-value="view"
                dense
                no-caps
                unelevated
                toggle-color="primary"
                :options="segOptions"
                :aria-label="t('mailPage.view.inbox')"
                @update:model-value="setView"
              />
              <span v-if="label" class="ml-chip ml-chip--on">
                <q-icon name="label_outline" size="13px" aria-hidden="true" />{{ label }}
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="close"
                  :aria-label="t('mailPage.clearLabel')"
                  @click="setLabel('')"
                />
              </span>
              <span class="ml-sp" />
              <q-btn
                v-if="view !== 'sent' && view !== 'drafts' && view !== 'trash'"
                flat
                dense
                round
                size="sm"
                icon="done_all"
                :aria-label="t('mailPage.markAllRead')"
                :disable="acting"
                @click="markAllRead"
              >
                <q-tooltip>{{ t('mailPage.markAllRead') }}</q-tooltip>
              </q-btn>
              <span class="ml-hint ml-num">{{ t('mailPage.totalN', { n: total }) }}</span>
            </template>
          </div>
          <!-- 已删除 / 垃圾邮件：说明 + 清空 -->
          <div v-if="view === 'trash' || view === 'spam'" class="ml-list__bin">
            <q-icon :name="VIEW_ICON[view]" size="16px" aria-hidden="true" />
            <span class="ml-hint">{{ t(`mailPage.${view}Hint`) }}</span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              color="negative"
              :label="t(view === 'trash' ? 'mailPage.emptyTrash' : 'mailPage.emptySpam')"
              :disable="!total || acting"
              @click="emptyView"
            />
          </div>
        </div>

        <div
          ref="listBody"
          class="ml-list__body"
          :class="{ 'ml-list__body--sel': selected.size }"
          :aria-busy="listLoading"
          @scroll="onListScroll"
        >
          <q-linear-progress
            v-if="listLoading && !rows.length"
            indeterminate
            color="primary"
            class="ml-list__progress"
          />
          <AppStatePanel
            v-if="listError"
            dense
            variant="partial"
            :description="listError"
            :action-label="t('mailPage.retry')"
            action-icon="refresh"
            @action="loadList(true)"
          />
          <div v-if="!accounts.length && !rows.length && !listLoading" class="ml-empty">
            <q-icon name="alternate_email" size="32px" aria-hidden="true" />
            <p class="ml-empty__title">{{ t('mailPage.noAccountTitle') }}</p>
            <p class="ml-hint">{{ t('mailPage.noAccountDesc') }}</p>
            <q-btn
              unelevated
              no-caps
              color="primary"
              icon="add"
              :label="t('mailPage.addAccount')"
              @click="addAccount"
            />
          </div>
          <div v-else-if="!rows.length && !listLoading && !listError" class="ml-empty">
            <q-icon :name="keyword ? 'search_off' : 'drafts'" size="32px" aria-hidden="true" />
            <p class="ml-empty__title">{{ keyword ? t('mailPage.noMatch') : t(`mailPage.empty.${view}`) }}</p>
          </div>

          <template v-for="g in groups" :key="g.key">
            <div class="ml-group">{{ t(`mailPage.group.${g.key}`) }}</div>
            <div
              v-for="m in g.rows"
              :key="m.id"
              class="ml-msg"
              :class="{
                'ml-msg--unread': !m.seen,
                'ml-msg--on': m.id === selectedId,
                'ml-msg--sel': selected.has(m.id),
              }"
              @contextmenu.stop
            >
              <q-menu touch-position context-menu>
                <q-list dense class="ml-ctx">
                  <template v-if="selected.size > 1 && selected.has(m.id)">
                    <q-item-label header class="ml-hint">{{
                      t('mailPage.bulkContext', { n: selected.size })
                    }}</q-item-label>
                    <q-item
                      v-for="b in bulkButtons"
                      :key="b.key"
                      v-close-popup
                      clickable
                      :class="{ 'text-negative': b.danger }"
                      @click="bulk(b.key)"
                    >
                      <q-item-section avatar><q-icon :name="b.icon" size="18px" /></q-item-section>
                      <q-item-section>{{ b.label }}</q-item-section>
                    </q-item>
                    <q-separator />
                    <q-item v-if="view !== 'trash'" v-close-popup clickable @click="newLabel([...selected])">
                      <q-item-section avatar><q-icon name="new_label" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.addLabel') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="clearSel">
                      <q-item-section avatar><q-icon name="close" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.clearSel') }}</q-item-section>
                    </q-item>
                  </template>
                  <template v-else-if="m.trashed">
                    <q-item v-close-popup clickable @click="openMessage(m)">
                      <q-item-section avatar><q-icon name="open_in_new" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.openMessage') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="rowAction(m, 'restore')">
                      <q-item-section avatar><q-icon name="restore_from_trash" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.restore') }}</q-item-section>
                    </q-item>
                    <q-separator />
                    <q-item v-close-popup clickable class="text-negative" @click="rowAction(m, 'purge')">
                      <q-item-section avatar><q-icon name="delete_forever" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.purge') }}</q-item-section>
                    </q-item>
                  </template>
                  <template v-else-if="m.folder === 'drafts'">
                    <q-item v-close-popup clickable @click="openDraft(m)">
                      <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.editDraft') }}</q-item-section>
                    </q-item>
                    <q-separator />
                    <q-item v-close-popup clickable class="text-negative" @click="rowAction(m, 'trash')">
                      <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.delete') }}</q-item-section>
                    </q-item>
                  </template>
                  <template v-else>
                    <q-item v-close-popup clickable @click="openMessage(m)">
                      <q-item-section avatar><q-icon name="open_in_new" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.openMessage') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="composeForMessage(m, 'reply')">
                      <q-item-section avatar><q-icon name="reply" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.reply') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="composeForMessage(m, 'replyAll')">
                      <q-item-section avatar><q-icon name="reply_all" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.replyAll') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="composeForMessage(m, 'forward')">
                      <q-item-section avatar><q-icon name="forward" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.forward') }}</q-item-section>
                    </q-item>
                    <q-separator />
                    <q-item v-close-popup clickable @click="rowAction(m, m.seen ? 'unread' : 'read')">
                      <q-item-section avatar>
                        <q-icon :name="m.seen ? 'mark_email_unread' : 'drafts'" size="18px" />
                      </q-item-section>
                      <q-item-section>{{ m.seen ? t('mailPage.markUnread') : t('mailPage.markRead') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="toggleMessageFlag(m)">
                      <q-item-section avatar>
                        <q-icon :name="m.flagged ? 'star' : 'star_border'" size="18px" />
                      </q-item-section>
                      <q-item-section>{{ m.flagged ? t('mailPage.unflag') : t('mailPage.flag') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="toggleMessageArchive(m)">
                      <q-item-section avatar>
                        <q-icon :name="m.archived ? 'unarchive' : 'archive'" size="18px" />
                      </q-item-section>
                      <q-item-section>{{
                        m.archived ? t('mailPage.unarchive') : t('mailPage.archive')
                      }}</q-item-section>
                    </q-item>
                    <q-item v-if="!m.task_ref" v-close-popup clickable @click="toTaskFor(m)">
                      <q-item-section avatar><q-icon name="task_alt" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.toTask') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="newLabel([m.id])">
                      <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.addLabel') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="exportMessageEml(m)">
                      <q-item-section avatar><q-icon name="download" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.exportEml') }}</q-item-section>
                    </q-item>
                    <q-separator />
                    <q-item v-if="m.folder !== 'sent'" v-close-popup clickable @click="toggleMessageSpam(m)">
                      <q-item-section avatar>
                        <q-icon :name="m.spam ? 'report_off' : 'report'" size="18px" />
                      </q-item-section>
                      <q-item-section>{{ m.spam ? t('mailPage.notSpam') : t('mailPage.markSpam') }}</q-item-section>
                    </q-item>
                    <q-item
                      v-if="m.folder !== 'sent'"
                      v-close-popup
                      clickable
                      class="text-negative"
                      @click="blockMessageSender(m)"
                    >
                      <q-item-section avatar><q-icon name="block" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.blockSender') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable class="text-negative" @click="rowAction(m, 'trash')">
                      <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.delete') }}</q-item-section>
                    </q-item>
                  </template>
                </q-list>
              </q-menu>
              <span class="ml-av" :class="`ml-av--${avatarTone(counterpart(m))}`" aria-hidden="true">{{
                initial(counterpart(m))
              }}</span>
              <q-checkbox
                dense
                size="sm"
                class="ml-msg__ck"
                :model-value="selected.has(m.id)"
                :aria-label="t('mailPage.selectOne', { subject: m.subject || t('mailPage.noSubject') })"
                @update:model-value="toggleSel(m.id)"
              />
              <span class="ml-msg__acts">
                <q-btn
                  v-for="b in rowButtons(m)"
                  :key="b.key"
                  flat
                  dense
                  round
                  size="sm"
                  :icon="b.icon"
                  :aria-label="b.label"
                  @click="rowAction(m, b.key)"
                >
                  <q-tooltip>{{ b.label }}</q-tooltip>
                </q-btn>
              </span>
              <button
                type="button"
                class="ml-msg__open"
                :aria-current="m.id === selectedId ? 'true' : undefined"
                @click="openMessage(m)"
              >
                <span class="ml-msg__main">
                  <span class="ml-msg__top">
                    <span class="ml-msg__from">{{ listWho(m) }}</span>
                    <q-icon
                      v-if="m.flagged"
                      name="star"
                      size="14px"
                      class="ml-star"
                      :aria-label="t('mailPage.flagged')"
                    />
                    <span class="ml-msg__time ml-num">{{ listTime(m.received_at, now) }}</span>
                  </span>
                  <span class="ml-msg__subj">{{ m.subject || t('mailPage.noSubject') }}</span>
                  <span class="ml-msg__snip">{{ m.snippet }}</span>
                  <span
                    v-if="
                      m.has_attachments ||
                      m.task_ref ||
                      accounts.length > 1 ||
                      m.labels.length ||
                      m.send_at ||
                      isActionQuadrant(m.quadrant)
                    "
                    class="ml-msg__chips"
                  >
                    <span
                      v-if="isActionQuadrant(m.quadrant)"
                      class="ml-chip"
                      :class="`ml-chip--${m.quadrant?.toLowerCase()}`"
                      >{{ t(`mailPage.quadrant.${m.quadrant}`) }}</span
                    >
                    <span v-if="m.send_at" class="ml-chip ml-chip--on"
                      ><q-icon name="schedule_send" size="13px" aria-hidden="true" />{{
                        t('mailPage.scheduledChip', { at: fullTime(m.send_at) })
                      }}</span
                    >
                    <span v-for="l in m.labels" :key="l" class="ml-chip"
                      ><q-icon name="label_outline" size="13px" aria-hidden="true" />{{ l }}</span
                    >
                    <span v-if="m.has_attachments" class="ml-chip"
                      ><q-icon name="attach_file" size="13px" aria-hidden="true" />{{
                        t('mailPage.hasAttachments')
                      }}</span
                    >
                    <span v-if="m.task_ref" class="ml-chip">{{ t('mailPage.taskLinked') }}</span>
                    <span v-if="accounts.length > 1 && accountName(m.account_id)" class="ml-msg__acct">{{
                      accountName(m.account_id)
                    }}</span>
                  </span>
                </span>
              </button>
            </div>
          </template>
          <div v-if="loadingMore" class="ml-hint ml-list__more">{{ t('mailPage.loading') }}</div>
          <q-menu touch-position context-menu>
            <q-list dense class="ml-ctx">
              <q-item v-close-popup clickable @click="startCompose('new')">
                <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.compose') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="fetchNow()">
                <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.fetch') }}</q-item-section>
              </q-item>
              <q-item
                v-if="view !== 'sent' && view !== 'drafts' && view !== 'trash'"
                v-close-popup
                clickable
                @click="markAllRead"
              >
                <q-item-section avatar><q-icon name="done_all" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.markAllRead') }}</q-item-section>
              </q-item>
              <q-item v-if="rows.length" v-close-popup clickable @click="toggleAll">
                <q-item-section avatar><q-icon name="select_all" size="18px" /></q-item-section>
                <q-item-section>{{ selected.size ? t('mailPage.clearSel') : t('mailPage.selectAll') }}</q-item-section>
              </q-item>
              <q-separator />
              <q-item v-close-popup clickable @click="emlPicker?.click()">
                <q-item-section avatar><q-icon name="upload_file" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.importEml') }}</q-item-section>
              </q-item>
            </q-list>
          </q-menu>
        </div>
      </section>

      <!-- ============ 右：阅读 ============ -->
      <section class="ml-panel ml-read" :aria-label="t('mailPage.readAria')">
        <q-menu touch-position context-menu>
          <q-list dense class="ml-ctx">
            <template v-if="detail && !detail.message.trashed">
              <template v-if="detail.message.folder !== 'drafts'">
                <q-item v-close-popup clickable @click="startCompose('reply')">
                  <q-item-section avatar><q-icon name="reply" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.reply') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="startCompose('replyAll')">
                  <q-item-section avatar><q-icon name="reply_all" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.replyAll') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="startCompose('forward')">
                  <q-item-section avatar><q-icon name="forward" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.forward') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="aiDraftReply">
                  <q-item-section avatar><q-icon name="auto_fix_high" size="18px" /></q-item-section>
                  <q-item-section>{{ t('mailPage.aiDraftReply') }}</q-item-section>
                </q-item>
                <q-separator />
              </template>
              <q-item v-if="!detail.message.task_ref" v-close-popup clickable @click="toTask">
                <q-item-section avatar><q-icon name="task_alt" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.toTask') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="toSchedule">
                <q-item-section avatar><q-icon name="event" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.aiAddSchedule') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="markUnread">
                <q-item-section avatar><q-icon name="mark_email_unread" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.markUnread') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="toggleFlag">
                <q-item-section avatar>
                  <q-icon :name="detail.message.flagged ? 'star' : 'star_border'" size="18px" />
                </q-item-section>
                <q-item-section>{{
                  detail.message.flagged ? t('mailPage.unflag') : t('mailPage.flag')
                }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="toggleArchive">
                <q-item-section avatar>
                  <q-icon :name="detail.message.archived ? 'unarchive' : 'archive'" size="18px" />
                </q-item-section>
                <q-item-section>{{
                  detail.message.archived ? t('mailPage.unarchive') : t('mailPage.archive')
                }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="newLabel([detail.message.id])">
                <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.addLabel') }}</q-item-section>
              </q-item>
              <q-separator />
              <q-item v-close-popup clickable @click="saveSenderToContacts(detail.message.sender)">
                <q-item-section avatar><q-icon name="person_add_alt" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.saveToContacts') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="copyText(parseAddr(detail.message.sender).address)">
                <q-item-section avatar><q-icon name="content_copy" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.copySender') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="copyText(detail.message.subject)">
                <q-item-section avatar><q-icon name="title" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.copySubject') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="exportEml">
                <q-item-section avatar><q-icon name="download" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.exportEml') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="printMessage">
                <q-item-section avatar><q-icon name="print" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.print') }}</q-item-section>
              </q-item>
              <q-separator />
              <q-item v-close-popup clickable class="text-negative" @click="removeMessage">
                <q-item-section avatar><q-icon name="delete_outline" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.delete') }}</q-item-section>
              </q-item>
            </template>
            <template v-else-if="detail && detail.message.trashed">
              <q-item v-close-popup clickable @click="restoreMessage">
                <q-item-section avatar><q-icon name="restore_from_trash" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.restore') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable class="text-negative" @click="removeMessage">
                <q-item-section avatar><q-icon name="delete_forever" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.purge') }}</q-item-section>
              </q-item>
            </template>
            <template v-else>
              <q-item v-close-popup clickable @click="startCompose('new')">
                <q-item-section avatar><q-icon name="edit" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.compose') }}</q-item-section>
              </q-item>
              <q-item v-close-popup clickable @click="fetchNow()">
                <q-item-section avatar><q-icon name="sync" size="18px" /></q-item-section>
                <q-item-section>{{ t('mailPage.fetch') }}</q-item-section>
              </q-item>
            </template>
          </q-list>
        </q-menu>
        <div v-if="!detail" class="ml-empty ml-empty--read">
          <q-icon name="mark_email_read" size="36px" aria-hidden="true" />
          <p class="ml-hint">{{ detailLoading ? t('mailPage.loading') : t('mailPage.pickMessage') }}</p>
        </div>
        <template v-else>
          <header class="ml-read__head">
            <q-btn
              flat
              dense
              round
              icon="arrow_back"
              class="ml-read__back"
              :aria-label="t('mailPage.back')"
              @click="closeReader"
            />
            <h2 class="ml-read__subj">{{ detail.message.subject || t('mailPage.noSubject') }}</h2>
            <div class="ml-read__who">
              <span class="ml-av ml-av--lg" :class="`ml-av--${avatarTone(detail.message.sender)}`" aria-hidden="true">
                {{ initial(detail.message.sender) }}
              </span>
              <span class="ml-read__name">
                <b>{{ displayName(detail.message.sender) || t('mailPage.unknownSender') }}</b>
                <span class="ml-read__addr ml-num">{{ parseAddr(detail.message.sender).address }}</span>
                <q-btn
                  v-if="parseAddr(detail.message.sender).address"
                  flat
                  dense
                  round
                  size="xs"
                  icon="person_add_alt"
                  class="ml-read__save-contact"
                  :aria-label="t('mailPage.saveToContacts')"
                  @click="saveSenderToContacts(detail.message.sender)"
                >
                  <q-tooltip>{{ t('mailPage.saveToContacts') }}</q-tooltip>
                </q-btn>
              </span>
              <span class="ml-read__time ml-num">{{ fullTime(detail.message.received_at) }}</span>
              <span class="ml-read__to">
                <template v-if="detail.message.to">{{ t('mailPage.sentTo', { to: detail.message.to }) }}</template>
                <template v-if="detail.message.cc"> · {{ t('mailPage.ccTo', { cc: detail.message.cc }) }}</template>
                <template v-if="detail.message.bcc"> · {{ t('mailPage.bccTo', { bcc: detail.message.bcc }) }}</template>
                <template v-if="accountName(detail.message.account_id)">
                  · {{ accountName(detail.message.account_id) }}</template
                >
              </span>
            </div>
            <div v-if="detail.message.trashed || detail.message.labels.length" class="ml-read__labels">
              <span v-if="detail.message.trashed" class="ml-chip ml-chip--q1">
                <q-icon name="delete_outline" size="13px" aria-hidden="true" />{{ t('mailPage.inTrash') }}
              </span>
              <span v-for="l in detail.message.labels" :key="l" class="ml-chip">
                <q-icon name="label_outline" size="13px" aria-hidden="true" />{{ l }}
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  icon="close"
                  :aria-label="t('mailPage.removeLabel', { l })"
                  @click="removeLabel(detail.message, l)"
                />
              </span>
            </div>
            <!-- AI 分拣与快捷动作（09-邮件.md §3.3） -->
            <div v-if="detail.message.folder !== 'drafts' && !detail.message.trashed" class="ml-ai">
              <q-icon name="auto_awesome" size="16px" class="ml-ai__ic" aria-hidden="true" />
              <span v-if="activeQuadrant" class="ml-chip" :class="`ml-chip--${activeQuadrant.toLowerCase()}`">{{
                t(`mailPage.quadrant.${activeQuadrant}`)
              }}</span>
              <span v-if="triage?.reason" class="ml-ai__reason">{{ triage.reason }}</span>
              <span class="ml-sp" />
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                icon="auto_fix_high"
                :label="t('mailPage.aiDraftReply')"
                :loading="aiDrafting"
                :disable="acting || aiDrafting"
                @click="aiDraftReply"
              />
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                icon="event"
                :label="t('mailPage.aiAddSchedule')"
                :disable="acting"
                @click="toSchedule"
              />
            </div>
            <!-- 同一会话的往来（主题去掉 Re: / 回复: 后相同） -->
            <div v-if="thread.length > 1" class="ml-thread">
              <div class="ml-sect">{{ t('mailPage.threadN', { n: thread.length }) }}</div>
              <button
                v-for="m in thread"
                :key="m.id"
                type="button"
                class="ml-thread__it"
                :class="{ 'ml-thread__it--on': m.id === detail.message.id }"
                :aria-current="m.id === detail.message.id ? 'true' : undefined"
                @click="m.id !== detail.message.id && openMessage(m)"
              >
                <span class="ml-thread__who">{{ listWho(m) }}</span>
                <span class="ml-thread__snip">{{ m.snippet }}</span>
                <span class="ml-num ml-hint">{{ listTime(m.received_at, now) }}</span>
              </button>
            </div>
          </header>

          <div class="ml-read__body">
            <div class="ml-read__in">
              <MailHtmlView
                v-if="detail.body_html"
                :html="detail.body_html"
                :title="detail.message.subject"
                @update:show-images="readerShowImages = $event"
              />
              <div v-else class="ml-letter">{{ detail.body || t('mailPage.emptyBody') }}</div>

              <div v-if="attachments.length" class="ml-atts">
                <div v-for="a in attachments" :key="a.id" class="ml-att" @contextmenu.stop>
                  <q-menu touch-position context-menu>
                    <q-list dense class="ml-ctx">
                      <q-item v-close-popup clickable @click="openPreview(a)">
                        <q-item-section avatar><q-icon name="visibility" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.previewAtt') }}</q-item-section>
                      </q-item>
                      <q-item v-close-popup clickable @click="downloadAtt(a)">
                        <q-item-section avatar><q-icon name="download" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.download') }}</q-item-section>
                      </q-item>
                      <q-item v-if="!a.knowledge_doc_id" v-close-popup clickable @click="askClassification(a)">
                        <q-item-section avatar><q-icon name="library_add" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.toKnowledgeName', { name: a.filename }) }}</q-item-section>
                      </q-item>
                    </q-list>
                  </q-menu>
                  <span
                    class="ml-att__ic ml-num"
                    :class="`ml-att__ic--${fileBadge(a.filename, a.content_type).toLowerCase()}`"
                  >
                    {{ fileBadge(a.filename, a.content_type) }}
                  </span>
                  <button
                    type="button"
                    class="ml-att__n"
                    :aria-label="t('mailPage.previewName', { name: a.filename })"
                    @click="openPreview(a)"
                  >
                    <b :title="a.filename">{{ a.filename }}</b>
                    <span class="ml-num">{{ fileSize(a.size) }}</span>
                  </button>
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    icon="download"
                    :aria-label="t('mailPage.downloadName', { name: a.filename })"
                    @click="downloadAtt(a)"
                  />
                  <q-btn
                    flat
                    dense
                    round
                    size="sm"
                    :icon="a.knowledge_doc_id ? 'library_add_check' : 'library_add'"
                    :disable="!!a.knowledge_doc_id"
                    :aria-label="
                      a.knowledge_doc_id
                        ? t('mailPage.inKnowledge')
                        : t('mailPage.toKnowledgeName', { name: a.filename })
                    "
                    @click="askClassification(a)"
                  />
                </div>
              </div>
            </div>
          </div>

          <!-- 右侧悬浮竖向毛玻璃工具栏（顶层、纯图标、悬停左侧浮现功能说明） -->
          <aside class="ml-read__dock" role="toolbar" :aria-label="t('mailPage.more')">
            <template v-if="detail.message.trashed">
              <button
                type="button"
                class="ml-dock-btn ml-dock-btn--primary"
                :disabled="acting"
                :aria-label="t('mailPage.restore')"
                @click="restoreMessage"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <path
                    d="M4.5 7.5v8a1.5 1.5 0 0 0 1.5 1.5h8a1.5 1.5 0 0 0 1.5-1.5v-8M3.2 5.2h13.6M7.6 5.2V3.8a1 1 0 0 1 1-1h2.8a1 1 0 0 1 1 1v1.4"
                    stroke="currentColor"
                    stroke-width="1.65"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                  <path
                    d="M10 14V9.2m0 0L7.8 11.4M10 9.2l2.2 2.2"
                    stroke="currentColor"
                    stroke-width="1.65"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  t('mailPage.restore')
                }}</q-tooltip>
              </button>

              <div class="ml-dock-sep" role="separator" />

              <button
                type="button"
                class="ml-dock-btn ml-dock-btn--danger"
                :disabled="acting"
                :aria-label="t('mailPage.purge')"
                @click="removeMessage"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <path
                    d="M4.5 6.2v9.3A1.5 1.5 0 0 0 6 17h8a1.5 1.5 0 0 0 1.5-1.5V6.2M3.2 5.2h13.6M7.6 5.2V3.8a1 1 0 0 1 1-1h2.8a1 1 0 0 1 1 1v1.4M8.1 9.4l3.8 3.8m0-3.8l-3.8 3.8"
                    stroke="currentColor"
                    stroke-width="1.65"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  t('mailPage.purge')
                }}</q-tooltip>
              </button>
            </template>

            <template v-else>
              <template v-if="detail.message.folder !== 'drafts'">
                <button
                  type="button"
                  class="ml-dock-btn ml-dock-btn--primary"
                  :aria-label="t('mailPage.reply')"
                  @click="startCompose('reply')"
                >
                  <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                    <path
                      d="M8.2 5.2L3.6 9.5l4.6 4.3"
                      stroke="currentColor"
                      stroke-width="1.75"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    />
                    <path
                      d="M4.2 9.5h7.2a4.8 4.8 0 0 1 4.8 4.8v.5"
                      stroke="currentColor"
                      stroke-width="1.75"
                      stroke-linecap="round"
                    />
                  </svg>
                  <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                    t('mailPage.reply')
                  }}</q-tooltip>
                </button>

                <button
                  type="button"
                  class="ml-dock-btn"
                  :aria-label="t('mailPage.replyAll')"
                  @click="startCompose('replyAll')"
                >
                  <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                    <path
                      d="M6.4 5.5L2.3 9.5l4.1 4M10.1 5.2L5.8 9.5l4.3 4.3"
                      stroke="currentColor"
                      stroke-width="1.65"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    />
                    <path
                      d="M6.4 9.5h5.8a4.6 4.6 0 0 1 4.6 4.6v.6"
                      stroke="currentColor"
                      stroke-width="1.65"
                      stroke-linecap="round"
                    />
                  </svg>
                  <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                    t('mailPage.replyAll')
                  }}</q-tooltip>
                </button>

                <button
                  type="button"
                  class="ml-dock-btn"
                  :aria-label="t('mailPage.forward')"
                  @click="startCompose('forward')"
                >
                  <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                    <path
                      d="M11.8 5.2l4.6 4.3-4.6 4.3"
                      stroke="currentColor"
                      stroke-width="1.75"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    />
                    <path
                      d="M15.8 9.5H8.6a4.8 4.8 0 0 0-4.8 4.8v.5"
                      stroke="currentColor"
                      stroke-width="1.75"
                      stroke-linecap="round"
                    />
                  </svg>
                  <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                    t('mailPage.forward')
                  }}</q-tooltip>
                </button>

                <div class="ml-dock-sep" role="separator" />
              </template>

              <button
                type="button"
                class="ml-dock-btn"
                :class="{ 'ml-dock-btn--linked': !!detail.message.task_ref }"
                :disabled="!!detail.message.task_ref || acting"
                :aria-label="detail.message.task_ref ? t('mailPage.taskLinked') : t('mailPage.toTask')"
                @click="toTask"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <circle cx="10" cy="10" r="6.8" stroke="currentColor" stroke-width="1.65" />
                  <path
                    d="M7.1 10.1l2 2 3.9-4"
                    stroke="currentColor"
                    stroke-width="1.75"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  detail.message.task_ref ? t('mailPage.taskLinked') : t('mailPage.toTask')
                }}</q-tooltip>
              </button>

              <button
                type="button"
                class="ml-dock-btn"
                :class="{ 'ml-dock-btn--star': detail.message.flagged }"
                :aria-pressed="detail.message.flagged"
                :aria-label="detail.message.flagged ? t('mailPage.unflag') : t('mailPage.flag')"
                @click="toggleFlag"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <path
                    d="M10 2.9l2.15 4.36 4.81.7-3.48 3.39.82 4.79L10 13.88l-4.3 2.26.82-4.79L3.04 7.96l4.81-.7L10 2.9z"
                    :fill="detail.message.flagged ? 'currentColor' : 'none'"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  detail.message.flagged ? t('mailPage.unflag') : t('mailPage.flag')
                }}</q-tooltip>
              </button>

              <button
                type="button"
                class="ml-dock-btn"
                :class="{ 'ml-dock-btn--on': detail.message.archived }"
                :aria-pressed="detail.message.archived"
                :aria-label="detail.message.archived ? t('mailPage.unarchive') : t('mailPage.archive')"
                @click="toggleArchive"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <rect x="3" y="3.6" width="14" height="3.2" rx="1" stroke="currentColor" stroke-width="1.6" />
                  <path
                    d="M4.3 6.8v8.1a1.5 1.5 0 0 0 1.5 1.5h8.4a1.5 1.5 0 0 0 1.5-1.5V6.8"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linecap="round"
                  />
                  <path
                    :d="detail.message.archived ? 'M10 13.8V9.4m0 0L8 11.4m2-2l2 2' : 'M10 9.2v4.4m0 0l-2-2m2 2l2-2'"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  detail.message.archived ? t('mailPage.unarchive') : t('mailPage.archive')
                }}</q-tooltip>
              </button>

              <button
                v-if="detail.message.folder !== 'drafts' && detail.message.folder !== 'sent'"
                type="button"
                class="ml-dock-btn"
                :class="{ 'ml-dock-btn--warn': detail.message.spam }"
                :aria-pressed="detail.message.spam"
                :aria-label="detail.message.spam ? t('mailPage.notSpam') : t('mailPage.markSpam')"
                @click="toggleSpam"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <path
                    d="M7.2 3.2h5.6l4 4v5.6l-4 4H7.2l-4-4V7.2l4-4z"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linejoin="round"
                  />
                  <path
                    v-if="!detail.message.spam"
                    d="M10 6.7v3.9m0 2.7h.01"
                    stroke="currentColor"
                    stroke-width="1.8"
                    stroke-linecap="round"
                  />
                  <path
                    v-else
                    d="M7.3 10.2l1.8 1.8 3.6-3.7"
                    stroke="currentColor"
                    stroke-width="1.75"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  detail.message.spam ? t('mailPage.notSpam') : t('mailPage.markSpam')
                }}</q-tooltip>
              </button>

              <button type="button" class="ml-dock-btn" :aria-label="t('mailPage.more')">
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <circle cx="5.2" cy="10" r="1.4" fill="currentColor" />
                  <circle cx="10" cy="10" r="1.4" fill="currentColor" />
                  <circle cx="14.8" cy="10" r="1.4" fill="currentColor" />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  t('mailPage.more')
                }}</q-tooltip>
                <q-menu anchor="center left" self="center right" :offset="[10, 0]">
                  <q-list dense class="ml-ctx">
                    <q-item v-close-popup clickable @click="markUnread">
                      <q-item-section avatar><q-icon name="mark_email_unread" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.markUnread') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="exportEml">
                      <q-item-section avatar><q-icon name="download" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.exportEml') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="newLabel([detail.message.id])">
                      <q-item-section avatar><q-icon name="label_outline" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.addLabel') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="printMessage">
                      <q-item-section avatar><q-icon name="print" size="18px" /></q-item-section>
                      <q-item-section>{{ t('mailPage.print') }}</q-item-section>
                    </q-item>
                    <template v-if="detail.message.folder !== 'sent' && detail.message.folder !== 'drafts'">
                      <q-separator />
                      <q-item v-close-popup clickable class="text-negative" @click="blockCurrent">
                        <q-item-section avatar><q-icon name="block" size="18px" /></q-item-section>
                        <q-item-section>{{ t('mailPage.blockSender') }}</q-item-section>
                      </q-item>
                    </template>
                  </q-list>
                </q-menu>
              </button>

              <div class="ml-dock-sep" role="separator" />

              <button
                type="button"
                class="ml-dock-btn ml-dock-btn--danger"
                :aria-label="t('mailPage.delete')"
                @click="removeMessage"
              >
                <svg class="ml-svg-ic" width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
                  <path
                    d="M4.8 6h10.4l-.7 9.6a1.5 1.5 0 0 1-1.5 1.4H7a1.5 1.5 0 0 1-1.5-1.4L4.8 6zM3.4 5.2h13.2M7.6 5.2V3.8a1 1 0 0 1 1-1h2.8a1 1 0 0 1 1 1v1.4M8.4 8.8v5M11.6 8.8v5"
                    stroke="currentColor"
                    stroke-width="1.6"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
                <q-tooltip anchor="center left" self="center right" :offset="[10, 0]">{{
                  t('mailPage.delete')
                }}</q-tooltip>
              </button>
            </template>
          </aside>
        </template>

        <MailComposer
          v-if="compose"
          :key="composeKey"
          :seed="compose"
          :accounts="accounts"
          :default-account-id="accountFilter"
          @close="compose = null"
          @changed="onComposeChanged"
        />
      </section>
    </template>

    <MailAccountWizard v-model="wizardOpen" :account="wizardAccount" @saved="onAccountSaved" />
    <MailContactsDialog v-model="contactsOpen" :seed-contact="contactsSeed" @compose="composeToContact" />
    <MailSettingsDialog
      v-model="settingsOpen"
      :accounts="accounts"
      :initial-account-id="settingsAccount"
      @saved="refreshAll"
    />

    <AppDialog v-model="previewOpen" size="xl" position="standard" :title="preview?.att.filename ?? ''">
      <div class="ml-pv" aria-live="polite">
        <q-inner-loading :showing="previewLoading" />
        <template v-if="preview">
          <img v-if="preview.kind === 'image'" class="ml-pv__img" :src="preview.url" :alt="preview.att.filename" />
          <iframe
            v-else-if="preview.kind === 'pdf'"
            class="ml-pv__frame"
            :src="preview.url"
            :title="preview.att.filename"
          />
          <!-- 空 sandbox：附件里的脚本、表单、跳转一律不动 -->
          <iframe
            v-else-if="preview.kind === 'html'"
            class="ml-pv__frame ml-pv__frame--paper"
            sandbox=""
            :srcdoc="preview.html"
            :title="preview.att.filename"
          />
          <pre v-else-if="preview.kind === 'text'" class="ml-pv__text">{{ preview.text }}</pre>
          <p v-else class="ml-hint">{{ t('mailPage.previewNone') }}</p>
        </template>
      </div>
      <template #actions>
        <q-btn
          v-if="preview"
          unelevated
          no-caps
          color="primary"
          icon="download"
          :label="t('mailPage.download')"
          @click="downloadAtt(preview.att)"
        />
      </template>
    </AppDialog>

    <AppDialog v-model="classificationOpen" persistent size="sm" :title="t('mailPage.classifyTitle')">
      <q-option-group v-model="classification" :options="classificationOptions" color="primary" type="radio" />
      <template #actions>
        <q-btn flat no-caps :label="t('mailPage.cancel')" @click="classificationOpen = false" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('mailPage.classifyConfirm')"
          :loading="acting"
          @click="doToKnowledge"
        />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import { useRoute } from 'vue-router';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import { confirm } from '../composables/useAppConfirm';
import { isForbiddenApiError } from '../utils/kratosError';
import {
  attachmentToKnowledge,
  blockSender,
  classifyMailMessage,
  createEvent,
  deleteMailAccount,
  downloadMailAttachment,
  exportMailEml,
  fetchMailAttachment,
  generateMailReplyDraft,
  getMailboxSummary,
  getMailMessage,
  importMailEml,
  listMailAccounts,
  listMailAttachments,
  listMailMessages,
  listMailThread,
  markAllMailRead,
  mailToTask,
  markMailMessages,
  purgeMailMessages,
  syncMailAccount,
  syncMailContacts,
  testMailAccount,
} from '../features/office/api';
import type {
  MailAccountRow,
  MailAttachmentRow,
  MailboxSummaryRow,
  MailMessageRow,
  MailTriageResult,
  MailView,
} from '../features/office/types';
import MailAccountWizard from '../features/mail/components/MailAccountWizard.vue';
import MailComposer from '../features/mail/components/MailComposer.vue';
import MailContactsDialog from '../features/mail/components/MailContactsDialog.vue';
import MailHtmlView from '../features/mail/components/MailHtmlView.vue';
import MailSettingsDialog from '../features/mail/components/MailSettingsDialog.vue';
import { prompt } from '../composables/useAppPrompt';
import {
  accountAddress,
  accountSubLabel,
  attachmentSrcdoc,
  avatarTone,
  displayName,
  fileBadge,
  fileSize,
  fullTime,
  groupByDate,
  initial,
  listTime,
  parseAddr,
  previewKind,
  splitAddrs,
  type AttachmentPreviewKind,
  type ComposeKind,
  type ComposeSeed,
} from '../features/mail/model';
import { setQuickMailSummary } from '../features/office/useQuickMail';

const { t } = useI18n();
const $q = useQuasar();
const route = useRoute();

const VIEWS: MailView[] = [
  'inbox',
  'action',
  'flagged',
  'task',
  'attachments',
  'sent',
  'drafts',
  'archived',
  'spam',
  'trash',
];
const VIEW_ICON: Record<MailView, string> = {
  inbox: 'inbox',
  unread: 'mark_email_unread',
  action: 'bolt',
  flagged: 'star_border',
  task: 'task_alt',
  attachments: 'attach_file',
  sent: 'send',
  drafts: 'drafts',
  archived: 'archive',
  spam: 'report',
  trash: 'delete_outline',
};
const PAGE = 50;

const accounts = ref<MailAccountRow[]>([]);
const summary = ref<MailboxSummaryRow | null>(null);
const view = ref<MailView>('inbox');
const accountFilter = ref('');
const keyword = ref('');
const rows = ref<MailMessageRow[]>([]);
const total = ref(0);
const page = ref(1);
const listLoading = ref(false);
const loadingMore = ref(false);
const listError = ref('');
const forbidden = ref(false);
const refreshing = ref(false);
const now = ref(new Date());

// ---------- 加载 ----------

async function loadAccounts() {
  accounts.value = await listMailAccounts();
}

async function loadSummary() {
  try {
    summary.value = await getMailboxSummary();
    setQuickMailSummary(summary.value);
  } catch {
    summary.value = null;
  }
}

let listSeq = 0;
async function loadList(reset: boolean) {
  const seq = ++listSeq;
  if (reset) {
    page.value = 1;
    listLoading.value = true;
  } else {
    loadingMore.value = true;
  }
  listError.value = '';
  try {
    const res = await listMailMessages({
      view: view.value,
      label: label.value,
      accountId: accountFilter.value,
      keyword: keyword.value.trim(),
      page: page.value,
      pageSize: PAGE,
    });
    if (seq !== listSeq) return;
    if (reset) selected.value = new Set();
    rows.value = reset ? res.items : [...rows.value, ...res.items];
    total.value = res.total;
    now.value = new Date();
  } catch (e) {
    if (seq !== listSeq) return;
    forbidden.value = isForbiddenApiError(e);
    listError.value = e instanceof Error ? e.message : String(e);
  } finally {
    if (seq === listSeq) {
      listLoading.value = false;
      loadingMore.value = false;
    }
  }
}

async function refreshAll() {
  refreshing.value = true;
  try {
    await Promise.all([loadAccounts().catch(() => undefined), loadSummary(), loadList(true)]);
  } finally {
    refreshing.value = false;
  }
}

function onListScroll(ev: Event) {
  const el = ev.target as HTMLElement;
  if (loadingMore.value || listLoading.value || rows.value.length >= total.value) return;
  if (el.scrollTop + el.clientHeight > el.scrollHeight - 240) {
    page.value += 1;
    void loadList(false);
  }
}

let searchTimer: ReturnType<typeof setTimeout> | undefined;
watch(keyword, () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => void loadList(true), 300);
});

// 新信由后台 IDLE 同步进库；页面开着时每分钟刷新一次计数和第一页（只在页面可见、没在搜索时）。
let pollTimer: ReturnType<typeof setInterval> | undefined;
onMounted(() => {
  void refreshAll();
  // ?message=<id>：从侧栏快捷邮件 / 任务「来自邮件」跳过来，直接打开那封信
  const linked = route.query.message;
  if (typeof linked === 'string' && linked)
    void openMessage({ id: linked, folder: 'inbox', has_attachments: true } as MailMessageRow);
  if (route.query.compose === '1') startCompose('new');
  pollTimer = setInterval(() => {
    if (document.visibilityState !== 'visible' || keyword.value || page.value > 1 || selected.value.size) return;
    void loadSummary();
    void loadList(true);
  }, 60_000);
});
watch(
  () => route.query.message,
  (linked) => {
    if (typeof linked === 'string' && linked && linked !== selectedId.value) {
      void openMessage({ id: linked, folder: 'inbox', has_attachments: true } as MailMessageRow);
    }
  },
);
watch(
  () => route.query.compose,
  (flag) => {
    if (flag === '1') startCompose('new');
  },
);
onBeforeUnmount(() => {
  clearInterval(pollTimer);
  clearTimeout(searchTimer);
});

// ---------- 视图 / 账户 ----------

function setView(v: MailView) {
  view.value = v;
  label.value = '';
  void loadList(true);
}

// ---------- 标签 ----------

const label = ref('');

function setLabel(name: string) {
  label.value = label.value === name ? '' : name;
  if (label.value) {
    view.value = 'inbox';
  }
  void loadList(true);
}

async function applyLabel(ids: string[], name: string) {
  if (!ids.length) return;
  try {
    await markMailMessages(ids, { addLabel: name });
    for (const id of ids) {
      const r = rows.value.find((x) => x.id === id);
      const cur = r?.labels ?? detail.value?.message.labels ?? [];
      if (!cur.includes(name)) patchRow(id, { labels: [...cur, name] });
    }
    clearSel();
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

async function newLabel(ids: string[]) {
  const name = await prompt({
    title: t('mailPage.newLabel'),
    label: t('mailPage.labelName'),
    placeholder: t('mailPage.labelPlaceholder'),
    required: true,
    confirmLabel: t('mailPage.addLabel'),
  });
  const v = name?.trim() ?? '';
  if (!v) return;
  if (v.length > 20 || /[,，]/.test(v)) {
    $q.notify({ type: 'warning', message: t('mailPage.labelInvalid') });
    return;
  }
  await applyLabel(ids, v);
}

async function removeLabel(m: MailMessageRow, name: string) {
  try {
    await markMailMessages([m.id], { removeLabel: name });
    patchRow(m.id, { labels: m.labels.filter((x) => x !== name) });
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

// ---------- 全部已读 / 拒收 / 打印 / 设置 ----------

async function markAllRead() {
  await markViewReadFor(view.value, accountFilter.value, label.value);
}

async function markViewReadFor(v: MailView, acctId: string, lbl: string) {
  acting.value = true;
  try {
    const n = await markAllMailRead(v, acctId, lbl);
    if (v === view.value && acctId === accountFilter.value && lbl === label.value) {
      for (const r of rows.value) r.seen = true;
    }
    $q.notify({ message: t('mailPage.markedAllRead', { n }) });
    void loadSummary();
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

async function emptySpecificView(v: 'trash' | 'spam') {
  if (view.value !== v) setView(v);
  const ok = await confirm({
    title: t('mailPage.emptyViewTitle', { view: t(`mailPage.view.${v}`) }),
    message: t('mailPage.emptyViewBody', { view: t(`mailPage.view.${v}`), n: viewCount(v) || total.value }),
    tone: 'danger',
    confirmLabel: t(v === 'trash' ? 'mailPage.emptyTrash' : 'mailPage.emptySpam'),
  });
  if (!ok) return;
  acting.value = true;
  try {
    const n = await purgeMailMessages(v);
    $q.notify({ message: t('mailPage.purged', { n }) });
    closeReader();
    await Promise.all([loadSummary(), loadList(true)]);
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

function composeWithAccount(a: MailAccountRow) {
  accountFilter.value = a.id;
  startCompose('new');
}

async function composeForMessage(m: MailMessageRow, kind: Exclude<ComposeKind, 'new' | 'draft'>) {
  try {
    const [d, atts] = await Promise.all([
      getMailMessage(m.id),
      kind === 'forward' && m.has_attachments ? listMailAttachments(m.id) : Promise.resolve([]),
    ]);
    composeKey.value += 1;
    compose.value = { kind, message: d.message, body: d.body, carried: atts };
  } catch (e) {
    fail(e);
  }
}

async function toggleMessageFlag(m: MailMessageRow) {
  const flagged = !m.flagged;
  patchRow(m.id, { flagged });
  try {
    await markMailMessages([m.id], { flagged });
    void loadSummary();
  } catch (e) {
    patchRow(m.id, { flagged: !flagged });
    fail(e);
  }
}

async function toggleMessageArchive(m: MailMessageRow) {
  const archived = !m.archived;
  try {
    await markMailMessages([m.id], { archived });
    $q.notify({ message: archived ? t('mailPage.archived') : t('mailPage.unarchived') });
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

async function toggleMessageSpam(m: MailMessageRow) {
  const spam = !m.spam;
  try {
    await markMailMessages([m.id], { spam });
    $q.notify({ message: spam ? t('mailPage.markedSpam') : t('mailPage.markedNotSpam') });
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

async function blockMessageSender(m: MailMessageRow) {
  const addr = parseAddr(m.sender).address;
  const ok = await confirm({
    title: t('mailPage.blockTitle'),
    message: t('mailPage.blockBody', { addr }),
    tone: 'danger',
    confirmLabel: t('mailPage.blockSender'),
  });
  if (!ok) return;
  try {
    const n = await blockSender(addr);
    $q.notify({ message: t('mailPage.blocked', { addr, n }) });
    await refreshAll();
  } catch (e) {
    fail(e);
  }
}

async function toTaskFor(m: MailMessageRow) {
  acting.value = true;
  try {
    const taskRef = await mailToTask(m.id, '');
    patchRow(m.id, { task_ref: taskRef });
    $q.notify({ type: 'positive', message: t('mailPage.toTaskDone') });
    void loadSummary();
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

async function exportMessageEml(m: MailMessageRow) {
  try {
    await exportMailEml(m);
  } catch (e) {
    fail(e);
  }
}

async function copyText(val: string) {
  if (!val) return;
  try {
    await navigator.clipboard.writeText(val);
    $q.notify({ message: t('mailPage.copied') });
  } catch (e) {
    fail(e);
  }
}

async function blockCurrent() {
  const m = detail.value?.message;
  if (!m) return;
  const addr = parseAddr(m.sender).address;
  const ok = await confirm({
    title: t('mailPage.blockTitle'),
    message: t('mailPage.blockBody', { addr }),
    tone: 'danger',
    confirmLabel: t('mailPage.blockSender'),
  });
  if (!ok) return;
  try {
    const n = await blockSender(addr);
    $q.notify({ message: t('mailPage.blocked', { addr, n }) });
    await refreshAll();
  } catch (e) {
    fail(e);
  }
}

/** 打印：新开一个只有这封信的页面（加 CSP，纯文本或清洗过的 HTML）交给浏览器打印。 */
function printMessage() {
  const d = detail.value;
  if (!d) return;
  const w = window.open('', '_blank', 'noopener=no,width=820,height=900');
  if (!w) return;
  const esc = (x: string) =>
    x.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!);
  const imgCsp = readerShowImages.value ? 'img-src data: https: http:' : 'img-src data:';
  const csp = `default-src 'none'; style-src 'unsafe-inline'; ${imgCsp}; font-src data:`;
  const head = [
    `<h2>${esc(d.message.subject || t('mailPage.noSubject'))}</h2>`,
    `<p>${esc(d.message.sender)}<br>${esc(fullTime(d.message.received_at))}</p>`,
    d.message.to ? `<p>${esc(t('mailPage.sentTo', { to: d.message.to }))}</p>` : '',
  ].join('');
  const rawHtml = readerShowImages.value ? d.body_html.replace(/data-mail-src=/g, 'src=') : d.body_html;
  const body = rawHtml || `<pre style="white-space:pre-wrap;font:inherit">${esc(d.body)}</pre>`;
  w.document.write(
    `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><title>${esc(d.message.subject)}</title><body>${head}<hr>${body}</body>`,
  );
  w.document.close();
  w.focus();
  w.print();
}

const settingsOpen = ref(false);
const settingsAccount = ref('');
function openSettings(id: string) {
  settingsAccount.value = id || accountFilter.value;
  settingsOpen.value = true;
}

const contactsOpen = ref(false);
const contactsSeed = ref<{ name: string; address: string } | null>(null);
function openContacts(seed: { name: string; address: string } | null) {
  contactsSeed.value = seed;
  contactsOpen.value = true;
}

function saveSenderToContacts(rawSender: string) {
  const parsed = parseAddr(rawSender);
  if (!parsed.address) return;
  openContacts({ name: parsed.name || displayName(rawSender), address: parsed.address });
}

function composeToContact(formattedAddr: string) {
  composeKey.value += 1;
  compose.value = { kind: 'new', initialTo: formattedAddr };
}

async function syncAccountContacts(a: MailAccountRow) {
  try {
    const r = await syncMailContacts(a.id);
    $q.notify({
      type: r.imported_count > 0 ? 'positive' : 'info',
      message:
        r.imported_count > 0
          ? t('mailPage.syncContactsDone', {
              n: r.imported_count,
              dav: r.carddav_count,
              sent: r.imap_sent_count,
            })
          : t('mailPage.syncContactsNone'),
    });
  } catch (e) {
    fail(e);
  }
}

// ---------- 会话 ----------

const thread = ref<MailMessageRow[]>([]);
const acctMenuOpen = ref(false);

const activeAccount = computed(() =>
  accountFilter.value ? (accounts.value.find((a) => a.id === accountFilter.value) ?? null) : null,
);

const hasBadAccount = computed(() =>
  accounts.value.some((a) => a.status === 'auth_failed' || a.status === 'unreachable'),
);

const activeInboxUnread = computed(() => {
  const s = summary.value;
  if (!s) return 0;
  return accountFilter.value ? (s.accounts[accountFilter.value] ?? 0) : s.inbox_unread;
});

function selectAccount(id: string) {
  acctMenuOpen.value = false;
  if (accountFilter.value === id) return;
  accountFilter.value = id;
  void loadList(true);
}

function viewCount(v: MailView): number {
  const s = summary.value;
  if (!s) return 0;
  if (accountFilter.value) {
    return v === 'inbox' || v === 'unread' ? (s.accounts[accountFilter.value] ?? 0) : 0;
  }
  return {
    inbox: s.inbox_unread,
    unread: s.inbox_unread,
    action: s.action_needed,
    flagged: s.flagged,
    task: s.task,
    attachments: s.attachments,
    sent: 0,
    drafts: s.drafts,
    archived: 0,
    spam: s.spam_unread,
    trash: 0,
  }[v];
}

function isActionQuadrant(q?: string): boolean {
  return q === 'Q1' || q === 'Q2' || q === 'Q3';
}

const segOptions = computed(() => [
  { value: 'inbox', label: t('mailPage.segAll') },
  {
    value: 'unread',
    label: activeInboxUnread.value ? t('mailPage.segUnreadN', { n: activeInboxUnread.value }) : t('mailPage.segUnread'),
  },
]);

// 窄屏（左栏收起）时，视图改成列表头上的下拉
const narrowOptions = computed(() => [
  ...VIEWS.map((v) => ({ value: `view:${v}`, label: t(`mailPage.view.${v}`) })),
  { value: 'acct:', label: t('mailPage.allAccounts') },
  ...accounts.value.map((a) => ({ value: `acct:${a.id}`, label: accountAddress(a) })),
]);
const narrowView = computed({
  get: () =>
    accountFilter.value ? `acct:${accountFilter.value}` : `view:${view.value === 'unread' ? 'inbox' : view.value}`,
  set: (v: string) => (v.startsWith('acct:') ? selectAccount(v.slice(5)) : setView(v.slice(5) as MailView)),
});

function dotOf(a: MailAccountRow): string {
  if (a.status === 'ok') return 'ok';
  if (a.status === 'auth_failed' || a.status === 'unreachable') return 'bad';
  return 'unknown';
}

function accountName(id: string): string {
  const a = accounts.value.find((x) => x.id === id);
  return a ? accountAddress(a) : '';
}

const groups = computed(() => groupByDate(rows.value, now.value));

/** 列表里那一位：收件箱看发件人，已发送 / 草稿看收件人。 */
function counterpart(m: MailMessageRow): string {
  return m.folder === 'sent' || m.folder === 'drafts' ? (splitAddrs(m.to)[0] ?? '') : m.sender;
}

function listWho(m: MailMessageRow): string {
  if (m.folder === 'drafts')
    return m.to ? t('mailPage.draftTo', { to: displayName(counterpart(m)) }) : t('mailPage.draftNoTo');
  if (m.folder === 'sent') return t('mailPage.sentToShort', { to: displayName(counterpart(m)) });
  return displayName(m.sender) || t('mailPage.unknownSender');
}

// ---------- 阅读 ----------

const selectedId = ref('');
const detail = ref<{ message: MailMessageRow; body: string; body_html: string } | null>(null);
const detailLoading = ref(false);
const attachments = ref<MailAttachmentRow[]>([]);
const acting = ref(false);
const readerShowImages = ref(false);
const triage = ref<MailTriageResult | null>(null);
const aiDrafting = ref(false);

const activeQuadrant = computed(() => {
  const q = triage.value?.quadrant || detail.value?.message.quadrant || '';
  return ['Q1', 'Q2', 'Q3', 'Q4'].includes(q) ? q : '';
});

function patchRow(id: string, patch: Partial<MailMessageRow>) {
  const r = rows.value.find((x) => x.id === id);
  if (r) Object.assign(r, patch);
  if (detail.value?.message.id === id) Object.assign(detail.value.message, patch);
}

async function openMessage(m: MailMessageRow) {
  if (m.folder === 'drafts') {
    await openDraft(m);
    return;
  }
  selectedId.value = m.id;
  detailLoading.value = true;
  detail.value = null;
  attachments.value = [];
  try {
    const [d, atts] = await Promise.all([
      getMailMessage(m.id),
      m.has_attachments ? listMailAttachments(m.id) : Promise.resolve([]),
    ]);
    if (selectedId.value !== m.id) return;
    detail.value = d;
    attachments.value = atts;
    readerShowImages.value = false;
    triage.value = null;
    thread.value = [];
    void listMailThread(m.id)
      .then((list) => {
        if (selectedId.value === m.id) thread.value = list;
      })
      .catch(() => undefined);
    if (d.message.folder !== 'drafts' && !d.message.trashed) {
      void classifyMailMessage(m.id)
        .then((res) => {
          if (selectedId.value === m.id) triage.value = res;
        })
        .catch(() => undefined);
    }
    if (!d.message.seen) {
      patchRow(m.id, { seen: true });
      if (summary.value) {
        if (d.message.spam) {
          summary.value.spam_unread = Math.max(0, summary.value.spam_unread - 1);
        } else if (d.message.folder === 'inbox' && !d.message.archived) {
          summary.value.inbox_unread = Math.max(0, summary.value.inbox_unread - 1);
          const acc = summary.value.accounts[d.message.account_id];
          if (acc) summary.value.accounts[d.message.account_id] = acc - 1;
        }
      }
      void markMailMessages([m.id], { seen: true }).catch(() => {
        patchRow(m.id, { seen: false });
        void loadSummary();
      });
    }
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    detailLoading.value = false;
  }
}

function closeReader() {
  selectedId.value = '';
  detail.value = null;
}

async function toggleFlag() {
  const m = detail.value?.message;
  if (!m) return;
  const flagged = !m.flagged;
  patchRow(m.id, { flagged });
  try {
    await markMailMessages([m.id], { flagged });
    void loadSummary();
  } catch (e) {
    patchRow(m.id, { flagged: !flagged });
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

async function toggleArchive() {
  const m = detail.value?.message;
  if (!m) return;
  const archived = !m.archived;
  try {
    await markMailMessages([m.id], { archived });
    $q.notify({ message: archived ? t('mailPage.archived') : t('mailPage.unarchived') });
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

async function markUnread() {
  const m = detail.value?.message;
  if (!m) return;
  try {
    await markMailMessages([m.id], { seen: false });
    patchRow(m.id, { seen: false });
    closeReader();
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

/** 归档 / 删除后从列表拿掉；拿掉的正是在读的那封时，顺手打开下一封（批量时只关掉阅读）。 */
function nextAfterRemove(id: string, openNext = true) {
  const i = rows.value.findIndex((x) => x.id === id);
  if (i >= 0) {
    rows.value.splice(i, 1);
    total.value = Math.max(0, total.value - 1);
  }
  if (id !== selectedId.value) return;
  const next = openNext ? (rows.value[i] ?? rows.value[i - 1]) : undefined;
  if (next) void openMessage(next);
  else closeReader();
}

function fail(e: unknown) {
  $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
}

/** 删除：先进「已删除」（可撤销、可恢复）；已经在「已删除」里的才彻底删。 */
async function removeMessage() {
  const m = detail.value?.message;
  if (!m) return;
  if (!m.trashed) {
    await moveToTrash([m.id]);
    return;
  }
  const ok = await confirm({
    title: t('mailPage.purgeTitle'),
    message: t('mailPage.purgeBody', { subject: m.subject || t('mailPage.noSubject') }),
    tone: 'danger',
    confirmLabel: t('mailPage.purge'),
  });
  if (!ok) return;
  try {
    await purgeMailMessages('trash', [m.id]);
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

/** 移到「已删除」：从当前列表拿掉，给一个「撤销」。 */
async function moveToTrash(ids: string[]) {
  try {
    await markMailMessages(ids, { trashed: true });
  } catch (e) {
    fail(e);
    return;
  }
  for (const id of ids) nextAfterRemove(id, ids.length === 1);
  void loadSummary();
  $q.notify({
    message: ids.length === 1 ? t('mailPage.movedToTrash') : t('mailPage.movedToTrashN', { n: ids.length }),
    actions: [
      {
        label: t('mailPage.undo'),
        color: 'primary',
        handler: () => void markMailMessages(ids, { trashed: false }).then(() => refreshAll(), fail),
      },
    ],
  });
}

async function restoreMessage() {
  const m = detail.value?.message;
  if (!m) return;
  try {
    await markMailMessages([m.id], { trashed: false });
    $q.notify({ type: 'positive', message: t('mailPage.restored') });
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

/** 标为 / 移出垃圾邮件（只改这里的分类，不动邮箱服务器）。 */
async function toggleSpam() {
  const m = detail.value?.message;
  if (!m) return;
  const spam = !m.spam;
  try {
    await markMailMessages([m.id], { spam });
    $q.notify({ message: spam ? t('mailPage.markedSpam') : t('mailPage.markedNotSpam') });
    nextAfterRemove(m.id);
    void loadSummary();
  } catch (e) {
    fail(e);
  }
}

// ---------- 多选与批量操作（126 / Gmail 都有：勾几封一起删、标已读、归档、举报） ----------

const selected = ref<Set<string>>(new Set());

function toggleSel(id: string) {
  const next = new Set(selected.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selected.value = next;
}

function clearSel() {
  selected.value = new Set();
}

/** 全选复选框：全选中 true、部分 null（半选）、没选 false。 */
const allState = computed(() =>
  !selected.value.size ? false : selected.value.size >= rows.value.length ? true : null,
);

function toggleAll() {
  selected.value = selected.value.size ? new Set() : new Set(rows.value.map((r) => r.id));
}

type BulkKey = 'read' | 'unread' | 'flag' | 'archive' | 'spam' | 'notSpam' | 'trash' | 'restore' | 'purge';
type IconAction = { key: BulkKey; icon: string; label: string; danger?: boolean };

const bulkButtons = computed<IconAction[]>(() => {
  const b = (key: BulkKey, icon: string, label: string, danger = false): IconAction => ({
    key,
    icon,
    label: t(label),
    danger,
  });
  if (view.value === 'trash')
    return [
      b('restore', 'restore_from_trash', 'mailPage.restore'),
      b('purge', 'delete_forever', 'mailPage.purge', true),
    ];
  if (view.value === 'spam')
    return [b('notSpam', 'report_off', 'mailPage.notSpam'), b('purge', 'delete_forever', 'mailPage.purge', true)];
  return [
    b('read', 'drafts', 'mailPage.markRead'),
    b('unread', 'mark_email_unread', 'mailPage.markUnread'),
    b('flag', 'star_border', 'mailPage.flagSel'),
    b('archive', 'archive', 'mailPage.archive'),
    b('spam', 'report', 'mailPage.markSpam'),
    b('trash', 'delete_outline', 'mailPage.delete', true),
  ];
});

/** 列表行悬停时右上角的快捷操作。 */
function rowButtons(m: MailMessageRow): IconAction[] {
  if (m.trashed)
    return [
      { key: 'restore', icon: 'restore_from_trash', label: t('mailPage.restore') },
      { key: 'purge', icon: 'delete_forever', label: t('mailPage.purge') },
    ];
  if (m.spam)
    return [
      { key: 'notSpam', icon: 'report_off', label: t('mailPage.notSpam') },
      { key: 'trash', icon: 'delete_outline', label: t('mailPage.delete') },
    ];
  const out: IconAction[] = [];
  if (m.folder !== 'drafts') {
    out.push(
      m.seen
        ? { key: 'unread', icon: 'mark_email_unread', label: t('mailPage.markUnread') }
        : { key: 'read', icon: 'drafts', label: t('mailPage.markRead') },
    );
    if (!m.archived) out.push({ key: 'archive', icon: 'archive', label: t('mailPage.archive') });
  }
  out.push({ key: 'trash', icon: 'delete_outline', label: t('mailPage.delete') });
  return out;
}

function rowAction(m: MailMessageRow, key: BulkKey) {
  void runBulk(key, [m.id]);
}

function bulk(key: BulkKey) {
  void runBulk(key, [...selected.value]);
}

async function runBulk(key: BulkKey, ids: string[]) {
  if (!ids.length) return;
  if (key === 'trash') {
    clearSel();
    await moveToTrash(ids);
    return;
  }
  if (key === 'purge') {
    const ok = await confirm({
      title: t('mailPage.purgeTitle'),
      message: t('mailPage.purgeBodyN', { n: ids.length }),
      tone: 'danger',
      confirmLabel: t('mailPage.purge'),
    });
    if (!ok) return;
  }
  const mark: Record<Exclude<BulkKey, 'trash' | 'purge'>, Parameters<typeof markMailMessages>[1]> = {
    read: { seen: true },
    unread: { seen: false },
    flag: { flagged: true },
    archive: { archived: true },
    spam: { spam: true },
    notSpam: { spam: false },
    restore: { trashed: false },
  };
  acting.value = true;
  try {
    if (key === 'purge') {
      const n = await purgeMailMessages(view.value === 'spam' ? 'spam' : 'trash', ids);
      $q.notify({ message: t('mailPage.purged', { n }) });
    } else {
      await markMailMessages(ids, mark[key]);
    }
    // 已读 / 未读 / 星标就地改；会让信离开当前视图的，从列表拿掉
    if (key === 'read' || key === 'unread' || key === 'flag') {
      for (const id of ids) patchRow(id, key === 'flag' ? { flagged: true } : { seen: key === 'read' });
    } else {
      for (const id of ids) nextAfterRemove(id, ids.length === 1);
      if (key === 'spam') $q.notify({ message: t('mailPage.markedSpam') });
      if (key === 'notSpam') $q.notify({ message: t('mailPage.markedNotSpam') });
      if (key === 'restore') $q.notify({ type: 'positive', message: t('mailPage.restored') });
    }
    clearSel();
    void loadSummary();
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

/** 清空「已删除」/「垃圾邮件」。 */
async function emptyView() {
  if (view.value !== 'trash' && view.value !== 'spam') return;
  const v = view.value;
  const ok = await confirm({
    title: t('mailPage.emptyViewTitle', { view: t(`mailPage.view.${v}`) }),
    message: t('mailPage.emptyViewBody', { view: t(`mailPage.view.${v}`), n: total.value }),
    tone: 'danger',
    confirmLabel: t(v === 'trash' ? 'mailPage.emptyTrash' : 'mailPage.emptySpam'),
  });
  if (!ok) return;
  acting.value = true;
  try {
    const n = await purgeMailMessages(v);
    $q.notify({ message: t('mailPage.purged', { n }) });
    closeReader();
    await Promise.all([loadSummary(), loadList(true)]);
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

async function toTask() {
  const m = detail.value?.message;
  if (!m) return;
  acting.value = true;
  try {
    const taskRef = await mailToTask(m.id, '');
    patchRow(m.id, { task_ref: taskRef });
    $q.notify({ type: 'positive', message: t('mailPage.toTaskDone') });
    void loadSummary();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    acting.value = false;
  }
}

async function aiDraftReply() {
  const d = detail.value;
  if (!d || aiDrafting.value) return;
  const targetId = d.message.id;
  aiDrafting.value = true;
  try {
    const draft = await generateMailReplyDraft(targetId);
    if (selectedId.value !== targetId) return;
    composeKey.value += 1;
    compose.value = {
      kind: 'reply',
      message: d.message,
      body: d.body,
      carried: [],
      draftBody: draft.body,
    };
  } catch (e) {
    fail(e);
    if (selectedId.value === targetId && !compose.value) {
      startCompose('reply');
    }
  } finally {
    aiDrafting.value = false;
  }
}

async function toSchedule() {
  const d = detail.value;
  if (!d) return;
  acting.value = true;
  try {
    const start = new Date(Date.now() + 3_600_000);
    start.setMinutes(0, 0, 0);
    const end = new Date(start.getTime() + 1_800_000);
    await createEvent({
      title: d.message.subject || t('mailPage.noSubject'),
      note: `${d.message.sender}\n\n${d.message.snippet}`,
      start_at: start.toISOString(),
      end_at: end.toISOString(),
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai',
      reminder_minutes: 15,
      kind: 'plan',
      status: 'todo',
    });
    $q.notify({ type: 'positive', message: t('mailPage.aiScheduledDone') });
  } catch (e) {
    fail(e);
  } finally {
    acting.value = false;
  }
}

async function exportEml() {
  if (detail.value) await exportMailEml(detail.value.message);
}

async function downloadAtt(a: MailAttachmentRow) {
  try {
    await downloadMailAttachment(a);
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

type AttachmentPreview = {
  att: MailAttachmentRow;
  kind: AttachmentPreviewKind;
  url: string;
  html: string;
  text: string;
};
const previewOpen = ref(false);
const previewLoading = ref(false);
const preview = ref<AttachmentPreview | null>(null);
const PREVIEW_TEXT_MAX = 1 << 20;

/** 在页面里打开附件：图片 / PDF / HTML / 文本直接看，其他类型给下载。 */
async function openPreview(a: MailAttachmentRow) {
  const kind = previewKind(a.filename, a.content_type);
  preview.value = { att: a, kind, url: '', html: '', text: '' };
  previewOpen.value = true;
  if (kind === 'none') return;
  previewLoading.value = true;
  try {
    let blob = await fetchMailAttachment(a);
    if (preview.value?.att.id !== a.id) return;
    if (kind === 'pdf' && blob.type !== 'application/pdf') blob = new Blob([blob], { type: 'application/pdf' });
    if (kind === 'image' || kind === 'pdf') {
      preview.value = { ...preview.value, url: URL.createObjectURL(blob) };
    } else {
      const text = new TextDecoder('utf-8').decode(await blob.slice(0, PREVIEW_TEXT_MAX).arrayBuffer());
      preview.value = kind === 'html' ? { ...preview.value, html: attachmentSrcdoc(text) } : { ...preview.value, text };
    }
  } catch (e) {
    previewOpen.value = false;
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    previewLoading.value = false;
  }
}

watch(previewOpen, (open) => {
  if (open) return;
  if (preview.value?.url) URL.revokeObjectURL(preview.value.url);
  preview.value = null;
});

const classificationOpen = ref(false);
const classification = ref(1);
const classifyingAtt = ref<MailAttachmentRow | null>(null);
const classificationOptions = computed(() => [
  { label: t('mailPage.classifyL1'), value: 1 },
  { label: t('mailPage.classifyL2'), value: 2 },
  { label: t('mailPage.classifyL3'), value: 3 },
]);

function askClassification(a: MailAttachmentRow) {
  classifyingAtt.value = a;
  classification.value = 1;
  classificationOpen.value = true;
}

async function doToKnowledge() {
  if (!classifyingAtt.value) return;
  acting.value = true;
  try {
    classifyingAtt.value.knowledge_doc_id = await attachmentToKnowledge(classifyingAtt.value.id, classification.value);
    classificationOpen.value = false;
    $q.notify({ type: 'positive', message: t('mailPage.toKnowledgeDone') });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    acting.value = false;
  }
}

// ---------- 写信 ----------

const compose = ref<ComposeSeed | null>(null);
const composeKey = ref(0);

function startCompose(kind: ComposeKind) {
  const d = detail.value;
  if (kind !== 'new' && !d) return;
  composeKey.value += 1;
  compose.value =
    kind === 'new' || !d
      ? { kind: 'new' }
      : { kind, message: d.message, body: d.body, carried: kind === 'forward' ? attachments.value : [] };
}

async function openDraft(m: MailMessageRow) {
  try {
    const [d, atts] = await Promise.all([
      getMailMessage(m.id),
      m.has_attachments ? listMailAttachments(m.id) : Promise.resolve([]),
    ]);
    composeKey.value += 1;
    compose.value = { kind: 'draft', message: d.message, body: d.body, carried: atts, bodyHtml: d.body_html };
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

function onComposeChanged() {
  void loadSummary();
  if (view.value === 'sent' || view.value === 'drafts') void loadList(true);
}

// ---------- 账户 ----------

const wizardOpen = ref(false);
const wizardAccount = ref<MailAccountRow | null>(null);

function addAccount() {
  wizardAccount.value = null;
  wizardOpen.value = true;
}

function editAccount(a: MailAccountRow) {
  wizardAccount.value = a;
  wizardOpen.value = true;
}

async function onAccountSaved(a: MailAccountRow, isNew: boolean) {
  await loadAccounts();
  if (isNew) {
    $q.notify({ message: t('mailPage.syncStarted', { name: a.name }) });
    await fetchNow([a]);
  }
}

// ---------- 收信：马上连邮箱服务器拉新信（收件箱 + 垃圾邮件文件夹） ----------

const fetching = ref(false);

/** 收信。不传账户 = 左栏选了哪个账户收哪个，没选就全部账户一起收。 */
async function fetchNow(only?: MailAccountRow[]) {
  if (fetching.value) return;
  const targets =
    only ?? (accountFilter.value ? accounts.value.filter((a) => a.id === accountFilter.value) : accounts.value);
  if (!targets.length) {
    await refreshAll();
    return;
  }
  fetching.value = true;
  try {
    const results = await Promise.allSettled(targets.map((a) => syncMailAccount(a.id)));
    let got = 0;
    const failed: string[] = [];
    const slow: string[] = [];
    results.forEach((r, i) => {
      const name = targets[i].name || targets[i].email;
      if (r.status === 'fulfilled') got += r.value.imported;
      // 超时不算失败：服务端不随请求取消，会在后台收完
      else if ((r.reason as { code?: string }).code === 'ECONNABORTED') slow.push(name);
      else {
        failed.push(name);
        console.warn('mail sync failed', r.reason);
      }
    });
    if (failed.length)
      $q.notify({ type: 'negative', message: t('mailPage.syncFailed', { name: failed.join('、') }), timeout: 6000 });
    if (slow.length)
      $q.notify({ type: 'info', message: t('mailPage.syncSlow', { name: slow.join('、') }), timeout: 6000 });
    if (!failed.length && !slow.length)
      $q.notify({
        type: got ? 'positive' : 'info',
        message: got ? t('mailPage.syncDone', { n: got }) : t('mailPage.fetchNone'),
      });
  } finally {
    fetching.value = false;
    await refreshAll();
  }
}

async function testAccount(a: MailAccountRow) {
  try {
    const r = await testMailAccount({ id: a.id });
    const parts = [
      r.imap_ok
        ? t('mailPage.testImapOk', { n: r.inbox_count })
        : t('mailPage.testImapBad', { why: t(`mailPage.err.${r.imap_error || 'protocol'}`) }),
      r.smtp_skipped
        ? t('mailPage.wizSmtpSkipped')
        : r.smtp_ok
          ? t('mailPage.testSmtpOk')
          : t('mailPage.testSmtpBad', { why: t(`mailPage.err.${r.smtp_error || 'protocol'}`) }),
    ];
    $q.notify({
      type: r.imap_ok && (r.smtp_ok || r.smtp_skipped) ? 'positive' : 'warning',
      message: parts.join('；'),
      timeout: 6000,
    });
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  } finally {
    void loadAccounts().catch(() => undefined);
  }
}

async function removeAccount(a: MailAccountRow) {
  const ok = await confirm({
    title: t('mailPage.deleteAccountTitle'),
    message: t('mailPage.deleteAccountBody', { name: a.name || a.email }),
    tone: 'danger',
    confirmLabel: t('mailPage.deleteAccount'),
  });
  if (!ok) return;
  try {
    await deleteMailAccount(a.id);
    if (accountFilter.value === a.id) accountFilter.value = '';
    await refreshAll();
  } catch (e) {
    $q.notify({ type: 'negative', message: e instanceof Error ? e.message : String(e) });
  }
}

// ---------- .eml 导入（拖进列表 / 选文件） ----------

const dragging = ref(false);
const emlPicker = ref<HTMLInputElement | null>(null);

function onDragOver(ev: DragEvent) {
  if (ev.dataTransfer?.types.includes('Files')) dragging.value = true;
}

async function importFiles(files: File[]) {
  const emls = files.filter((f) => /\.eml$/i.test(f.name) || f.type === 'message/rfc822');
  if (!emls.length) {
    $q.notify({ type: 'warning', message: t('mailPage.dropOnlyEml') });
    return;
  }
  let ok = 0;
  for (const f of emls) {
    try {
      await importMailEml(f);
      ok += 1;
    } catch (e) {
      $q.notify({ type: 'negative', message: `${f.name}: ${e instanceof Error ? e.message : String(e)}` });
    }
  }
  if (ok) $q.notify({ type: 'positive', message: t('mailPage.imported', { n: ok }) });
  await Promise.all([loadSummary(), loadList(true)]);
}

function onDrop(ev: DragEvent) {
  dragging.value = false;
  void importFiles(Array.from(ev.dataTransfer?.files ?? []));
}

function onEmlPicked(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const files = Array.from(input.files ?? []);
  input.value = '';
  void importFiles(files);
}

// ---------- 键盘（同 Gmail）：J/K 上下、R 回复、A 全部回复、F 转发、E 归档、# 删除、! 垃圾邮件、
// X 勾选当前这封、/ 搜索、C 写邮件 ----------

const searchInput = ref<HTMLInputElement | null>(null);
const listBody = ref<HTMLElement | null>(null);

function onKey(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  const el = e.target as HTMLElement | null;
  if (el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))) return;
  if (compose.value || document.querySelector('.q-dialog')) return;
  const i = rows.value.findIndex((x) => x.id === selectedId.value);
  const go = (n: number) => {
    const r = rows.value[n];
    if (r) {
      void openMessage(r);
      listBody.value?.querySelectorAll('.ml-msg')[n]?.scrollIntoView({ block: 'nearest' });
    }
  };
  const act: Record<string, () => void> = {
    j: () => go(i + 1),
    k: () => go(Math.max(0, i - 1)),
    r: () => startCompose('reply'),
    a: () => startCompose('replyAll'),
    f: () => startCompose('forward'),
    e: () => void toggleArchive(),
    '#': () => void removeMessage(),
    delete: () => void removeMessage(),
    '!': () => void toggleSpam(),
    x: () => selectedId.value && toggleSel(selectedId.value),
    '/': () => searchInput.value?.focus(),
    c: () => startCompose('new'),
  };
  const fn = act[e.key.toLowerCase()];
  if (!fn) return;
  e.preventDefault();
  fn();
}
onMounted(() => window.addEventListener('keydown', onKey));
onBeforeUnmount(() => window.removeEventListener('keydown', onKey));
</script>
