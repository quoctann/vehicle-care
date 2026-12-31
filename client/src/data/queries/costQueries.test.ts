import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { db } from '../db';
import { clearAllTables } from '../testUtils';
import { getCostPerKm, getMonthlyCosts } from './costQueries';

const accountId = 'account';
const vehicleId = 'vehicle';
const meta = {
  accountId,
  createdAtClient: '2026-01-01T00:00:00.000Z',
  serverSyncedAt: null,
  serverSeq: null,
};
let nextId = 0;
const id = () => `id-${++nextId}`;

const reading = (odometerKm: number, recordedAt: string, changes = {}) =>
  db.odometerLogs.add({
    ...meta,
    id: id(),
    vehicleId,
    odometerKm,
    recordedAt,
    note: null,
    source: 'manual',
    ...changes,
  });
const fuel = (cost: number | null, recordedAt: string, changes = {}) =>
  db.fuelLogs.add({
    ...meta,
    id: id(),
    vehicleId,
    recordedAt,
    liters: null,
    cost,
    note: null,
    odometerLogId: null,
    isFullTank: false,
    deletedAt: null,
    ...changes,
  });
const service = (
  cost: number | null,
  odometerKmSnapshot: number | null,
  servicedAt: string,
  changes = {},
) =>
  db.serviceLogs.add({
    ...meta,
    id: id(),
    vehicleId,
    partTypeId: 'part',
    servicedAt,
    odometerKmSnapshot,
    cost,
    note: null,
    deletedAt: null,
    ...changes,
  });

beforeEach(async () => {
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-06-15T00:00:00.000Z') });
  await db.vehicles.add({
    ...meta,
    id: vehicleId,
    name: 'Bike',
    plateNumber: null,
    archivedAt: null,
    deletedAt: null,
    dueSoonRatio: null,
  });
});
afterEach(async () => {
  vi.useRealTimers();
  await clearAllTables();
});

describe('getCostPerKm', () => {
  it('divides recent costs by the spread of odometer readings', async () => {
    await reading(1000, '2026-05-01T00:00:00.000Z');
    await reading(1500, '2026-06-01T00:00:00.000Z');
    await fuel(60_000, '2026-05-10T00:00:00.000Z');
    await service(40_000, null, '2026-05-20T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBe(200);
  });

  it('counts the odometer noted with a service as a reading', async () => {
    await reading(1000, '2026-05-01T00:00:00.000Z');
    await service(100_000, 2000, '2026-06-01T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBe(100);
  });

  it('works from service readings alone', async () => {
    await service(50_000, 1000, '2026-05-01T00:00:00.000Z');
    await service(50_000, 1500, '2026-06-01T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBe(200);
  });

  it('ignores deleted, foreign and older records', async () => {
    await reading(1000, '2026-05-01T00:00:00.000Z');
    await reading(1500, '2026-06-01T00:00:00.000Z');
    await fuel(100_000, '2026-05-10T00:00:00.000Z');
    const deletedAt = '2026-06-02T00:00:00.000Z';
    await service(999, 9000, '2026-05-10T00:00:00.000Z', { deletedAt });
    await fuel(999, '2026-05-10T00:00:00.000Z', { deletedAt });
    await service(999, 9000, '2026-05-10T00:00:00.000Z', { accountId: 'other' });
    await service(999, 9000, '2026-05-10T00:00:00.000Z', { vehicleId: 'other' });
    await service(999, 10, '2026-03-14T00:00:00.000Z');
    await reading(10, '2026-03-14T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBe(200);
  });

  it('places offset timestamps from the server in the window by instant', async () => {
    // 2026-03-15T00:30+07:00 is still 14 March in UTC, before the cutoff.
    await reading(10, '2026-03-15T00:30:00+07:00');
    await reading(1000, '2026-05-01T00:00:00+00:00');
    await reading(1500, '2026-06-01T00:00:00+00:00');
    await fuel(100_000, '2026-05-10T00:00:00+00:00');
    expect(await getCostPerKm(accountId, vehicleId)).toBe(200);
  });

  it('has no answer without a distance', async () => {
    await fuel(100_000, '2026-05-10T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBeNull();
    await reading(1000, '2026-05-01T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBeNull();
    await service(null, 1000, '2026-05-02T00:00:00.000Z');
    expect(await getCostPerKm(accountId, vehicleId)).toBeNull();
    expect(await getCostPerKm('other', vehicleId)).toBeNull();
  });
});

it('getMonthlyCosts groups by the account calendar and skips deleted records', async () => {
  await fuel(10, '2026-04-30T18:00:00.000Z'); // 1 May at UTC+07:00
  await fuel(5, '2026-04-30T12:00:00.000Z');
  await fuel(null, '2026-05-02T00:00:00.000Z');
  await fuel(99, '2026-05-02T00:00:00.000Z', { deletedAt: '2026-05-03T00:00:00.000Z' });
  await service(20, null, '2026-05-02T00:00:00.000Z');
  expect(await getMonthlyCosts(accountId, vehicleId, 'UTC+07:00')).toEqual([
    { month: '2026-04', fuelVnd: 5, serviceVnd: 0, totalVnd: 5 },
    { month: '2026-05', fuelVnd: 10, serviceVnd: 20, totalVnd: 30 },
  ]);
});
