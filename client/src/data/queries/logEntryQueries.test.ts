import { afterEach, beforeEach, expect, it } from 'vitest';
import { db } from '../db';
import { clearAllTables } from '../testUtils';
import { getLogEntry } from './logEntryQueries';

const shared = {
  accountId: 'account',
  vehicleId: 'vehicle',
  cost: null,
  note: null,
  deletedAt: null,
  createdAtClient: '2026-01-01T00:00:00Z',
  serverSyncedAt: null,
  serverSeq: null,
};
const at = '2026-01-01T00:00:00Z';

beforeEach(async () => {
  await db.fuelLogs.add({
    ...shared,
    id: 'fuel',
    recordedAt: at,
    liters: null,
    odometerLogId: null,
    isFullTank: false,
  });
  await db.serviceLogs.add({
    ...shared,
    id: 'service',
    partTypeId: 'part',
    servicedAt: at,
    odometerKmSnapshot: null,
  });
});
afterEach(clearAllTables);

it('returns the record with its kind', async () => {
  expect(await getLogEntry('account', 'vehicle', 'fuel', 'fuel')).toMatchObject({
    kind: 'fuel',
    log: { id: 'fuel' },
  });
  expect(await getLogEntry('account', 'vehicle', 'service', 'service')).toMatchObject({
    kind: 'service',
    log: { id: 'service' },
  });
});

it.each([
  ['another account', 'other', 'vehicle', 'fuel', 'fuel'],
  ['another vehicle', 'account', 'other', 'service', 'service'],
  ['the wrong kind', 'account', 'vehicle', 'service', 'fuel'],
  ['a missing record', 'account', 'vehicle', 'fuel', 'missing'],
] as const)('returns null for %s', async (_name, accountId, vehicleId, kind, id) => {
  expect(await getLogEntry(accountId, vehicleId, kind, id)).toBeNull();
});
