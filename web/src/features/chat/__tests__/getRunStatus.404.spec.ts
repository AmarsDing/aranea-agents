import { describe, expect, it, vi, beforeEach } from 'vitest';
import { AxiosError } from 'axios';

const chatServiceMock = vi.hoisted(() => ({
  GetRunStatus: vi.fn(),
}));

vi.mock('../../../services', () => ({
  createChatService: () => chatServiceMock,
}));

import { getRunStatus, isRunNotFoundError } from '../api';

describe('getRunStatus 404 handling', () => {
  beforeEach(() => {
    chatServiceMock.GetRunStatus.mockReset();
  });

  it('treats backend 404 "no run found for session" as idle instead of throwing', async () => {
    const err = new AxiosError('Request failed with status code 404', 'ERR_BAD_REQUEST', undefined, undefined, {
      status: 404,
      statusText: 'Not Found',
      headers: {},
      config: {} as never,
      data: { code: 404, reason: 'CHAT_NOT_FOUND', message: 'no run found for session' },
    });
    chatServiceMock.GetRunStatus.mockRejectedValueOnce(err);

    const result = await getRunStatus('sess-old');
    expect(isRunNotFoundError(err)).toBe(true);
    expect(result).toEqual({
      runId: '',
      status: 'idle',
      errorMessage: '',
      updatedAt: '',
    });
  });

  it('still throws on real network or 5xx errors so genuine sync failures surface', async () => {
    const err = new AxiosError('Internal Server Error', 'ERR_BAD_RESPONSE', undefined, undefined, {
      status: 500,
      statusText: 'Internal Server Error',
      headers: {},
      config: {} as never,
      data: { code: 500, reason: 'INTERNAL', message: 'db unavailable' },
    });
    chatServiceMock.GetRunStatus.mockRejectedValueOnce(err);

    expect(isRunNotFoundError(err)).toBe(false);
    await expect(getRunStatus('sess-broken')).rejects.toThrow();
  });
});
