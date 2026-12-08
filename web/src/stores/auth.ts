import { defineStore } from 'pinia';
import { getCurrentAdmin, loginAdminByEmail, loginAdminByUsername, logoutAdmin } from '../features/admin/api';
import type { AdminSession } from '../features/admin/types';
import { clearServerDownNotify } from '../features/heartbeat/useServerHeartbeat';
import { clearAuthToken, setAuthToken } from '../services/authToken';
import { isBackendSameOriginAsPage, isWsSameOriginAsPage } from '../config/runtime';
import { clearChatDrafts } from '../features/chat/chatDraftPersistence';
import { useNavStore } from './nav';

export type AuthIdentityMode = 'username' | 'email';

/** 只有跨源部署（Tauri / frp）才需要把 JWT 交给脚本；同源只靠 HttpOnly Cookie。 */
function shouldPersistAuthToken(): boolean {
  return !isBackendSameOriginAsPage() || !isWsSameOriginAsPage();
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    user: null as AdminSession | null,
    sessionChecked: false,
    loginLoading: false,
  }),
  getters: {
    /** Platform admin (access=admin) — required to opt into Native runtime_engine. */
    isPlatformAdmin(state): boolean {
      return (
        String(state.user?.access ?? '')
          .trim()
          .toLowerCase() === 'admin'
      );
    },
    displayLabel(state): string {
      if (!state.user) return '';
      const n = state.user.name?.trim();
      if (n) return n;
      const e = state.user.email?.trim();
      return e || `id:${state.user.id}`;
    },
    avatarLetter(state): string {
      const s = (state.user?.name || state.user?.email || '?').trim();
      return s ? s.slice(0, 1).toUpperCase() : '?';
    },
  },
  actions: {
    async ensureSession() {
      if (this.sessionChecked) return;
      // A3：升级前登录留下的同源 token 仍在 localStorage，这里顺手清掉（Cookie 足够）。
      if (!shouldPersistAuthToken()) clearAuthToken();
      try {
        this.user = await getCurrentAdmin();
      } catch {
        this.user = null;
      }
      this.sessionChecked = true;
      if (this.user) clearServerDownNotify();
    },

    forceRecheckSession() {
      this.sessionChecked = false;
    },

    async login(mode: AuthIdentityMode, identity: string, password: string, options?: { silent?: boolean }) {
      const id = identity.trim();
      const pw = password;
      if (!id || !pw) {
        throw new Error('identity and password required');
      }
      this.loginLoading = true;
      try {
        this.user =
          mode === 'email' ? await loginAdminByEmail(id, pw, options) : await loginAdminByUsername(id, pw, options);
        // P2 (mobile): only persist the login JWT to localStorage for cross-origin
        // deployments (Tauri / frp) where HttpOnly cookies are unavailable.
        // Same-origin deployments rely solely on HttpOnly cookies so JS cannot read the token.
        if (this.user?.token && shouldPersistAuthToken()) {
          setAuthToken(this.user.token);
        } else {
          clearAuthToken();
        }
        this.sessionChecked = true;
        // P1-7: 换账号/重新登录必须丢弃上一个会话的菜单白名单。
        useNavStore().reset();
        clearServerDownNotify();
      } finally {
        this.loginLoading = false;
      }
    },

    async logout() {
      try {
        await logoutAdmin();
      } catch {
        // still clear client state even if revoke fails (e.g. expired cookie)
      }
      clearChatDrafts();
      clearAuthToken();
      this.user = null;
      this.sessionChecked = true;
      // P1-7: 菜单白名单随会话一起失效。
      useNavStore().reset();
    },
  },
});
