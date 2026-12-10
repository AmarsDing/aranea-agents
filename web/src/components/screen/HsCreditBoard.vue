<template>
  <section class="hs-panel hs-credit">
    <header class="hs-head">
      <span class="hs-head__icon hs-head__icon--warn" aria-hidden="true">
        <HsIcon name="coins" :size="15" />
      </span>
      <h2 class="hs-head__title">{{ t('harnessScreen.quota.title') }}</h2>
      <AppHintTip :text="t('harnessScreen.credits.cap')" />
      <span
        v-if="platformRows.length"
        class="hs-credit__summary hs-num"
        :class="{ 'hs-credit__summary--live': readyCount > 0 }"
      >
        <i class="hs-credit__summary-dot" aria-hidden="true" />
        {{ t('harnessScreen.credits.readySummary', { ready: readyCount, total: platformRows.length }) }}
      </span>
    </header>

    <div v-if="loading && !rows.length" class="hs-empty">{{ t('harnessScreen.loading') }}</div>
    <div v-else class="hs-credit__body">
      <!-- 预算总览高光卡（配置了预算时置顶展示） -->
      <div v-if="budgetRow" class="hs-credit__budget" :class="`hs-credit__budget--${budgetRow.tone}`">
        <div class="hs-credit__budget-top">
          <span class="hs-credit__monogram hs-credit__monogram--budget" aria-hidden="true">
            <HsIcon name="wallet" :size="14" />
          </span>
          <div class="hs-credit__who">
            <div class="hs-credit__name-line">
              <span class="hs-credit__title">{{ budgetRow.title }}</span>
              <span v-if="budgetRow.sub" class="hs-credit__tag">{{ budgetRow.sub }}</span>
            </div>
          </div>
          <div class="hs-credit__side">
            <span class="hs-credit__value hs-num" :class="`hs-tone--${budgetRow.tone}`">{{ budgetRow.value }}</span>
            <span
              v-if="budgetRow.used !== null"
              class="hs-credit__pct-pill hs-num"
              :class="`hs-tone--${budgetRow.tone}`"
            >
              {{ Math.round(budgetRow.used * 100) }}%
            </span>
          </div>
        </div>
        <span
          v-if="budgetRow.used !== null"
          class="hs-credit__bar hs-credit__bar--budget"
          role="img"
          :aria-label="t('harnessScreen.credits.usedAria', { name: budgetRow.title, pct: Math.round(budgetRow.used * 100) })"
        >
          <i :class="`hs-meter--${budgetRow.tone}`" :style="{ width: `${Math.max(budgetRow.used * 100, 2)}%` }" />
        </span>
      </div>

      <!-- 分组展示：自动同步（API / CLI 探测）与 手动登记（IDE 控制台额度） -->
      <div v-for="group in groups" :key="group.key" class="hs-credit__group">
        <div class="hs-credit__group-head">
          <span class="hs-credit__group-label">
            <HsIcon v-if="group.key === 'auto'" name="bolt" :size="11" />
            <HsIcon v-else name="edit" :size="11" />
            <span>{{ group.label }}</span>
          </span>
          <i class="hs-credit__hairline" aria-hidden="true" />
          <span class="hs-credit__group-count hs-num">{{ group.ready }}/{{ group.items.length }}</span>
        </div>

        <ul class="hs-credit__list">
          <li
            v-for="r in group.items"
            :key="r.key"
            class="hs-credit__card"
            :class="[
              { 'hs-credit__card--missing': r.missing },
              { 'hs-credit__card--live': !r.missing },
              { 'hs-credit__card--actionable': r.missing && r.editable && !!r.platform },
            ]"
            @click="onCardClick(r)"
          >
            <div class="hs-credit__card-main">
              <span class="hs-credit__monogram" :class="`hs-credit__monogram--${providerSlot(r.key)}`" aria-hidden="true">
                {{ providerMonogram(r.key, r.title) }}
              </span>

              <div class="hs-credit__who">
                <div class="hs-credit__name-line">
                  <span class="hs-credit__title">{{ r.title }}</span>
                  <span v-if="r.stale" class="hs-credit__tag hs-credit__tag--warn">
                    {{ t('harnessScreen.credits.staleShort') }}
                  </span>
                </div>
                <span
                  v-if="shortSub(r)"
                  class="hs-credit__sub"
                  :class="{ 'hs-credit__sub--stale': r.stale }"
                >
                  {{ shortSub(r) }}
                </span>
              </div>

              <div class="hs-credit__side">
                <!-- 手填未登记：直接呈现触感胶囊「+ 登记」按钮 -->
                <button
                  v-if="r.missing && r.editable && r.platform"
                  type="button"
                  class="hs-credit__register-btn"
                  :aria-label="t('harnessScreen.credits.edit', { name: r.title })"
                  @click.stop="$emit('edit', r.platform)"
                >
                  <HsIcon name="plus" :size="11" />
                  <span>{{ t('harnessScreen.credits.register') }}</span>
                </button>

                <!-- 自动探测未接入：柔和磨砂状态胶囊替代裸露短横线 -->
                <span v-else-if="r.missing" class="hs-credit__status-pill">
                  {{ t('harnessScreen.credits.unlinked') }}
                </span>

                <!-- 已就绪平台：等宽余额 / 窗口占比 + 圆形触感编辑钮 -->
                <template v-else>
                  <span class="hs-credit__value hs-num" :class="`hs-tone--${r.tone}`">{{ r.value }}</span>
                  <button
                    v-if="r.editable && r.platform"
                    type="button"
                    class="hs-orb-btn hs-orb-btn--xs hs-credit__edit"
                    :aria-label="t('harnessScreen.credits.edit', { name: r.title })"
                    @click.stop="$emit('edit', r.platform)"
                  >
                    <HsIcon name="edit" :size="12" />
                  </button>
                </template>
              </div>
            </div>

            <!-- 仅在平台已就绪且存在有效进度/窗口/非零走势时渲染指标条（消除未接入时的幽灵横线） -->
            <div v-if="hasMeters(r)" class="hs-credit__meters">
              <OverviewSparkline v-if="hasLiveSpark(r)" class="hs-credit__spark" :points="r.spark" />
              <span
                v-if="r.used !== null"
                class="hs-credit__bar"
                role="img"
                :aria-label="t('harnessScreen.credits.usedAria', { name: r.title, pct: Math.round(r.used * 100) })"
              >
                <i :class="`hs-meter--${r.tone}`" :style="{ width: `${Math.max(r.used * 100, 2)}%` }" />
              </span>
              <span v-for="w in r.windows" :key="w.label" class="hs-credit__win hs-num" :class="`hs-tone--${w.tone}`">
                {{ w.label }} {{ Math.round(w.pct) }}%
              </span>
            </div>

            <q-tooltip v-if="r.sub" anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
              {{ r.sub }}
            </q-tooltip>
          </li>
        </ul>
      </div>
    </div>

    <p v-if="unavailable" class="hs-quota__note">{{ t('harnessScreen.credits.unavailable') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppHintTip from '../common/AppHintTip.vue';
import OverviewSparkline from '../overview/OverviewSparkline.vue';
import HsIcon from './HsIcon.vue';
import type { HsCreditRow } from './hsTypes';

const props = defineProps<{ rows: HsCreditRow[]; loading: boolean; unavailable: boolean }>();
const emit = defineEmits<{ edit: [platform: string] }>();
const { t } = useI18n();

const MONOGRAMS: Record<string, string> = {
  deepseek: 'DS',
  codex: 'CX',
  claude: 'CL',
  codebuddy: 'CB',
  qoder: 'QD',
  trae: 'TR',
  cursor: 'CU',
};

const SLOTS: Record<string, number> = {
  deepseek: 1,
  codex: 2,
  claude: 4,
  codebuddy: 3,
  qoder: 5,
  trae: 6,
  cursor: 1,
};

const budgetRow = computed(() => props.rows.find((r) => r.key === 'budget') ?? null);
const platformRows = computed(() => props.rows.filter((r) => r.key !== 'budget'));
const readyCount = computed(() => platformRows.value.filter((r) => !r.missing).length);

const groups = computed(() => {
  const autoItems = platformRows.value.filter((r) => !r.editable);
  const manualItems = platformRows.value.filter((r) => r.editable);
  const list: Array<{ key: 'auto' | 'manual'; label: string; items: HsCreditRow[]; ready: number }> = [];
  if (autoItems.length) {
    list.push({
      key: 'auto',
      label: t('harnessScreen.credits.groupAuto'),
      items: autoItems,
      ready: autoItems.filter((r) => !r.missing).length,
    });
  }
  if (manualItems.length) {
    list.push({
      key: 'manual',
      label: t('harnessScreen.credits.groupManual'),
      items: manualItems,
      ready: manualItems.filter((r) => !r.missing).length,
    });
  }
  return list;
});

function providerMonogram(key: string, title: string): string {
  if (MONOGRAMS[key]) return MONOGRAMS[key];
  const letters = title.replace(/[^A-Za-z0-9]/g, '').toUpperCase();
  return letters.slice(0, 2) || title.slice(0, 1);
}

function providerSlot(key: string): number {
  return SLOTS[key] ?? 1;
}

function hasLiveSpark(r: HsCreditRow): boolean {
  return !r.missing && r.spark.length >= 2 && r.spark.some((v) => v > 0);
}

function hasMeters(r: HsCreditRow): boolean {
  return !r.missing && (r.used !== null || r.windows.length > 0 || hasLiveSpark(r));
}

/**
 * 精简卡片内单行副文（完整说明在悬停 Tooltip 中呈现）：
 * 1. 未接入自动平台若带「近 7 天用了 0 … · 原因」，剥离无意义的前导 0 消耗段；
 * 2. 剥离括号内的长配置路径说明，保持卡片干净利落。
 */
function shortSub(r: HsCreditRow): string {
  if (!r.sub) return '';
  let text = r.sub;
  if (r.missing) {
    const parts = text.split(' \u00B7 ');
    if (parts.length > 1 && /(?:^|\s)0(?:\s|$)/.test(parts[0]) || (parts.length > 1 && /0/.test(parts[0]) && !/[1-9]/.test(parts[0]))) {
      text = parts.slice(1).join(' \u00B7 ');
    }
    const parenIdx = text.search(/[(\uFF08]/);
    if (parenIdx > 2) {
      text = text.slice(0, parenIdx).trim();
    }
  }
  return text;
}

function onCardClick(r: HsCreditRow) {
  if (r.missing && r.editable && r.platform) {
    emit('edit', r.platform);
  }
}
</script>
