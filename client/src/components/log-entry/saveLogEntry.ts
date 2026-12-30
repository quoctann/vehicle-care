import type { LogEntryRecord } from '@/data/queries/logEntryQueries';
import { addFuelLog, updateFuelLog } from '@/data/repositories/fuelRepository';
import { addServiceLog, updateServiceLog } from '@/data/repositories/serviceRepository';
import type { LogEntryValues } from './logEntryDraft';

type Scope = { accountId: string; vehicleId: string };

/**
 * Sửa mục ghi KHÔNG đụng vào odometer: với fuel log, KM đã gắn với 1 `OdometerLog`
 * riêng (immutable); với service log, đổi `odometerKmSnapshot` tuỳ tiện dễ gây lệch
 * dữ liệu reminder hơn là hữu ích.
 */
export async function saveFuelEntry(
  { accountId, vehicleId }: Scope,
  values: LogEntryValues,
  editing: LogEntryRecord | null,
): Promise<void> {
  const fields = {
    recordedAt: values.occurredAt,
    liters: values.liters,
    cost: values.cost,
    note: values.note,
    isFullTank: values.isFullTank,
  };
  if (editing) await updateFuelLog(accountId, editing.log.id, fields);
  else await addFuelLog({ accountId, vehicleId, ...fields, odometerKm: values.odometerKm });
}

export async function saveServiceEntry(
  { accountId, vehicleId }: Scope,
  values: LogEntryValues,
  editing: LogEntryRecord | null,
): Promise<void> {
  if (!values.partTypeId) throw new Error('A service entry needs a part type.');
  const fields = {
    partTypeId: values.partTypeId,
    servicedAt: values.occurredAt,
    cost: values.cost,
    note: values.note,
  };
  if (editing) await updateServiceLog(accountId, editing.log.id, fields);
  else
    await addServiceLog({
      accountId,
      vehicleId,
      ...fields,
      odometerKmSnapshot: values.odometerKm,
    });
}
