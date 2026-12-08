import { onActivated, onBeforeUnmount, onDeactivated, onMounted, ref } from 'vue';

/**
 * Skill/工具与记忆 Tab 页内锚点导航：IntersectionObserver scrollspy + 平滑滚动定位。
 * - 支持外层 q-tab-panels keep-alive（deactivated 时暂停监听，activated 时恢复）
 * - 点击导航项触发平滑滚动期间锁定 activeId，避免途经中间分区时高亮来回跳动
 * - 触发线对齐 scroll-margin-top（192px），底部收窄避免多区同时命中
 */
export function useSkillsTabNav(sectionIds: string[]) {
  const activeId = ref(sectionIds[0] ?? '');
  let observer: IntersectionObserver | null = null;
  let rafId: number | null = null;
  let scrollLockTimer: ReturnType<typeof setTimeout> | null = null;
  let programmaticScrollLocked = false;
  let attached = false;

  function unlockProgrammaticScroll() {
    programmaticScrollLocked = false;
    if (scrollLockTimer !== null) {
      clearTimeout(scrollLockTimer);
      scrollLockTimer = null;
    }
  }

  function selectSection(id: string) {
    activeId.value = id;
    const el = document.getElementById(id);
    if (!el) return;

    const prefersReducedMotion =
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches;

    if (!prefersReducedMotion) {
      programmaticScrollLocked = true;
      if (scrollLockTimer !== null) clearTimeout(scrollLockTimer);
      // 平滑滚动结束后立即解锁，并设 650ms 兜底超时（兼容不支持 scrollend 的浏览器）
      window.addEventListener('scrollend', unlockProgrammaticScroll, { once: true });
      scrollLockTimer = setTimeout(unlockProgrammaticScroll, 650);
    }

    el.scrollIntoView({ behavior: prefersReducedMotion ? 'auto' : 'smooth', block: 'start' });
  }

  /** 滚到页底时末区可能够不到触发线，兜底激活最后一项（rAF 节流）。 */
  function onScroll() {
    if (programmaticScrollLocked || rafId !== null) return;
    rafId = window.requestAnimationFrame(() => {
      rafId = null;
      if (programmaticScrollLocked) return;
      if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4) {
        activeId.value = sectionIds[sectionIds.length - 1] ?? activeId.value;
      }
    });
  }

  function attach() {
    if (attached) return;
    attached = true;
    const sections = sectionIds
      .map((id) => document.getElementById(id))
      .filter((el): el is HTMLElement => Boolean(el));
    if (sections.length && typeof IntersectionObserver !== 'undefined') {
      observer = new IntersectionObserver(
        (entries) => {
          if (programmaticScrollLocked) return;
          for (const entry of entries) {
            if (entry.isIntersecting) activeId.value = entry.target.id;
          }
        },
        { rootMargin: '-180px 0px -65% 0px', threshold: 0 },
      );
      for (const el of sections) observer.observe(el);
    }
    window.addEventListener('scroll', onScroll, { passive: true });
  }

  function detach() {
    if (!attached) return;
    attached = false;
    unlockProgrammaticScroll();
    window.removeEventListener('scrollend', unlockProgrammaticScroll);
    if (rafId !== null) {
      window.cancelAnimationFrame(rafId);
      rafId = null;
    }
    observer?.disconnect();
    observer = null;
    window.removeEventListener('scroll', onScroll);
  }

  onMounted(attach);
  onActivated(() => {
    if (window.scrollY <= 120 && sectionIds[0]) {
      activeId.value = sectionIds[0];
    }
    attach();
  });
  onDeactivated(detach);
  onBeforeUnmount(detach);

  return { activeId, selectSection };
}
