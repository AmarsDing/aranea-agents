import { describe, expect, it } from 'vitest';
import { canManageExtensions } from '../permissions';

describe('canManageExtensions', () => {
  it('allows when nav permissions are not yet loaded (dev bypass / degraded bootstrap)', () => {
    expect(canManageExtensions([], false)).toBe(true);
  });

  it('allows superadmin and matching coding/system permissions when loaded', () => {
    expect(canManageExtensions(['*'], true)).toBe(true);
    expect(canManageExtensions(['coding.*'], true)).toBe(true);
    expect(canManageExtensions(['coding.manage'], true)).toBe(true);
    expect(canManageExtensions(['system.*'], true)).toBe(true);
    expect(canManageExtensions(['system.setting'], true)).toBe(true);
  });

  it('denies when loaded and none of the required permissions are present', () => {
    expect(canManageExtensions([], true)).toBe(false);
    expect(canManageExtensions(['model.route', 'channel.read', 'mcp.read'], true)).toBe(false);
  });
});
