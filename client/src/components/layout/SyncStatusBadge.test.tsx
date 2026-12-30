// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import '@/i18n';
import { vi as locale } from '@/i18n/locales/vi';
import { clearAllTables } from '@/data/testUtils';
import { requestAppUpdate } from '@/pwa/appUpdate';
import { useSessionStore } from '@/stores/useSessionStore';
import { useSyncStore } from '@/stores/useSyncStore';
import { SyncStatusBadge } from './SyncStatusBadge';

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
