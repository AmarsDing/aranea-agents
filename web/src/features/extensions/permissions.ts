const EXTENSIONS_ADMIN_PERMISSIONS = new Set(['*', 'coding.*', 'coding.manage', 'system.*', 'system.setting']);

/**
 * Mirrors backend `ExtensionsEndpoints.requireAuthenticatedAdmin`
 * (`internal/server/extensions_http.go:124-125`).
 *
 * Allows display when `!loaded` (dev auth bypass or degraded menu bootstrap)
 * so the backend stays the hard enforcement boundary; hides the panels when
 * `loaded` and the principal lacks both `coding.manage` and `system.setting`.
 */
export function canManageExtensions(permissions: readonly string[], loaded: boolean): boolean {
  if (!loaded) return true;
  return permissions.some((code) => EXTENSIONS_ADMIN_PERMISSIONS.has(code));
}
