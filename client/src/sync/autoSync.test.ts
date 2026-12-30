// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { db, type SyncMeta } from '@/data/db';
import { clearAllTables } from '@/data/testUtils';
import { useSessionStore } from '@/stores/useSessionStore';
import { startAutoSync } from './autoSync';
import { resumeRestoreFromServer } from './restore';
import { runSync } from './syncOrchestrator';

vi.mock('./syncOrchestrator', () => ({ runSync: vi.fn() }));
vi.mock('./restore', () => ({ resumeRestoreFromServer: vi.fn() }));

const accountId = 'account-1';
let stop: (() => void) | undefined;

async function seed(changes: Partial<SyncMeta>) {
  await db.syncMeta.put({
    accountId,
    deviceId: 'device-1',
    lastSeenSeq: 1,
    nextLocalSeq: 1,
    operation: 'idle',
    lastSyncedAt: null,
    lastSyncError: 'failed',
    lastSyncFailureKind: 'update_required',
    bootstrapState: 'ready',
    ...changes,
  });
}

/** Waits until an idle check has had time to read IndexedDB and decide. */
const settle = () => new Promise((resolve) => setTimeout(resolve, 30));
const wake = () => window.dispatchEvent(new Event('online'));

beforeEach(() => {
  vi.mocked(runSync).mockRejectedValue(new Error('still failing'));
  vi.mocked(resumeRestoreFromServer).mockRejectedValue(new Error('still failing'));
  useSessionStore.getState().setAuthenticated({
    id: accountId,
    email: 'a@example.com',
    name: null,
    timezone: 'UTC',
    emailVerified: true,
  });
});

afterEach(async () => {
  stop?.();
  vi.resetAllMocks();
  useSessionStore.getState().clear();
  await clearAllTables();
});

it('retries an update-required failure once per app load', async () => {
  await seed({});
  stop = startAutoSync();
  await vi.waitFor(() => expect(runSync).toHaveBeenCalledTimes(1));
  wake();
  await settle();
  expect(runSync).toHaveBeenCalledTimes(1);

  // The updated app is a new load.
  stop();
  stop = startAutoSync();
  await vi.waitFor(() => expect(runSync).toHaveBeenCalledTimes(2));
});

it('resumes a restore that stopped for an update instead of a normal sync', async () => {
  await seed({ operation: 'restore_failed' });
  stop = startAutoSync();
  await vi.waitFor(() => expect(resumeRestoreFromServer).toHaveBeenCalledWith(accountId));
  expect(runSync).not.toHaveBeenCalled();
});

it.each(['retryable', 'blocked', 'terminal'] as const)(
  'still waits for the user after a %s failure',
  async (lastSyncFailureKind) => {
    await seed({ lastSyncFailureKind });
    stop = startAutoSync();
    wake();
    await settle();
    expect(runSync).not.toHaveBeenCalled();
  },
);
