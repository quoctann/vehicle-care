import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import type { SyncEntityType } from '@/api/contract.types';
import { applyPulledChange } from '@/sync/applyChange';
import type { PullChange } from '@/api/contract.types';
import { db } from './db';
import { repairBlockedMutation } from './outbox';
import {
  addOdometerLog,
  deleteFuelLog,
  deleteReminderConfig,
  deleteServiceLog,
  deleteVehicle,
  setPartTypeActive,
  updateFuelLog,
  updatePartTypeName,
  updateReminderConfig,
  updateServiceLog,
  updateVehicle,
} from './repositories';
import { clearAllTables } from './testUtils';

/**
 * Locks what every synced entity shares, whichever helper implements it:
 * full-snapshot outbox rows, account isolation and local-only metadata.
 */
const accountId = 'acc-1';
const at = '2026-10-25T00:00:00.000Z';
const createdAtClient = '2020-01-01T00:00:00.000Z';
const meta = { accountId, createdAtClient, serverSeq: 5, serverSyncedAt: at };

const tables = {
  vehicle: db.vehicles,
  part_type: db.partTypes,
  reminder_config: db.reminderConfigs,
  odometer_log: db.odometerLogs,
  fuel_log: db.fuelLogs,
  service_log: db.serviceLogs,
};

const payloads = {
  vehicle: {
    name: 'Bike',
    plate_number: '59A1',
    archived_at: null,
    deleted_at: null,
    due_soon_ratio: 0.8,
  },
  part_type: { code: 'oil', name: 'Oil', display_order: 3, active: true },
  reminder_config: {
    vehicle_id: 'vehicle',
    part_type_id: 'part_type',
    interval_km: 1000,
    interval_days: 30,
    baseline_odometer_km: 10,
    baseline_date: '2026-01-02',
    enabled: true,
    deleted_at: null,
  },
  odometer_log: {
    vehicle_id: 'vehicle',
    odometer_km: 120,
    recorded_at: at,
    note: 'n',
    source: 'manual',
  },
  fuel_log: {
    vehicle_id: 'vehicle',
    recorded_at: at,
    liters: 2,
    cost: 50000,
    note: 'n',
    odometer_log_id: 'odometer_log',
    is_full_tank: true,
    deleted_at: null,
  },
  service_log: {
    vehicle_id: 'vehicle',
    part_type_id: 'part_type',
    serviced_at: at,
    odometer_km_snapshot: 110,
    cost: 70000,
    note: 'n',
    deleted_at: null,
  },
} satisfies Record<SyncEntityType, Record<string, unknown>>;

const entityTypes = Object.keys(payloads) as SyncEntityType[];

beforeEach(async () => {
  await db.vehicles.add({
    ...meta,
    id: 'vehicle',
    name: 'Bike',
    plateNumber: '59A1',
    archivedAt: null,
    deletedAt: null,
    dueSoonRatio: 0.8,
  });
  await db.partTypes.bulkAdd([
    { ...meta, id: 'part_type', code: 'oil', displayName: 'Oil', displayOrder: 3, active: true },
    { ...meta, id: 'inactive', code: 'x', displayName: 'X', displayOrder: 4, active: false },
  ]);
  await db.reminderConfigs.add({
    ...meta,
    id: 'reminder_config',
    vehicleId: 'vehicle',
    partTypeId: 'part_type',
    intervalKm: 1000,
    intervalDays: 30,
    baselineOdometerKm: 10,
    baselineDate: '2026-01-02',
    enabled: true,
    deletedAt: null,
  });
  await db.odometerLogs.add({
    ...meta,
    id: 'odometer_log',
    vehicleId: 'vehicle',
    odometerKm: 120,
    recordedAt: at,
    note: 'n',
    source: 'manual',
  });
  await db.fuelLogs.add({
    ...meta,
    id: 'fuel_log',
    vehicleId: 'vehicle',
    recordedAt: at,
    liters: 2,
    cost: 50000,
    note: 'n',
    odometerLogId: 'odometer_log',
    isFullTank: true,
    deletedAt: null,
  });
  await db.serviceLogs.add({
    ...meta,
    id: 'service_log',
    vehicleId: 'vehicle',
    partTypeId: 'part_type',
    servicedAt: at,
    odometerKmSnapshot: 110,
    cost: 70000,
    note: 'n',
    deletedAt: null,
  });
});

afterEach(clearAllTables);

type Edit = [
  name: string,
  entityType: SyncEntityType,
  edit: (account: string, id: string) => Promise<void>,
  payload: Record<string, unknown>,
];

