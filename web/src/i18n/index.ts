import { createI18n } from 'vue-i18n';
import zh from './locales/zh-CN';
import en from './locales/en-US';
import { uiShellEn, uiShellZh } from './locales/ui-shell';
import { uiDomainsEn, uiDomainsZh } from './locales/ui-domains';
import { uiCapabilityEn, uiCapabilityZh } from './locales/ui-capability';
import { uiConnectEn, uiConnectZh } from './locales/ui-connect';
import { uiOpsEn, uiOpsZh } from './locales/ui-ops';
import { uiLibraryEn, uiLibraryZh } from './locales/ui-library';
import { uiMemoryEn, uiMemoryZh } from './locales/ui-memory';
import { uiExecutionWorkflowsEn, uiExecutionWorkflowsZh } from './locales/ui-execution-workflows';

const saved = typeof localStorage !== 'undefined' ? localStorage.getItem('locale') : null;
const defaultLocale = saved === 'en-US' || saved === 'zh-CN' ? saved : 'zh-CN';

export const i18n = createI18n({
  legacy: false,
  locale: defaultLocale,
  fallbackLocale: 'zh-CN',
  globalInjection: true,
  messages: {
    'zh-CN': {
      ...zh,
      ...uiExecutionWorkflowsZh,
      shell: uiShellZh,
      domains: uiDomainsZh,
      connect: uiConnectZh,
      ops: uiOpsZh,
      cap: uiCapabilityZh,
      library: uiLibraryZh,
      memoryPage: uiMemoryZh,
    },
    'en-US': {
      ...en,
      ...uiExecutionWorkflowsEn,
      shell: uiShellEn,
      domains: uiDomainsEn,
      connect: uiConnectEn,
      ops: uiOpsEn,
      cap: uiCapabilityEn,
      library: uiLibraryEn,
      memoryPage: uiMemoryEn,
    },
  },
});

export type AppLocale = 'zh-CN' | 'en-US';
