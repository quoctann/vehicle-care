import { afterEach, expect, it } from 'vitest';
import { db } from '@/data/db';
import { createVehicle } from '@/data/repositories/vehicleRepository';
import { clearAllTables } from '@/data/testUtils';
import { useSessionStore } from './useSessionStore';

afterEach(async () => {
  useSessionStore.getState().clear();
  await clearAllTables();
});

it('signing out drops the offline profile but keeps entities and the outbox', async () => {
  const account = {
    id: 'a',
    email: 'a@example.com',
    name: null,
    timezone: 'UTC',
    emailVerified: true,
  };
  useSessionStore.getState().setAuthenticated(account);
  await db.accountCache.put({
    id: 'current',
    accountId: 'a',
    email: account.email,
    name: null,
    timezone: 'UTC',
    emailVerified: true,
    deviceId: 'device',
    cachedAt: '2026-01-01T00:00:00Z',
  });
  await createVehicle({ accountId: 'a', name: 'Unsynced', plateNumber: null });

  await useSessionStore.getState().signOutLocally();

  expect(useSessionStore.getState()).toMatchObject({ status: 'anonymous', account: null });
  expect(await db.accountCache.count()).toBe(0);
  expect(await db.vehicles.count()).toBe(1);
  expect(await db.outbox.count()).toBe(1);
});