const edits: Edit[] = [
  ['updateVehicle', 'vehicle', (a, id) => updateVehicle(a, id, { name: 'New' }), { name: 'New' }],
  [
    'updatePartTypeName',
    'part_type',
    (a, id) => updatePartTypeName(a, id, ' New '),
    { name: 'New' },
  ],
  ['setPartTypeActive', 'part_type', (a, id) => setPartTypeActive(a, id, false), { active: false }],
  [
    'updateReminderConfig',
    'reminder_config',
    (a, id) => updateReminderConfig(a, id, { intervalKm: null }),
    { interval_km: null },
  ],
  ['updateFuelLog', 'fuel_log', (a, id) => updateFuelLog(a, id, { cost: 1 }), { cost: 1 }],
  ['updateServiceLog', 'service_log', (a, id) => updateServiceLog(a, id, { cost: 1 }), { cost: 1 }],
  ['deleteVehicle', 'vehicle', deleteVehicle, { deleted_at: expect.any(String) }],
  [
    'deleteReminderConfig',
    'reminder_config',
    deleteReminderConfig,
    { deleted_at: expect.any(String) },
  ],
  ['deleteFuelLog', 'fuel_log', deleteFuelLog, { deleted_at: expect.any(String) }],
  ['deleteServiceLog', 'service_log', deleteServiceLog, { deleted_at: expect.any(String) }],
];

describe.each(edits)('%s', (_name, entityType, edit, changed) => {
  it('writes the entity and one full-snapshot mutation', async () => {
    await edit(accountId, entityType);
    expect(await tables[entityType].get(entityType)).toMatchObject(meta);
    expect(await db.outbox.toArray()).toEqual([
      expect.objectContaining({
        accountId,
        entityType,
        entityId: entityType,
        operation: 'update',
        baseServerSeq: 5,
        localSeq: 1,
        status: 'pending',
        payload: { ...payloads[entityType], ...changed },
      }),
    ]);
  });

  it('changes nothing for another account or a missing record', async () => {
    const before = await tables[entityType].toArray();
    await expect(edit('acc-2', entityType)).rejects.toThrow(/not found/);
    await expect(edit(accountId, 'missing')).rejects.toThrow(/not found/);
    expect(await tables[entityType].toArray()).toEqual(before);
    expect(await db.outbox.count()).toBe(0);
  });
});

it('keeps the entity unchanged when the mutation cannot be queued', async () => {
  await updateVehicle(accountId, 'vehicle', { name: 'First' });
  await db.syncMeta.update(accountId, { operation: 'restoring' });
  await expect(updateFuelLog(accountId, 'fuel_log', { cost: 1 })).rejects.toThrow(/recovery/);
  await expect(addOdometerLog({ accountId, vehicleId: 'vehicle', odometerKm: 1 })).rejects.toThrow(
    /recovery/,
  );
  expect(await db.fuelLogs.get('fuel_log')).toMatchObject({ cost: 50000 });
  expect(await db.odometerLogs.count()).toBe(1);
  expect(await db.outbox.count()).toBe(1);
});

it('keeps rules that belong to one entity', async () => {
  await expect(
    updateServiceLog(accountId, 'service_log', { partTypeId: 'inactive' }),
  ).rejects.toThrow(/inactive part type/);
  await expect(
    updateReminderConfig(accountId, 'reminder_config', { intervalKm: null, intervalDays: null }),
  ).rejects.toThrow(/missing_interval/);
  // An unchanged reference stays valid after its part type was switched off.
  await setPartTypeActive(accountId, 'part_type', false);
  await updateServiceLog(accountId, 'service_log', { partTypeId: 'part_type', note: null });
  expect(await db.serviceLogs.get('service_log')).toMatchObject({ note: null });
});

describe.each(entityTypes)('%s', (entityType) => {
  const table = tables[entityType];

  it('pull updates business fields but keeps local-only metadata', async () => {
    const before = await table.get(entityType);
    const pull = (id: string, seq: number) =>
      applyPulledChange(
        {
          entity_type: entityType,
          entity_id: id,
          operation: 'create',
          payload: payloads[entityType],
          server_seq: seq,
          server_synced_at: '2026-11-01T00:00:00.000Z',
        } as unknown as PullChange,
        accountId,
      );
    await pull(entityType, 9);
    expect(await table.get(entityType)).toEqual({
      ...before,
      serverSeq: 9,
      serverSyncedAt: '2026-11-01T00:00:00.000Z',
    });
    if (entityType === 'part_type') return; // (account, code) is unique
    await pull('from-other-device', 10);
    expect(await table.get('from-other-device')).toEqual({
      ...before,
      id: 'from-other-device',
      createdAtClient: '2026-11-01T00:00:00.000Z',
      serverSeq: 10,
      serverSyncedAt: '2026-11-01T00:00:00.000Z',
    });
  });

  it('repair replaces the blocked envelope and updates the entity', async () => {
    await db.outbox.add({
      mutationId: 'blocked',
      accountId,
      localSeq: 1,
      entityType,
      operation: 'create',
      entityId: entityType,
      payload: {},
      baseServerSeq: null,
      status: 'blocked',
      retryCount: 1,
      lastError: 'Rejected',
      failureKind: 'terminal',
      createdAt: at,
    });
    const before = await table.get(entityType);
    const replacement = await repairBlockedMutation('blocked', payloads[entityType]);
    expect(replacement).toMatchObject({ localSeq: 1, status: 'pending', lastError: null });
    expect(replacement.mutationId).not.toBe('blocked');
    expect(await db.outbox.toArray()).toEqual([replacement]);
    expect(await table.get(entityType)).toEqual(before);
  });
});
