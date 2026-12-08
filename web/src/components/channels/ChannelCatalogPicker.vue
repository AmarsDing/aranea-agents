<template>
  <div class="ch-catalog-picker">
    <div v-if="groups.length > 1" class="ch-catalog-picker__filter">
      <div class="cap-seg" role="group" :aria-label="t('channelEditor.pickPlatformTitle')">
        <button type="button" :aria-pressed="activeGroup === ''" @click="activeGroup = ''">
          {{ t('connect.channels.allGroups') }}
          <span class="ch-seg-count cx-num">{{ catalog.length }}</span>
        </button>
        <button
          v-for="group in groups"
          :key="group.name"
          type="button"
          :aria-pressed="activeGroup === group.name"
          @click="activeGroup = group.name"
        >
          {{ group.name }}
          <span class="ch-seg-count cx-num">{{ group.count }}</span>
        </button>
      </div>
    </div>

    <div class="channel-catalog-grid">
      <button
        v-for="item in filteredCatalog"
        :key="item.type"
        type="button"
        :class="[
          'catalog-card',
          {
            'catalog-card--selected': item.type === modelValue,
            'catalog-card--disabled': !item.bundled,
          },
        ]"
        :disabled="!item.bundled"
        :aria-pressed="item.type === modelValue"
        @click="item.bundled && $emit('update:modelValue', item.type)"
      >
        <channel-platform-avatar :type="item.type" :label="item.label" size="32px" fallback-color="grey-8" />
        <div class="catalog-card__main min-width-0">
          <div class="catalog-card__title-row">
            <span class="catalog-card__title">{{ item.label }}</span>
            <q-icon
              v-if="item.type === modelValue"
              name="check_circle"
              size="16px"
              class="catalog-card__check"
              aria-hidden="true"
            />
            <span v-else-if="!item.bundled" class="catalog-card__badge">{{ t('channelEditor.comingSoon') }}</span>
          </div>
          <div class="catalog-card__meta">
            <span class="catalog-card__group">{{ item.group }}</span>
            <span class="catalog-card__dot" aria-hidden="true">·</span>
            <span class="catalog-card__modes" translate="no">{{ item.receive_modes.join(' / ') }}</span>
          </div>
        </div>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import ChannelPlatformAvatar from './ChannelPlatformAvatar.vue';
import type { ChannelTypeItem } from '../../features/channels/types';

const { t } = useI18n();

const props = defineProps<{
  catalog: ChannelTypeItem[];
  modelValue: string;
}>();

defineEmits<{
  'update:modelValue': [value: string];
}>();

const activeGroup = ref('');

const sortedCatalog = computed(() => [...props.catalog].sort((a, b) => a.sort_order - b.sort_order));

const groups = computed(() => {
  const counts = new Map<string, number>();
  for (const item of sortedCatalog.value) {
    const name = item.group || '—';
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return [...counts.entries()].map(([name, count]) => ({ name, count }));
});

const filteredCatalog = computed(() => {
  if (!activeGroup.value) return sortedCatalog.value;
  return sortedCatalog.value.filter((item) => (item.group || '—') === activeGroup.value);
});
</script>
