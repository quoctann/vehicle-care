import { deriveCurrentOdometer, type OdometerReading } from '@/domain/odometer';
import { db } from '../db';
import { getVehicle } from './vehicleQueries';

/**
 * Mọi mốc KM đã biết của xe: `OdometerLog` cộng KM ghi kèm lần bảo dưỡng chưa xóa.
 * Đây là nguồn duy nhất cho KM hiện tại và chi phí/km, để hai con số không lệch nhau.
 */
export async function listOdometerReadings(
  accountId: string,
  vehicleId: string,
): Promise<OdometerReading[]> {
  if (!(await getVehicle(accountId, vehicleId))) return [];
  const [logs, services] = await Promise.all([
    db.odometerLogs.where('vehicleId').equals(vehicleId).toArray(),
    db.serviceLogs.where('vehicleId').equals(vehicleId).toArray(),
  ]);
  const serviceReadings = services.flatMap((log): OdometerReading[] =>
    log.accountId === accountId && log.deletedAt == null && log.odometerKmSnapshot != null
      ? [
          {
            odometerKm: log.odometerKmSnapshot,
            recordedAt: log.servicedAt,
            createdAtClient: log.createdAtClient,
            serverSyncedAt: log.serverSyncedAt,
          },
        ]
      : [],
  );
  return [...logs.filter((log) => log.accountId === accountId), ...serviceReadings];
}

export async function getCurrentOdometer(
  accountId: string,
  vehicleId: string,
): Promise<number | null> {
  return deriveCurrentOdometer(await listOdometerReadings(accountId, vehicleId));
}
