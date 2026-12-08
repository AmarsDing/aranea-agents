<template>
  <section
    class="mcphub-panel"
    :class="{ 'mcphub-panel--embedded': embedded }"
    :aria-label="t('cap.extensionsHub.mcpHubPanelTitle')"
  >
    <button v-if="!embedded" type="button" class="mcphub-panel__head" :aria-expanded="expanded" @click="toggleExpand">
      <span class="mcphub-panel__icon" aria-hidden="true">
        <q-icon name="manage_search" size="18px" />
      </span>
      <div class="mcphub-panel__head-text">
        <h2 class="mcphub-panel__title">{{ t('cap.extensionsHub.mcpHubPanelTitle') }}</h2>
        <p class="mcphub-panel__subtitle">{{ t('cap.extensionsHub.mcpSearchTitle') }}</p>
      </div>
      <span v-if="overview" class="mcphub-panel__pill mcphub-panel__mono">
        {{ t('cap.extensionsHub.mcpToolsCount') }}: {{ overview.mcphub.tool_count }}
      </span>
      <q-icon :name="expanded ? 'expand_less' : 'expand_more'" size="20px" class="mcphub-panel__chevron" />
    </button>
    <div v-else class="mcphub-panel__embedded-head">
      <span class="mcphub-panel__icon" aria-hidden="true">
        <q-icon name="manage_search" size="18px" />
      </span>
      <div class="mcphub-panel__head-text">
        <h2 class="mcphub-panel__title">{{ t('cap.extensionsHub.mcpHubPanelTitle') }}</h2>
        <p class="mcphub-panel__subtitle">{{ t('cap.extensionsHub.mcpSearchTitle') }}</p>
      </div>
      <span v-if="overview" class="mcphub-panel__pill mcphub-panel__mono">
        {{ t('cap.extensionsHub.mcpToolsCount') }}: {{ overview.mcphub.tool_count }}
      </span>
    </div>

    <div v-if="expanded || embedded" class="mcphub-panel__body">
      <div class="mcphub-panel__search-row">
        <q-input
          v-model="query"
          dense
          outlined
          clearable
          class="mcphub-panel__input"
          :placeholder="t('cap.extensionsHub.mcpSearchPlaceholder')"
          :aria-label="t('cap.extensionsHub.mcpSearchTitle')"
          @keyup.enter="onSearch"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>
        <q-btn
          unelevated
          no-caps
          color="primary"
          :loading="searching"
          :disable="searching"
          :label="t('cap.extensionsHub.mcpSearchBtn')"
          @click="onSearch"
        />
      </div>

      <p v-if="errorMsg" class="mcphub-panel__error" role="alert">{{ errorMsg }}</p>

      <div v-if="parsed" class="mcphub-panel__results">
        <div v-if="parsed.tools.length" class="mcphub-panel__list">
          <div v-for="tool in parsed.tools" :key="tool.name" class="mcphub-panel__item">
            <div class="mcphub-panel__item-head">
              <span class="mcphub-panel__tool-name mcphub-panel__mono">{{ tool.name }}</span>
              <span v-if="tool.tier" class="mcphub-panel__pill">{{ tool.tier }}</span>
            </div>
            <p v-if="tool.description" class="mcphub-panel__tool-desc">{{ tool.description }}</p>
          </div>
        </div>

        <div v-else-if="parsed.catalogNames.length" class="mcphub-panel__chips">
          <span v-for="name in parsed.catalogNames" :key="name" class="mcphub-panel__pill mcphub-panel__mono">
            {{ name }}
          </span>
        </div>

        <div v-else class="mcphub-panel__empty">
          <p class="mcphub-panel__empty-text">{{ t('cap.extensionsHub.mcpNoMatch') }}</p>
          <div v-if="parsed.availableServers.length" class="mcphub-panel__chips">
            <span
              v-for="srv in parsed.availableServers"
              :key="srv.server"
              class="mcphub-panel__pill mcphub-panel__mono"
            >
              {{ srv.server }} ({{ srv.count }})
            </span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { fetchExtensionsOverview, searchMCPHubTools, type ExtensionsOverviewResponse } from '../extensions/api';

const props = withDefaults(defineProps<{ embedded?: boolean }>(), { embedded: false });

interface DiscoveredTool {
  name: string;
  description: string;
  tier?: string;
}

const { t } = useI18n();

const expanded = ref(props.embedded);
const query = ref('');
const searching = ref(false);
const errorMsg = ref('');
const overview = ref<ExtensionsOverviewResponse | null>(null);
const rawResult = ref<Record<string, unknown> | null>(null);

