<template>
  <AppRegistryInspector
    :model-value="open"
    :title="credential?.name ?? ''"
    :eyebrow="credential ? credential.site : undefined"
    @update:model-value="emit('update:open', $event)"
  >
    <div v-if="credential" class="cd-inspect">
      <!-- 1. 身份头卡：类型图标座 + 站点主机 + 语义状态胶囊 -->
      <div class="cd-hero">
        <div class="cd-hero__top">
          <span
            class="cd-hero__icon"
            :class="credential.sensitivity === 'high' ? 'cd-hero__icon--high' : 'cd-hero__icon--normal'"
            aria-hidden="true"
          >
            <q-icon :name="kindIcon" size="22px" />
          </span>
          <div class="cd-hero__copy">
            <div class="cd-hero__site-row">
              <code class="cd-hero__site cx-num" translate="no" :title="credential.site">{{ credential.site }}</code>
              <q-btn
                flat
                dense
                round
                size="xs"
                class="cd-copy-btn"
                :icon="copiedField === 'site' ? 'check' : 'content_copy'"
                :aria-label="t('connect.credentials.copySite')"
                @click="copyValue(credential.site, 'site')"
              >
                <q-tooltip>{{
                  copiedField === 'site' ? t('connect.common.copied') : t('connect.credentials.copySite')
                }}</q-tooltip>
              </q-btn>
            </div>
            <div class="cd-hero__pills">
              <span class="td-pill" :class="credential.sensitivity === 'high' ? 'td-pill--warn' : 'td-pill--ok'">
                <i
                  class="cap-dot"
                  :class="credential.sensitivity === 'high' ? 'cap-dot--watch' : 'cap-dot--ok'"
                  aria-hidden="true"
                />
                {{
                  credential.sensitivity === 'high' ? t('connect.credentials.high') : t('connect.credentials.normal')
                }}
                <q-tooltip max-width="280px">
                  {{
                    credential.sensitivity === 'high'
                      ? t('connect.credentials.policyHighTip')
                      : t('connect.credentials.policyNormalTip')
                  }}
                </q-tooltip>
              </span>
              <span class="td-pill td-pill--accent">
                <q-icon :name="kindIcon" size="13px" aria-hidden="true" />
                {{ t(`credentialsPage.kind_${credential.secret_kind}`) }}
              </span>
              <span class="td-pill td-pill--neutral">
                <q-icon name="lock" size="12px" aria-hidden="true" />
                {{ t('connect.credentials.encryptedShort') }}
              </span>
            </div>
          </div>
        </div>

        <!-- 3 列安全与活跃摘要 -->
        <div class="cd-summary">
          <div class="cd-summary__cell">
            <span class="cd-summary__label">{{ t('connect.credentials.policyLabel') }}</span>
            <strong
              class="cd-summary__val"
              :class="credential.sensitivity === 'high' ? 'cd-summary__val--warn' : 'cd-summary__val--ok'"
            >
              {{
                credential.sensitivity === 'high'
                  ? t('connect.credentials.policyDenied')
                  : t('connect.credentials.policyAllowed')
              }}
            </strong>
          </div>
          <div class="cd-summary__cell">
            <span class="cd-summary__label">{{ t('connect.credentials.facts.secret') }}</span>
            <strong class="cd-summary__val cx-num">{{ t('connect.credentials.encryptedShort') }}</strong>
          </div>
          <div class="cd-summary__cell">
            <span class="cd-summary__label">{{ t('connect.credentials.recentTitle') }}</span>
            <strong class="cd-summary__val cx-num">
              {{ execsLoading || execsError ? t('connect.common.none') : execs.length }}
            </strong>
          </div>
        </div>
      </div>

      <!-- 2. 备注说明（左对齐舒适阅读块，杜绝右对齐孤字换行） -->
      <section v-if="credential.note" class="cd-note" :aria-label="t('connect.credentials.facts.note')">
        <p class="cd-note__body">{{ credential.note }}</p>
      </section>

      <!-- 3. 结构化连接与元数据 -->
      <section class="cd-section">
        <div class="cd-field-list">
          <div class="cd-field-row">
            <span class="cd-field-row__label">{{ t('connect.credentials.facts.username') }}</span>
            <div class="cd-field-row__value">
              <span class="cd-field-row__text cx-num" :title="credential.username || undefined">
                {{ credential.username || t('connect.common.none') }}
              </span>
              <q-btn
                v-if="credential.username"
                flat
                dense
                round
                size="xs"
                class="cd-copy-btn"
                :icon="copiedField === 'username' ? 'check' : 'content_copy'"
                :aria-label="t('connect.credentials.copyUsername')"
                @click="copyValue(credential.username, 'username')"
              >
                <q-tooltip>{{
                  copiedField === 'username' ? t('connect.common.copied') : t('connect.credentials.copyUsername')
                }}</q-tooltip>
              </q-btn>
            </div>
          </div>

          <div class="cd-field-row">
            <span class="cd-field-row__label">{{ t('connect.credentials.facts.url') }}</span>
            <div class="cd-field-row__value">
              <span class="cd-field-row__text cx-num" translate="no" :title="credential.url || undefined">
                {{ credential.url || t('connect.common.none') }}
              </span>
              <q-btn
                v-if="credential.url"
                flat
                dense
                round
                size="xs"
                class="cd-copy-btn"
                :icon="copiedField === 'url' ? 'check' : 'content_copy'"
                :aria-label="t('connect.credentials.copyUrl')"
                @click="copyValue(credential.url, 'url')"
              >
                <q-tooltip>{{
                  copiedField === 'url' ? t('connect.common.copied') : t('connect.credentials.copyUrl')
                }}</q-tooltip>
              </q-btn>
              <q-btn
                v-if="hasSafeUrl"
                flat
                dense
                round
                size="xs"
                class="cd-copy-btn"
                icon="open_in_new"
                tag="a"
                :href="credential.url"
                target="_blank"
                rel="noopener noreferrer"
                :aria-label="t('connect.credentials.openUrl')"
              >
                <q-tooltip>{{ t('connect.credentials.openUrl') }}</q-tooltip>
              </q-btn>
            </div>
          </div>
        </div>

        <div class="cd-time-grid">
          <div class="cd-time-cell">
            <span class="cd-time-cell__label">{{ t('connect.common.createdAt') }}</span>
            <span class="cd-time-cell__val cx-num" :title="formatFullCredentialTime(credential.created_at)">
              {{ formatConnectTime(credential.created_at) }}
            </span>
          </div>
          <div class="cd-time-cell">
            <span class="cd-time-cell__label">{{ t('connect.common.updatedAt') }}</span>
            <span class="cd-time-cell__val cx-num" :title="formatFullCredentialTime(credential.updated_at)">
              {{ formatConnectTime(credential.updated_at) }}
            </span>
          </div>
        </div>
      </section>

      <!-- 4. 密文保护与快捷轮换卡 -->
      <section class="cd-vault">
        <div class="cd-vault__head">
          <span class="cd-vault__title">{{ t('connect.credentials.secretVaultTitle') }}</span>
          <button type="button" class="app-hint-btn" :aria-label="t('connect.credentials.secretVaultHint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
              {{ t('connect.credentials.secretVaultHint') }}
            </q-tooltip>
          </button>
          <span class="cd-vault__spacer" />
          <span class="td-pill td-pill--ok">
            <q-icon name="verified_user" size="12px" aria-hidden="true" />
            {{ t('connect.credentials.encryptedBadge') }}
          </span>
        </div>
        <div class="cd-vault__row">
          <span class="cd-vault__mask cx-num" aria-hidden="true">••••••••••••••••</span>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            color="primary"
            icon="key"
            :label="t('connect.credentials.rotate')"
            @click="emit('rotate', credential)"
          />
        </div>
      </section>

      <!-- 5. 最近执行审计 -->
      <section class="cd-execs" aria-live="polite">
        <header class="cd-execs__head">
          <h3 class="cd-execs__title">
            <span>{{ t('connect.credentials.recentTitle') }}</span>
            <span class="cd-count-badge cx-num">{{ execs.length }}</span>
          </h3>
          <div class="cd-execs__head-actions">
            <q-btn
              flat
              dense
              round
              size="xs"
              icon="refresh"
              :loading="execsLoading"
              :aria-label="t('connect.common.refresh')"
              @click="emit('refresh-execs')"
            >
              <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
            </q-btn>
            <q-btn
              flat
              dense
              no-caps
              size="xs"
              color="primary"
              icon-right="chevron_right"
              :label="t('connect.credentials.viewAllAudit')"
              @click="emit('view-audit', credential)"
            />
          </div>
        </header>

        <q-linear-progress v-if="execsLoading" indeterminate class="cd-execs__progress" />

        <div v-else-if="execsError" class="cd-execs__empty">
          <q-icon name="lock_clock" size="18px" aria-hidden="true" />
          <span>{{ t('connect.credentials.recentError') }}</span>
        </div>

        <div v-else-if="!execs.length" class="cd-execs__empty">
          <q-icon name="history" size="18px" aria-hidden="true" />
          <span>{{ t('connect.credentials.recentEmpty') }}</span>
        </div>

        <ul v-else class="cd-exec-list" role="list">
          <li v-for="exec in execs" :key="exec.id" class="cd-exec-item">
            <div class="cd-exec-item__top">
              <span class="td-pill" :class="verdictPillClass(exec.verdict)">
                <i class="cap-dot" :class="`cap-dot--${credentialVerdictTone(exec.verdict)}`" aria-hidden="true" />
                {{ t(`credentialsPage.verdict_${exec.verdict}`) }}
              </span>
              <span class="cd-exec-item__action cx-num">{{ exec.action }}</span>
              <span class="cd-exec-item__time cx-num" :title="formatFullCredentialTime(exec.created_at)">
                {{ formatConnectTime(exec.created_at) }}
              </span>
            </div>
            <div class="cd-exec-item__meta">
              <span class="cx-num">{{ exec.actor_key || exec.actor_type }}</span>
              <span v-if="exec.reason" class="cd-exec-item__reason" :title="exec.reason">{{ exec.reason }}</span>
            </div>
          </li>
        </ul>
      </section>
    </div>

    <template v-if="credential" #footer>
      <div class="cd-footer">
        <div class="cd-footer__left">
          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="edit"
            :label="t('connect.credentials.editAction')"
            @click="emit('edit', credential)"
          />
          <q-btn
            flat
            dense
            no-caps
            icon="key"
            :label="t('connect.credentials.rotate')"
            @click="emit('rotate', credential)"
          />
        </div>
        <q-btn
          flat
          dense
          no-caps
          color="negative"
          icon="delete"
          :label="t('connect.common.remove')"
          @click="emit('delete', credential)"
        />
      </div>
    </template>
  </AppRegistryInspector>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppRegistryInspector from '../layout/AppRegistryInspector.vue';
