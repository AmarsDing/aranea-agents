<template>
  <nav class="bz-rail" :aria-label="title">
    <div class="bz-rail__head">
      <span class="bz-rail__title">{{ title }}</span>
      <span v-if="total !== undefined" class="bz-rail__total bz-num">{{ total }}</span>
      <slot name="head-action" />
    </div>

    <div v-if="entries.length" class="bz-rail__entries">
      <button
        v-for="entry in entries"
        :key="entry.key"
        type="button"
        class="bz-nv"
        :class="{ 'bz-nv--on': selected === entry.key }"
        :aria-current="selected === entry.key ? 'true' : undefined"
        :title="entry.label"
        @click="emit('select', entry.key)"
      >
        <q-icon :name="entry.icon" size="16px" class="bz-nv__lead-icon" aria-hidden="true" />
        <span class="bz-nv__name">{{ entry.label }}</span>
        <span v-if="entry.count !== undefined" class="bz-nv__n bz-num">{{ entry.count }}</span>
      </button>
    </div>

    <div v-if="companies.length" class="bz-rail__org">
      <div v-if="sectionLabel || companies.length > 1" class="bz-sect">
        <span>{{ sectionLabel }}</span>
        <button
          v-if="companies.length > 1"
          type="button"
          class="bz-sect__toggle"
          :title="allExpanded ? t('agentRoster.collapseAll') : t('agentRoster.expandAll')"
          :aria-label="allExpanded ? t('agentRoster.collapseAll') : t('agentRoster.expandAll')"
          @click="toggleAll"
        >
          <q-icon :name="allExpanded ? 'unfold_less' : 'unfold_more'" size="14px" aria-hidden="true" />
        </button>
      </div>

      <div v-if="showTreeFilter" class="bz-rail__filter">
        <q-icon name="search" size="14px" class="bz-rail__filter-ic" aria-hidden="true" />
        <input
          v-model.trim="treeQuery"
          type="text"
          class="bz-rail__filter-input"
          :placeholder="t('agentRoster.filterOrg')"
          :aria-label="t('agentRoster.filterOrg')"
        />
        <button
          v-if="treeQuery"
          type="button"
          class="bz-rail__filter-clear"
          :aria-label="t('agentRoster.clearFilters')"
          @click="treeQuery = ''"
        >
          <q-icon name="close" size="13px" aria-hidden="true" />
        </button>
      </div>

      <div class="bz-rail__tree">
        <div v-for="company in filteredCompanies" :key="company.id" class="bz-co">
          <div class="bz-co__row">
            <button
              type="button"
              class="bz-co__toggle"
              :class="{ 'bz-co__toggle--open': isOpen(company.id) }"
              :aria-expanded="isOpen(company.id)"
              :aria-label="
                t(isOpen(company.id) ? 'agentRoster.collapse' : 'agentRoster.expand', { name: company.name })
              "
              @click="toggle(company.id)"
            >
              <q-icon name="chevron_right" size="16px" aria-hidden="true" />
            </button>
            <button
              type="button"
              class="bz-nv bz-nv--co"
              :class="{ 'bz-nv--on': selected === company.id, 'bz-nv--off': !company.enabled }"
              :aria-current="selected === company.id ? 'true' : undefined"
              :title="company.name"
              @click="pickCompany(company.id)"
            >
              <span class="bz-nv__name">{{ company.name }}</span>
              <span v-if="company.count !== undefined" class="bz-nv__n bz-num">{{ company.count }}</span>
            </button>
          </div>
          <div v-if="isOpen(company.id)" class="bz-co__depts">
            <button
              v-for="dept in company.departments"
              :key="dept.id"
              type="button"
              class="bz-nv bz-nv--dept"
              :class="{ 'bz-nv--on': selected === dept.id, 'bz-nv--off': !dept.enabled }"
              :aria-current="selected === dept.id ? 'true' : undefined"
              :title="dept.name"
              @click="emit('select', dept.id)"
            >
              <q-icon v-if="dept.icon" :name="dept.icon" size="14px" class="bz-nv__icon" aria-hidden="true" />
              <span class="bz-nv__name">{{ dept.name }}</span>
              <span v-if="dept.tag" class="bz-vac" :title="dept.tagTitle">{{ dept.tag }}</span>
              <span v-if="dept.count !== undefined" class="bz-nv__n bz-num">{{ dept.count }}</span>
            </button>
            <p v-if="!company.departments.length" class="bz-rail__empty">{{ emptyDeptText }}</p>
          </div>
        </div>
        <p v-if="treeQuery && !filteredCompanies.length" class="bz-rail__empty">
          {{ t('agentRoster.filterOrgEmpty') }}
        </p>
      </div>
    </div>

    <div v-if="$slots.foot" class="bz-rail__foot"><slot name="foot" /></div>
  </nav>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { TreeRailCompany, TreeRailEntry } from './treeRail';

const props = withDefaults(
  defineProps<{
    title: string;
    total?: number;
    entries?: TreeRailEntry[];
    sectionLabel?: string;
    companies: TreeRailCompany[];
    selected: string;
    emptyDeptText?: string;
  }>(),
  { total: undefined, entries: () => [], sectionLabel: '', emptyDeptText: '' },
);
const emit = defineEmits<{ select: [key: string] }>();
const { t } = useI18n();

const treeQuery = ref('');

const totalDeptCount = computed(() => props.companies.reduce((sum, c) => sum + c.departments.length, 0));
const showTreeFilter = computed(() => props.companies.length + totalDeptCount.value >= 8);

const filteredCompanies = computed(() => {
  const q = treeQuery.value.toLowerCase();
  if (!q) return props.companies;
  const rows: TreeRailCompany[] = [];
  for (const c of props.companies) {
    const companyHit = c.name.toLowerCase().includes(q);
    const matchedDepts = companyHit ? c.departments : c.departments.filter((d) => d.name.toLowerCase().includes(q));
    if (companyHit || matchedDepts.length > 0) {
      rows.push({ ...c, departments: matchedDepts });
    }
  }
  return rows;
});

// 只展开当前选中项所在的公司（四家公司全展开有四十多行），手动展开的保留
const open = ref(new Set<string>());
watch(
  () => [props.selected, props.companies.length] as const,
  () => {
    const id = props.companies.find(
      (c) => c.id === props.selected || c.departments.some((d) => d.id === props.selected),
    )?.id;
    if (id && !open.value.has(id)) open.value = new Set([...open.value, id]);
  },
  { immediate: true },
);

const allExpanded = computed(() => props.companies.length > 0 && props.companies.every((c) => open.value.has(c.id)));

const isOpen = (id: string) => Boolean(treeQuery.value) || open.value.has(id);

function toggle(id: string) {
  const next = new Set(open.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  open.value = next;
}

function toggleAll() {
  if (allExpanded.value) {
    open.value = new Set();
  } else {
    open.value = new Set(props.companies.map((c) => c.id));
  }
}

function pickCompany(id: string) {
  if (!open.value.has(id)) toggle(id);
  emit('select', id);
}
</script>
