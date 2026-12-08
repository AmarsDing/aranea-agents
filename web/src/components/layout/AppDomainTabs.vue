<template>
  <!--
    顶栏第二行。工作台、看板：本模块的页签横向排开；Harness 的页面在二级侧栏里，这里不重复。
    当前页面有子页（运行记录、审计、合并前的旧页面等）时，下面再出一行子页签。
    #app-tab-actions：页面把自己的少量操作（选公司、导入、新建）用 <Teleport defer> 放到这一行右边，
    不再单独占一行页头。
  -->
  <!-- Harness / 壳层 / 无 trail 页面没有子页签时也渲染这一行，页面才有 #app-tab-actions 可放操作；没有内容时由样式收起 -->
  <nav
    class="app-domain-tabs"
    :class="{ 'app-domain-tabs--sub': !showTabs }"
    :aria-label="trail ? t(trail.domain.labelKey) : t('shell.nav.modules')"
  >
    <div v-if="trail && showTabs" class="app-domain-tabs__row">
      <ul class="app-domain-tabs__list" role="list">
        <li v-for="(page, index) in trail.domain.primaries" :key="page.to">
          <router-link
            :to="page.to"
            class="app-domain-tabs__tab"
            :title="index < 9 ? `Alt+${index + 1}` : undefined"
            :aria-keyshortcuts="index < 9 ? `Alt+${index + 1}` : undefined"
            :class="{ 'app-domain-tabs__tab--active': page.to === trail.primary.to }"
            :aria-current="page.to === trail.primary.to && !trail.child ? 'page' : undefined"
          >
            <span>{{ t(page.tabLabelKey) }}</span>
            <span v-if="page.badgeKey" class="app-domain-tabs__badge">{{ t(page.badgeKey) }}</span>
          </router-link>
        </li>
      </ul>
    </div>
    <div id="app-tab-actions" class="app-domain-tabs__actions" />
    <ul v-if="trail && trail.primary.children.length" class="app-domain-tabs__sub" role="list">
      <li>
        <router-link
          :to="trail.primary.to"
          class="app-domain-tabs__subtab"
          :class="{ 'app-domain-tabs__subtab--active': !trail.child }"
          :aria-current="!trail.child ? 'page' : undefined"
        >
          {{
            trail.primary.overviewLabelKey
              ? t(trail.primary.overviewLabelKey)
              : t('shell.nav.tab.overviewOf', { name: t(trail.primary.tabLabelKey) })
          }}
          <q-tooltip v-if="trail.primary.tooltipKey" :delay="300">{{ t(trail.primary.tooltipKey) }}</q-tooltip>
        </router-link>
      </li>
      <li v-for="child in trail.primary.children" :key="child.to">
        <router-link
          :to="child.to"
          class="app-domain-tabs__subtab"
          :class="{ 'app-domain-tabs__subtab--active': trail.child?.to === child.to }"
          :aria-current="trail.child?.to === child.to ? 'page' : undefined"
        >
          {{ t(child.tabLabelKey) }}
          <q-tooltip v-if="child.tooltipKey" :delay="300">{{ t(child.tooltipKey) }}</q-tooltip>
        </router-link>
      </li>
    </ul>
  </nav>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import type { DomainTrail, NavDomain } from '../../config/navDomains';

const props = withDefaults(
  defineProps<{
    trail: DomainTrail | null;
    harnessDomains?: readonly NavDomain[];
  }>(),
  {
    harnessDomains: () => [],
  },
);

const { t } = useI18n();

const router = useRouter();

const showTabs = computed(
  () =>
    (props.trail?.domain.module === 'workbench' || props.trail?.domain.module === 'board') &&
    (props.trail?.domain.primaries.length ?? 0) > 1,
);

function isBlockedShortcutTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return target.isContentEditable || Boolean(target.closest('[contenteditable="true"], .xterm'));
}

// Alt+1…9 直接切到第 n 个页签或 AI 底座当前领域内第 n 个可见页面；/fleet 运行台内直接放行给终端/面板使用
function onKey(event: KeyboardEvent) {
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (!/^[1-9]$/.test(event.key)) return;
  const currentPath = router.currentRoute?.value?.path ?? props.trail?.child?.to ?? props.trail?.primary.to ?? '';
  if (currentPath.startsWith('/fleet')) return;
  if (isBlockedShortcutTarget(event.target) || document.querySelector('.q-dialog')) return;
  const trail = props.trail;
  if (!trail) return;
  const idx = Number(event.key) - 1;
  let targetPath: string | undefined;
  if (showTabs.value || trail.domain.primaries.length > 1) {
    targetPath = trail.domain.primaries[idx]?.to;
  } else if (trail.domain.module === 'harness' && props.harnessDomains.length > 0) {
    targetPath = props.harnessDomains[idx]?.primaries[0]?.to;
  }
  if (!targetPath) return;
  event.preventDefault();
  void router.push(targetPath);
}
onMounted(() => window.addEventListener('keydown', onKey));
onUnmounted(() => window.removeEventListener('keydown', onKey));
</script>