import type { CredentialExecutionRow, CredentialRow } from '../../features/credentials/types';
import {
  credentialVerdictTone,
  formatFullCredentialTime,
  isSafeHttpUrl,
  secretKindIcon,
} from '../../features/credentials/credentialUi';
import { formatConnectTime } from '../../features/connect/format';

const props = defineProps<{
  open: boolean;
  credential: CredentialRow | null;
  execs: CredentialExecutionRow[];
  execsLoading?: boolean;
  execsError?: boolean;
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  edit: [row: CredentialRow];
  rotate: [row: CredentialRow];
  delete: [row: CredentialRow];
  'refresh-execs': [];
  'view-audit': [row: CredentialRow];
}>();

const { t } = useI18n();
const copiedField = ref<'' | 'site' | 'username' | 'url'>('');
let copyTimer: number | null = null;

const kindIcon = computed(() => (props.credential ? secretKindIcon(props.credential.secret_kind) : 'key'));
const hasSafeUrl = computed(() => isSafeHttpUrl(props.credential?.url));

function verdictPillClass(verdict: string): string {
  const tone = credentialVerdictTone(verdict);
  if (tone === 'ok') return 'td-pill--ok';
  if (tone === 'watch') return 'td-pill--warn';
  return 'td-pill--danger';
}

