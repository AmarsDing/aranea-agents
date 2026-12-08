import { defineBoot } from '#q-app/wrappers';
import { i18n } from '../i18n';
import { startAppVersionWatch } from '../features/app/appVersionWatch';

// 发版后提示刷新：开发环境由 Vite HMR 负责，不检查
export default defineBoot(() => {
  if (import.meta.env.DEV) return;
  startAppVersionWatch(() => ({
    message: i18n.global.t('common.newVersion.message'),
    reload: i18n.global.t('common.newVersion.reload'),
  }));
});
