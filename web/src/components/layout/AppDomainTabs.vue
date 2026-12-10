<template>
  <!--
    顶栏第二行。工作台、看板：本模块的一级菜单页签横向排开（支持鼠标长按拖动调整顺序并持久化记忆）；
    Harness 的页面在二级侧栏里，这里不重复。
    当前页面有子页（运行记录、审计、合并前的旧页面等）时，下面再出一行子页签。
    #app-tab-actions：页面把自己的少量操作用 <Teleport defer> 放到这一行右边，不再单独占一行页头。
  -->
  <nav
    class="app-domain-tabs"
    :class="{ 'app-domain-tabs--sub': !showTabs }"
    :aria-label="trail ? t(trail.domain.labelKey) : t('shell.nav.modules')"
  >
    <div v-if="trail && showTabs" class="app-domain-tabs__row">
      <ul
        ref="tabListEl"
        class="app-domain-tabs__list"
        :class="{ 'app-domain-tabs__list--dragging': Boolean(draggingPath) }"
        role="list"
      >
        <li
          v-for="(page, index) in orderedPrimaries"
          :key="page.to"
          class="app-domain-tabs__item"
          :data-tab-path="page.to"
          @mousedown="onTabMouseDown($event, page.to)"
          @mouseenter="onTabMouseEnter(index)"
        >
          <router-link
            :to="page.to"
            draggable="false"
            class="app-domain-tabs__tab"
            :title="tabTitle(index)"
            :aria-keyshortcuts="index < 9 ? `Alt+${index + 1}` : undefined"
            :class="{
              'app-domain-tabs__tab--active': page.to === trail.primary.to,
              'app-domain-tabs__tab--dragging': draggingPath === page.to,
            }"
            :aria-current="page.to === trail.primary.to && !trail.child ? 'page' : undefined"
            @dragstart.prevent
            @click.capture="onTabClickCapture"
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
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import type { DomainPrimary, DomainTrail, NavDomain } from '../../config/navDomains';
import {
  applyPrimaryTabOrder,
  readPrimaryTabOrder,
  reorderPathList,
  writePrimaryTabOrder,
} from '../../config/primaryTabOrder';

const LONG_PRESS_MS = 180;
const MOVE_CANCEL_PX = 6;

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

const tabListEl = ref<HTMLUListElement | null>(null);
const savedOrder = ref<string[]>([]);
const draggingPath = ref('');
let suppressClick = false;
let suppressTimer: ReturnType<typeof setTimeout> | null = null;
let pressTimer: ReturnType<typeof setTimeout> | null = null;
let pendingPath = '';
let pressStartX = 0;
let pressStartY = 0;

const showTabs = computed(
  () =>
    (props.trail?.domain.module === 'workbench' || props.trail?.domain.module === 'board') &&
    (props.trail?.domain.primaries.length ?? 0) > 1,
);

watch(
  () => props.trail?.domain.key,
  (domainKey) => {
    savedOrder.value = domainKey ? readPrimaryTabOrder(domainKey) : [];
  },
  { immediate: true },
);

const orderedPrimaries = computed<DomainPrimary[]>(() => {
  const primaries = props.trail?.domain.primaries ?? [];
  return applyPrimaryTabOrder(primaries, savedOrder.value);
});

function tabTitle(index: number): string {
  const hint = t('shell.nav.tab.dragReorderHint');
  return index < 9 ? `Alt+${index + 1} · ${hint}` : hint;
}

function clearPressTimer() {
  if (pressTimer) {
    clearTimeout(pressTimer);
    pressTimer = null;
  }
}

function commitMoveToIndex(targetIndex: number) {
  const active = draggingPath.value;
  const domainKey = props.trail?.domain.key;
  if (!active || !domainKey) return;
  const curPaths = orderedPrimaries.value.map((p) => p.to);
  const nextPaths = reorderPathList(curPaths, active, targetIndex);
  if (nextPaths.join('|') !== curPaths.join('|')) {
    savedOrder.value = nextPaths;
    writePrimaryTabOrder(domainKey, nextPaths);
  }
}

function onTabMouseDown(event: MouseEvent, path: string) {
  if (event.button !== 0 || orderedPrimaries.value.length <= 1) return;
  clearPressTimer();
  pendingPath = path;
  pressStartX = event.clientX;
  pressStartY = event.clientY;
  pressTimer = setTimeout(() => {
    pressTimer = null;
    draggingPath.value = pendingPath;
    suppressClick = true;
  }, LONG_PRESS_MS);
}

function onTabMouseEnter(targetIndex: number) {
  if (!draggingPath.value) return;
  commitMoveToIndex(targetIndex);
}

function onWindowMouseMove(event: MouseEvent) {
  if (pressTimer) {
    const dx = Math.abs(event.clientX - pressStartX);
    const dy = Math.abs(event.clientY - pressStartY);
    if (dx > MOVE_CANCEL_PX || dy > MOVE_CANCEL_PX) {
      clearPressTimer();
      pendingPath = '';
    }
    return;
  }
  if (!draggingPath.value || !tabListEl.value) return;
  const items = Array.from(tabListEl.value.querySelectorAll<HTMLLIElement>('li[data-tab-path]'));
  for (let i = 0; i < items.length; i++) {
    const rect = items[i].getBoundingClientRect();
    if (rect.width <= 0) continue;
    if (event.clientX >= rect.left && event.clientX <= rect.right) {
      commitMoveToIndex(i);
      break;
    }
  }
}

function finishDrag() {
  clearPressTimer();
  pendingPath = '';
  if (draggingPath.value) {
    const domainKey = props.trail?.domain.key;
    if (domainKey) {
      writePrimaryTabOrder(
        domainKey,
        orderedPrimaries.value.map((p) => p.to),
      );
    }
    draggingPath.value = '';
    if (suppressTimer) clearTimeout(suppressTimer);
    suppressTimer = setTimeout(() => {
      suppressClick = false;
      suppressTimer = null;
    }, 80);
  }
}

function onTabClickCapture(event: MouseEvent) {
  if (suppressClick || draggingPath.value) {
    event.preventDefault();
    event.stopPropagation();
    suppressClick = false;
  }
}

function isBlockedShortcutTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return target.isContentEditable || Boolean(target.closest('[contenteditable="true"], .xterm'));
}

// Alt+1…9 直接切到当前显示顺序下的第 n 个页签或 AI 底座当前领域内第 n 个可见页面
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
    targetPath = orderedPrimaries.value[idx]?.to;
  } else if (trail.domain.module === 'harness' && props.harnessDomains.length > 0) {
    targetPath = props.harnessDomains[idx]?.primaries[0]?.to;
  }
  if (!targetPath) return;
  event.preventDefault();
  void router.push(targetPath);
}

onMounted(() => {
  window.addEventListener('keydown', onKey);
  window.addEventListener('mousemove', onWindowMouseMove);
  window.addEventListener('mouseup', finishDrag);
  window.addEventListener('blur', finishDrag);
});

onUnmounted(() => {
  clearPressTimer();
  if (suppressTimer) clearTimeout(suppressTimer);
  window.removeEventListener('keydown', onKey);
  window.removeEventListener('mousemove', onWindowMouseMove);
  window.removeEventListener('mouseup', finishDrag);
  window.removeEventListener('blur', finishDrag);
});
</script>