async function copyValue(value: string, field: 'site' | 'username' | 'url') {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    copiedField.value = field;
    if (copyTimer) window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copiedField.value = '';
      copyTimer = null;
    }, 1500);
  } catch {
    // 忽略无剪贴板权限时的错误
  }
}

onBeforeUnmount(() => {
  if (copyTimer) window.clearTimeout(copyTimer);
});
</script>

<style scoped lang="sass">
.cd-inspect
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)
  min-width: 0

.cd-hero
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.cd-hero__top
  display: flex
  align-items: flex-start
  gap: var(--nt-space-3)
  min-width: 0

.cd-hero__icon
  display: inline-flex
  flex: none
  align-items: center
  justify-content: center
  width: 40px
  height: 40px
  border-radius: var(--nt-radius-m)

.cd-hero__icon--normal
  background: var(--nt-accent-soft)
  border: 1px solid color-mix(in srgb, var(--nt-accent) 36%, transparent)
  color: var(--nt-accent)

.cd-hero__icon--high
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 42%, transparent)
  color: var(--nt-warn)

.cd-hero__copy
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0

.cd-hero__site-row
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.cd-hero__site
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cd-hero__pills
  display: flex
  flex-wrap: wrap
  gap: var(--nt-space-1)

.cd-copy-btn
  flex: none
  color: var(--nt-text-2)

  &:hover
    color: var(--nt-accent)

