import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api/client';
import type { PullChange, PullResponse } from '@/api/contract.types';
import { db } from '@/data/db';
import { clearAllTables } from '@/data/testUtils';
import { useSessionStore } from '@/stores/useSessionStore';
import { statusFromSyncMeta, useSyncStore } from '@/stores/useSyncStore';
import { restoreFromServer } from './restore';
import { runSync } from './syncOrchestrator';

vi.mock('@/api/client', () => ({
  registerDevice: vi.fn(),
  pushMutations: vi.fn(),
  pullChanges: vi.fn(),
}));

const accountId = 'account-1';
const timestamp = '2026-10-25T00:00:00.000Z';

const vehicle = {
  entity_type: 'vehicle',
  entity_id: 'vehicle-1',
  operation: 'create',
  payload: {
    name: 'Known',
    plate_number: null,
    archived_at: null,
    deleted_at: null,
    due_soon_ratio: null,
  },
  server_seq: 1,
  server_synced_at: timestamp,
} as PullChange;

// What a future server sends to a client built before the entity existed.
const unknown = {
  ...vehicle,
  entity_type: 'tire_log',
  entity_id: 'tire-1',
  payload: { pressure: 2 },
  server_seq: 2,
} as unknown as PullChange;

function page(changes: PullChange[], next: number): PullResponse {
  return {
    account_id: accountId,
    changes,
    next_cursor: next,
    until_seq: 2,
    has_more: next < 2,
    server_time: timestamp,
  };
}

beforeEach(async () => {
  useSessionStore.getState().setAuthenticated({
    id: accountId,
    email: 'a@example.com',
    name: null,
    timezone: 'UTC',
    emailVerified: true,
  });
  vi.mocked(api.registerDevice).mockImplementation(async ({ device_id }) => ({
    account_id: accountId,
    device_id,
    registered_at: timestamp,
  }));
});

afterEach(async () => {
  vi.resetAllMocks();
  useSessionStore.getState().clear();
  useSyncStore.setState({ status: 'idle', lastSyncedAt: null, lastError: null });
  await clearAllTables();
});

describe('a change this app version does not understand', () => {
  it('stops the pull without moving the cursor past it', async () => {
    vi.mocked(api.pullChanges)
      .mockResolvedValueOnce(page([vehicle], 1))
      .mockResolvedValueOnce(page([unknown], 2));

    await expect(runSync()).rejects.toThrow('tire_log');

    // The page before it stays committed; the unknown change is fetched again later.
    expect(await db.vehicles.get('vehicle-1')).toBeDefined();
    expect(await db.syncMeta.get(accountId)).toMatchObject({
      lastSeenSeq: 1,
      lastSyncFailureKind: 'update_required',
    });
    expect(useSyncStore.getState().status).toBe('update_required');
  });

  it('rolls back known changes that share its page', async () => {
    vi.mocked(api.pullChanges).mockResolvedValueOnce(page([vehicle, unknown], 2));

    await expect(runSync()).rejects.toThrow('tire_log');

    expect(await db.vehicles.count()).toBe(0);
    expect(await db.syncMeta.get(accountId)).toMatchObject({ lastSeenSeq: 0 });
  });

  it('keeps an interrupted restore resumable and reports the same cause', async () => {
    await db.syncMeta.put({
      accountId,
      deviceId: 'device-1',
      lastSeenSeq: 2,
      nextLocalSeq: 1,
      operation: 'idle',
      lastSyncedAt: null,
      lastSyncError: null,
      lastSyncFailureKind: null,
      bootstrapState: 'ready',
    });
    vi.mocked(api.pullChanges).mockResolvedValueOnce(page([unknown], 2));

    await expect(restoreFromServer(accountId)).rejects.toThrow('tire_log');

    expect(await db.syncMeta.get(accountId)).toMatchObject({
      operation: 'restore_failed',
      lastSeenSeq: 0,
      lastSyncFailureKind: 'update_required',
    });
    expect(useSyncStore.getState().status).toBe('update_required');
  });
});

describe('statusFromSyncMeta', () => {
  const base = {
    operation: 'idle',
    lastSyncedAt: null,
    lastSyncError: null,
    lastSyncFailureKind: null,
  } as const;

  it.each([
    [undefined, 'idle'],
    [base, 'idle'],
    [{ ...base, lastSyncedAt: timestamp }, 'synced'],
    [{ ...base, operation: 'restoring' }, 'restoring'],
    [{ ...base, operation: 'restore_failed' }, 'retryable'],
    [{ ...base, lastSyncError: 'x', lastSyncFailureKind: 'retryable' }, 'retryable'],
    [{ ...base, lastSyncError: 'x', lastSyncFailureKind: 'blocked' }, 'blocked'],
    [{ ...base, lastSyncError: 'x', lastSyncFailureKind: 'terminal' }, 'error'],
    [{ ...base, lastSyncError: 'x', lastSyncFailureKind: 'update_required' }, 'update_required'],
    [
      {
        ...base,
        operation: 'restore_failed',
        lastSyncError: 'x',
        lastSyncFailureKind: 'update_required',
      },
      'update_required',
    ],
  ] as const)('maps %o to %s', (meta, status) => {
    expect(statusFromSyncMeta(meta)).toBe(status);
  });
});
