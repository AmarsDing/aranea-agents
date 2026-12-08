<template>
  <!-- ics 只读订阅：令牌明文只在创建当次给出（服务端契约） -->
  <AppDialog v-model="open" size="md" :title="t('schedulePage.icalTitle')">
    <div class="q-gutter-md">
      <q-banner v-if="error" rounded class="app-page-error-banner" role="alert">{{ error }}</q-banner>
      <div class="row q-gutter-sm items-center">
        <q-input v-model="name" class="col" outlined dense :label="t('schedulePage.icalNameLabel')" />
        <q-btn
          unelevated
          no-caps
          color="primary"
          :label="t('schedulePage.icalCreate')"
          :loading="saving"
          :disable="!name.trim()"
          @click="createToken"
        />
      </div>
      <q-banner v-if="newFeedUrl" rounded class="sch-ical__once">
        <div class="text-caption">{{ t('schedulePage.icalOnceHint') }}</div>
        <div class="row items-center no-wrap q-gutter-sm q-mt-xs">
          <code class="sch-num sch-ical__url">{{ newFeedUrl }}</code>
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="content_copy"
            :aria-label="t('schedulePage.icalCopy')"
            @click="copyFeedUrl"
          />
        </div>
      </q-banner>
      <q-list v-if="tokens.length" separator dense>
        <q-item v-for="tk in tokens" :key="tk.id">
          <q-item-section>
            <q-item-label>{{ tk.name }}</q-item-label>
            <q-item-label caption class="sch-num">{{ fmtDay(tk.created_at) }}</q-item-label>
          </q-item-section>
          <q-item-section side>
            <q-badge v-if="tk.revoked_at" outline color="grey" :label="t('schedulePage.icalRevoked')" />
            <q-btn
              v-else
              flat
              dense
              no-caps
              size="sm"
              color="negative"
              :label="t('schedulePage.icalRevoke')"
              @click="revokeToken(tk)"
            />
          </q-item-section>
        </q-item>
      </q-list>
      <div v-else class="text-caption text-grey">{{ t('schedulePage.icalEmpty') }}</div>
    </div>
    <template #actions>
      <q-btn flat no-caps :label="t('schedulePage.cancel')" @click="open = false" />
    </template>
  </AppDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useQuasar } from 'quasar';
import AppDialog from '../../../components/common/AppDialog.vue';
import { getBackendOrigin } from '../../../config/runtime';
import { createICalToken, listICalTokens, revokeICalToken } from '../../office/api';
import type { ICalTokenRow } from '../../office/types';
import { dayKey } from '../model';

const open = defineModel<boolean>({ required: true });

const { t } = useI18n();
const $q = useQuasar();

const tokens = ref<ICalTokenRow[]>([]);
const error = ref('');
const saving = ref(false);
const name = ref('');
const newFeedUrl = ref('');

watch(open, (v) => {
  if (!v) return;
  error.value = '';
  newFeedUrl.value = '';
  void refresh();
});

async function refresh() {
  try {
    tokens.value = await listICalTokens();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}

async function createToken() {
  if (saving.value || !name.value.trim()) return;
  saving.value = true;
  error.value = '';
  try {
    // 明文只返回一次：先确认后端地址可用，避免创建无法复制使用的令牌。
    const base = feedBase();
    const tk = await createICalToken(name.value.trim());
    newFeedUrl.value = absolute(tk.feed_url, base);
    name.value = '';
    await refresh();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}

async function revokeToken(tk: ICalTokenRow) {
  try {
    await revokeICalToken(tk.id);
    await refresh();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}

function feedBase(): string {
  try {
    const base = new URL(getBackendOrigin() || window.location.origin);
    if (!['http:', 'https:'].includes(base.protocol) || base.origin === 'null') throw new Error();
    return base.origin;
  } catch {
    throw new Error(t('schedulePage.icalInvalidBase'));
  }
}

function absolute(path: string, base: string): string {
  const url = new URL(path, base);
  if (!path.trim() || !['http:', 'https:'].includes(url.protocol)) throw new Error(t('schedulePage.invalidUrl'));
  return url.href;
}

async function copyFeedUrl() {
  try {
    await navigator.clipboard.writeText(newFeedUrl.value);
    $q.notify({ type: 'positive', message: t('schedulePage.icalCopied') });
  } catch {
    $q.notify({ type: 'negative', message: t('schedulePage.icalCopyFailed') });
  }
}

function fmtDay(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : dayKey(d);
}
</script>