.cd-summary
  display: grid
  grid-template-columns: repeat(3, minmax(0, 1fr))
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)
  overflow: hidden

.cd-summary__cell
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-2) var(--nt-space-3)
  min-width: 0

  & + &
    border-left: 1px solid var(--nt-border-0)

.cd-summary__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.cd-summary__val
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.cd-summary__val--ok
  color: var(--nt-success)

.cd-summary__val--warn
  color: var(--nt-warn)

.cd-note
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border-left: 2px solid var(--nt-accent-border)
  border-radius: var(--nt-radius-s)

.cd-note__body
  margin: 0
  max-width: 72ch
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  line-height: 1.6
  white-space: pre-wrap
  overflow-wrap: anywhere

.cd-section
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.cd-field-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.cd-field-row
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  min-width: 0

.cd-field-row__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.cd-field-row__value
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  min-width: 0

.cd-field-row__text
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cd-time-grid
  display: grid
  grid-template-columns: repeat(2, minmax(0, 1fr))
  gap: var(--nt-space-2)

.cd-time-cell
  display: flex
  flex-direction: column
  gap: calc(var(--nt-space-1) / 2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  min-width: 0

.cd-time-cell__label
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.cd-time-cell__val
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)

.cd-vault
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)

.cd-vault__head
  display: flex
  align-items: center
  gap: var(--nt-space-1)

.cd-vault__title
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.cd-vault__spacer
  flex: 1 1 auto

.cd-vault__row
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-data-inset, var(--nt-bg-1))
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-s)

.cd-vault__mask
  color: var(--nt-text-2)
  font-size: var(--nt-fs-body)
  letter-spacing: 0.14em
  user-select: none

.cd-execs
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-0)

.cd-execs__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)

.cd-execs__title
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-body)
  font-weight: 600

.cd-count-badge
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.6

.cd-execs__head-actions
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.cd-execs__progress
  border-radius: var(--nt-radius-pill)

.cd-execs__empty
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)

.cd-exec-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none

.cd-exec-item
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)
  padding: var(--nt-space-2) var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.cd-exec-item__top
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.cd-exec-item__action
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cd-exec-item__time
  flex: none
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.cd-exec-item__meta
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  min-width: 0

.cd-exec-item__reason
  flex: 1 1 auto
  min-width: 0
  color: var(--nt-text-3)
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.cd-footer
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  width: 100%

.cd-footer__left
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
</style>