function loadOverview() {
  if (overview.value) return;
  void fetchExtensionsOverview()
    .then((res) => {
      overview.value = res;
    })
    .catch(() => undefined);
}

onMounted(() => {
  if (props.embedded) {
    loadOverview();
  }
});

function toggleExpand() {
  expanded.value = !expanded.value;
  if (expanded.value) {
    loadOverview();
  }
}

async function onSearch() {
  if (searching.value) return;
  searching.value = true;
  errorMsg.value = '';
  try {
    rawResult.value = await searchMCPHubTools((query.value ?? '').trim());
  } catch (err) {
    errorMsg.value = `${t('cap.extensionsHub.actionFailed')}: ${err instanceof Error ? err.message : String(err)}`;
  } finally {
    searching.value = false;
  }
}

const parsed = computed(() => {
  const res = rawResult.value;
  if (!res) return null;
  const tools: DiscoveredTool[] = [];
  if (Array.isArray(res.detailed)) {
    for (const item of res.detailed) {
      if (item && typeof item === 'object') {
        const rec = item as Record<string, unknown>;
        tools.push({
          name: String(rec.name ?? ''),
          description: String(rec.description ?? ''),
          tier: t('cap.extensionsHub.mcpTierDetailed'),
        });
      }
    }
  }
  if (Array.isArray(res.more)) {
    for (const item of res.more) {
      if (item && typeof item === 'object') {
        const rec = item as Record<string, unknown>;
        tools.push({
          name: String(rec.name ?? ''),
          description: String(rec.summary ?? ''),
          tier: t('cap.extensionsHub.mcpTierSummary'),
        });
      }
    }
  }
  const catalogNames = Array.isArray(res.tools) ? res.tools.map((x) => String(x)) : [];
  const availableServers: Array<{ server: string; count: number }> = [];
  if (res.available && typeof res.available === 'object' && !Array.isArray(res.available)) {
    for (const [server, list] of Object.entries(res.available as Record<string, unknown>)) {
      availableServers.push({ server, count: Array.isArray(list) ? list.length : 0 });
    }
  }
  return { tools, catalogNames, availableServers };
});
</script>

<style scoped>
.mcphub-panel {
  margin-top: var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  background: var(--nt-bg-1);
  border: 1px solid var(--nt-border-1);
}

.mcphub-panel--embedded {
  margin-top: 0;
}

.mcphub-panel__embedded-head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3) var(--nt-space-4);
}

.mcphub-panel__head {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  width: 100%;
  padding: var(--nt-space-3) var(--nt-space-4);
  background: transparent;
  border: 0;
  border-radius: var(--nt-radius-l);
  color: var(--nt-text-1);
  text-align: left;
  cursor: pointer;
}

.mcphub-panel__head:hover {
  background: var(--nt-tile-hover);
}

.mcphub-panel__head:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.mcphub-panel__icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
}

.mcphub-panel__head-text {
  flex: 1;
  min-width: 0;
}

.mcphub-panel__title {
  margin: 0;
  font-size: var(--nt-fs-panel);
  font-weight: 600;
  color: var(--nt-text-0);
}

.mcphub-panel__subtitle {
  margin: var(--nt-space-1) 0 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.mcphub-panel__chevron {
  flex: none;
  color: var(--nt-text-2);
}

.mcphub-panel__body {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3) var(--nt-space-4) var(--nt-space-4);
  border-top: 1px solid var(--nt-border-1);
}

.mcphub-panel__search-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.mcphub-panel__input {
  flex: 1 1 240px;
}

.mcphub-panel__error {
  margin: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  border: 1px solid color-mix(in srgb, var(--nt-danger) 45%, transparent);
  color: var(--nt-danger);
  font-size: var(--nt-fs-caption);
}

.mcphub-panel__list {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  max-height: 360px;
  overflow-y: auto;
}

.mcphub-panel__item {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  padding: var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
}

.mcphub-panel__item-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.mcphub-panel__tool-name {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.mcphub-panel__tool-desc {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
  max-width: 72ch;
}

.mcphub-panel__chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--nt-space-2);
}

.mcphub-panel__pill {
  padding: var(--nt-space-1) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-bg-2);
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-micro);
}

.mcphub-panel__empty {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
}

.mcphub-panel__empty-text {
  margin: 0;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.mcphub-panel__mono {
  font-family: var(--nt-font-mono);
  font-variant-numeric: tabular-nums;
}
</style>
