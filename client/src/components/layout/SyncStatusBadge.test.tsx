// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { toast } from 'sonner';
import '@/i18n';
import { vi as locale } from '@/i18n/locales/vi';
import { clearAllTables } from '@/data/testUtils';
import { ApiError } from '@/api/errors';
import { db } from '@/data/db';
import { requestAppUpdate } from '@/pwa/appUpdate';
import { restoreFromServer } from '@/sync/restore';
import { useSessionStore } from '@/stores/useSessionStore';
import { useSyncStore } from '@/stores/useSyncStore';
import { SyncStatusBadge } from './SyncStatusBadge';

vi.mock('sonner', () => ({ toast: { error: vi.fn() } }));
vi.mock('@/pwa/appUpdate', () => ({ requestAppUpdate: vi.fn(async () => undefined) }));
vi.mock('@/sync/syncOrchestrator', () => ({ runSync: vi.fn(async () => undefined) }));
vi.mock('@/sync/restore', () => ({ restoreFromServer: vi.fn(async () => undefined) }));

const text = locale.translation.sync;

beforeEach(() => {
  useSessionStore.getState().setAuthenticated({
    id: 'account-1',
    email: 'a@example.com',
    name: null,
    timezone: 'UTC',
    emailVerified: true,
  });
});

afterEach(async () => {
  cleanup();
  useSessionStore.getState().clear();
  useSyncStore.setState({ status: 'idle', lastSyncedAt: null, lastError: null });
  await clearAllTables();
});

it('asks for an app update and never offers a destructive restore', async () => {
  useSyncStore.getState().setUpdateRequired('Unsupported sync entity type: tire_log');
  render(<SyncStatusBadge />);

  fireEvent.click(screen.getByText(text.updateRequired));

  expect(await screen.findByText(text.updateRequiredDescription)).toBeTruthy();
  expect(screen.queryByText(text.restoreFromServer)).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: text.updateApp }));
  expect(requestAppUpdate).toHaveBeenCalledOnce();
});

it('keeps offering restore for other terminal failures', async () => {
  useSyncStore.getState().setError('Broken');
  render(<SyncStatusBadge />);

  fireEvent.click(screen.getByText(text.failed));

  expect(await screen.findByText(text.restoreFromServer)).toBeTruthy();
  expect(screen.queryByText(text.updateApp)).toBeNull();
});

it('explains a failed restore in the app language', async () => {
  vi.spyOn(window, 'confirm').mockReturnValue(true);
  vi.mocked(restoreFromServer).mockRejectedValueOnce(
    new ApiError(
      { error: { code: 'rate_limited', message: 'Slow down', retryable: true, request_id: 'r' } },
      429,
    ),
  );
  useSyncStore.getState().setError('Broken');
  render(<SyncStatusBadge />);
  fireEvent.click(screen.getByText(text.failed));
  fireEvent.click(await screen.findByText(text.restoreFromServer));
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith(locale.translation.errors.rate_limited),
  );
});

it('names the bad field when a repaired payload is still invalid', async () => {
  await db.outbox.add({
    mutationId: 'blocked',
    accountId: 'account-1',
    localSeq: 1,
    entityType: 'vehicle',
    operation: 'create',
    entityId: 'vehicle-1',
    payload: { name: '' },
    baseServerSeq: null,
    status: 'blocked',
    retryCount: 0,
    lastError: 'Rejected',
    failureKind: 'terminal',
    createdAt: '2026-01-01T00:00:00Z',
  });
  await db.vehicles.add({
    id: 'vehicle-1',
    accountId: 'account-1',
    name: 'Bike',
    plateNumber: null,
    archivedAt: null,
    deletedAt: null,
    dueSoonRatio: null,
    createdAtClient: '2026-01-01T00:00:00Z',
    serverSyncedAt: null,
    serverSeq: null,
  });
  useSyncStore.getState().setBlocked('Rejected');
  render(<SyncStatusBadge />);
  fireEvent.click(screen.getAllByRole('button')[0]);
  fireEvent.click(await screen.findByRole('button', { name: text.repair }));
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith(text.repairFailed, {
      description: expect.stringContaining('name'),
    }),
  );
  expect(await db.outbox.get('blocked')).toBeDefined();
});
