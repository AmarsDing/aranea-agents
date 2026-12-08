// Container: approved — 「运行」（平台管理员）：健康条 + 各 Agent 的记忆 + 平台设置 + 失败待处理；健康数据来自 memory
store，设置与死信面板自取数据。
<template>
  <section class="mem-view mem-ops-view" :aria-label="t('memoryPage.views.ops')">
    <div class="mem-hs" role="group" :aria-label="t('memoryPage.views.ops')">
      <div :class="{ 'mem-hs--ok': !inFlight }">
        <span>{{ t('memoryPage.ops.queue') }}</span>
        <b>{{ inFlight ? t('memoryPage.ops.queueBusy', { n: inFlight }) : t('memoryPage.ops.queueIdle') }}</b>
      </div>
      <div>
        <span>{{ t('memoryPage.ops.done') }}</span>
        <b class="mem-num"
          >{{ formatCount(ws?.jobs_done)
          }}<small>/ {{ formatCount(ws?.dead_letter_pending ?? ws?.jobs_dead) }}</small></b
        >
      </div>
      <div>
        <span>{{ t('memoryPage.ops.avg') }}</span>
        <b class="mem-num"
          >{{ ws ? ws.avg_extraction_seconds.toFixed(1) : '—' }}<small>{{ t('memoryPage.ops.avgUnit') }}</small></b
        >
      </div>
      <div :class="{ 'mem-hs--ok': !(ws?.fact_index_stale_count ?? 0) }">
        <span>{{ t('memoryPage.ops.index') }}</span>
        <b>
          {{
            ws?.fact_index_stale_count
              ? t('memoryPage.ops.indexLag', { n: ws.fact_index_stale_count })
              : t('memoryPage.ops.indexOk')
          }}
        </b>
      </div>
      <div :class="ws?.db_available === false ? 'mem-hs--bad' : 'mem-hs--ok'">
        <span>{{ t('memoryPage.ops.db') }}</span>
        <b>{{ ws?.db_available === false ? t('memoryPage.ops.dbDown') : t('memoryPage.ops.dbOk') }}</b>
      </div>
      <div>
        <span>{{ t('memoryPage.ops.canary') }}</span>
        <b class="mem-num"
          >{{ formatCount(canaryCount) }}<small>{{ t('memoryPage.ops.canaryNote') }}</small></b
        >
      </div>
    </div>

    <div class="mem-ops">
      <article class="mem-card mem-card--auto">
        <header class="mem-card__h">
          <h2 class="mem-card__t">{{ t('memoryPage.ops.agents') }}</h2>
          <span class="mem-card__n">{{ t('memoryPage.ops.agentsMeta', { n: page.footprint.agents.length }) }}</span>
          <span class="mem-card__sp" />
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="refresh"
            :aria-label="t('memoryPage.toolbar.refresh')"
            :loading="page.loadingWorkerStatus"
            @click="page.loadWorkerStatus()"
          />
        </header>
        <p v-if="!page.footprint.agents.length" class="mem-empty">{{ t('memoryPage.ops.noFootprint') }}</p>
        <table v-else class="mem-tb">
          <thead>
            <tr>
              <th>{{ t('memoryPage.ops.colAgent') }}</th>
              <th class="mem-tb__r">{{ t('memoryPage.ops.colFacts') }}</th>
              <th class="mem-tb__r">{{ t('memoryPage.ops.colEpisodes') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="a in page.footprint.agents"
              :key="a.agent_id"
              :class="{ 'mem-tb__on': a.agent_id === page.selectedAgentId }"
              tabindex="0"
              @click="page.selectedAgentId = a.agent_id"
              @keydown.enter.prevent="page.selectedAgentId = a.agent_id"
            >
              <td>{{ agentName(a.agent_id) }}</td>
              <td class="mem-tb__r mem-num">{{ a.facts }}</td>
              <td class="mem-tb__r mem-num">{{ a.episodes }}</td>
            </tr>
          </tbody>
        </table>
      </article>

      <div class="mem-ops__side">
        <!-- 平台设置：开关即保存；被部署配置锁定的项不可改 -->
        <article class="mem-card mem-card--auto">
          <header class="mem-card__h">
            <h2 class="mem-card__t">{{ t('memoryPage.ops.settings') }}</h2>
          </header>
          <div>
            <p v-if="!settings.loaded.value && settings.message.value" class="mem-inline-error" role="alert">
              {{ settings.message.value }}
            </p>
            <div v-for="item in settingItems" :key="item.key" class="mem-set">
              <span class="mem-set__l">
                {{ item.label }}
                <AppHintTip :text="item.tip" :label="item.label" />
              </span>
              <span v-if="item.locked" class="mem-tag mem-tag--mute">
                {{ t('memoryPage.ops.envLocked') }}
                <q-tooltip max-width="280px">{{ t('memoryPage.ops.envLockedTip') }}</q-tooltip>
              </span>
              <q-toggle
                :model-value="settings.form[item.key]"
                dense
                :disable="item.locked || settings.saving.value || !settings.loaded.value"
                :aria-label="item.label"
                @update:model-value="(v: boolean) => saveSetting(item.key, v)"
              />
            </div>
          </div>
        </article>

        <!-- 失败待处理（原死信）-->
        <article class="mem-card mem-card--auto">
          <header class="mem-card__h">
            <h2 class="mem-card__t">{{ t('memoryPage.ops.deadLetters') }}</h2>
            <span class="mem-card__n mem-num">{{ dead.rows.value.length }}</span>
            <span class="mem-card__sp" />
            <q-btn
              flat
              dense
              round
              size="sm"
              icon="refresh"
              :aria-label="t('memoryPage.toolbar.refresh')"
              :loading="dead.loading.value"
              @click="dead.load()"
            />
          </header>
          <p v-if="!dead.rows.value.length" class="mem-empty mem-empty--ok">
            <q-icon name="check_circle" size="16px" aria-hidden="true" />{{ t('memoryPage.ops.deadEmpty') }}
          </p>
          <div v-for="row in dead.rows.value" :key="row.id" class="mem-set">
            <span class="mem-set__l mem-set__l--stack">
              <span class="mem-num">{{ row.session_id || row.app_name }}</span>
              <small class="mem-muted">
                {{
                  t('memoryPage.ops.deadMeta', {
                    reason: row.drop_reason || row.last_error || '—',
                    n: row.attempts,
                    time: formatWhen(row.failed_at || row.enqueued_at),
                  })
                }}
              </small>
            </span>
            <span class="mem-set__a">
              <q-btn flat dense no-caps size="sm" :label="t('memoryPage.ops.replay')" @click="onReplay(row.id)" />
              <q-btn
                flat
                dense
                no-caps
                size="sm"
                color="negative"
                :label="t('memoryPage.ops.abandon')"
                @click="onAbandon(row.id)"
              />
            </span>
          </div>
        </article>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue';
import { useI18n } from 'vue-i18n';
import { useMemoryPageContext } from '../memoryPageContext';
import { useQuasar } from 'quasar';
import AppHintTip from '../../../components/common/AppHintTip.vue';
import { useMemoryPlatformSettings } from '../composables/useMemoryPlatformSettings';
import { useMemoryDeadLetterPanel } from '../composables/useMemoryDeadLetterPanel';
import { formatCount, formatWhen } from '../memoryFormat';

const { t } = useI18n();
const page = useMemoryPageContext();
const $q = useQuasar();
const settings = useMemoryPlatformSettings();
const dead = useMemoryDeadLetterPanel();

type SettingKey = 'policy_strict' | 'episode_backfill_disabled';
const settingItems = computed<Array<{ key: SettingKey; label: string; tip: string; locked: boolean }>>(() => [
  {
    key: 'policy_strict',
    label: t('memoryPage.ops.policyStrict'),
    tip: t('memoryPage.ops.policyStrictTip'),
    locked: settings.envPolicyStrict.value,
  },
  {
    key: 'episode_backfill_disabled',
    label: t('memoryPage.ops.backfillOff'),
    tip: t('memoryPage.ops.backfillOffTip'),
    locked: settings.envBackfillDisabled.value,
  },
]);

async function saveSetting(key: SettingKey, value: boolean) {
  settings.form[key] = value;
  await settings.save();
  $q.notify({
    type: settings.messageOk.value ? 'positive' : 'negative',
    message: settings.messageOk.value ? t('memoryPage.ops.saved') : settings.message.value,
    timeout: 1500,
  });
}

const ws = computed(() => page.workerStatus);
const inFlight = computed(() => {
  const w = ws.value;
  if (!w) return 0;
  return (w.queue_high?.in_flight ?? 0) + (w.queue_normal?.in_flight ?? 0) + (w.queue_low?.in_flight ?? 0);
});
/** 探活写入的事实不属于任何 Agent，平台分布里按作用域单列 */
const canaryCount = computed(() =>
  page.footprint.unowned.filter((u) => u.scope_type.includes('canary')).reduce((n, u) => n + u.facts, 0),
);

function agentName(id: string): string {
  return page.agentOptions.find((o) => o.value === id)?.label ?? id;
}

async function onReplay(id: number) {
  await page.handleDeadLetterReplay(id);
  await dead.load();
}

async function onAbandon(id: number) {
  await page.handleDeadLetterAbandon(id);
  await dead.load();
}

onMounted(() => void page.loadWorkerStatus());
</script>
