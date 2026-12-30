import { toCalendarDateInTimezone } from '@/domain/datetime';
import type { FuelLog, IanaTimezone, ServiceLog } from '@/domain/types';
import { db } from '../db';
import { listOdometerReadings } from './odometerQueries';
import { getVehicle } from './vehicleQueries';

export type MonthlyCost = {
  month: string;
  fuelVnd: number;
  serviceVnd: number;
  totalVnd: number;
};

function monthKey(instant: string, timezone: IanaTimezone): string {
  return toCalendarDateInTimezone(instant, timezone).slice(0, 7); // "YYYY-MM"
}

/** Fuel và Service chưa xóa của xe; rỗng nếu xe không thuộc account. */
async function listCostLogs(
  accountId: string,
  vehicleId: string,
): Promise<{ fuelLogs: FuelLog[]; serviceLogs: ServiceLog[] }> {
  if (!(await getVehicle(accountId, vehicleId))) return { fuelLogs: [], serviceLogs: [] };
  const isLive = (log: FuelLog | ServiceLog) =>
    log.accountId === accountId && log.deletedAt == null;
  const [fuelLogs, serviceLogs] = await Promise.all([
    db.fuelLogs.where('vehicleId').equals(vehicleId).and(isLive).toArray(),
    db.serviceLogs.where('vehicleId').equals(vehicleId).and(isLive).toArray(),
  ]);
  return { fuelLogs, serviceLogs };
}

/** Tổng chi phí Fuel/Service theo từng tháng (theo timezone account), sắp tăng dần. */
export async function getMonthlyCosts(
  accountId: string,
  vehicleId: string,
  accountTimezone: IanaTimezone,
): Promise<MonthlyCost[]> {
  const { fuelLogs, serviceLogs } = await listCostLogs(accountId, vehicleId);

  const byMonth = new Map<string, MonthlyCost>();
  function ensure(month: string): MonthlyCost {
    let entry = byMonth.get(month);
    if (!entry) {
      entry = { month, fuelVnd: 0, serviceVnd: 0, totalVnd: 0 };
      byMonth.set(month, entry);
    }
    return entry;
  }

  for (const f of fuelLogs) {
    if (f.cost == null) continue;
    const entry = ensure(monthKey(f.recordedAt, accountTimezone));
    entry.fuelVnd += f.cost;
    entry.totalVnd += f.cost;
  }
  for (const s of serviceLogs) {
    if (s.cost == null) continue;
    const entry = ensure(monthKey(s.servicedAt, accountTimezone));
    entry.serviceVnd += s.cost;
    entry.totalVnd += s.cost;
  }

  return [...byMonth.values()].sort((a, b) => a.month.localeCompare(b.month));
}

/**
 * Chi phí trung bình / km trong N tháng gần nhất: tổng chi phí chia cho khoảng cách
 * giữa mốc KM lớn nhất và nhỏ nhất, tính cả KM ghi kèm lần bảo dưỡng. Chỉ là ước tính
 * tham khảo, dùng cutoff theo UTC, không phải cùng cửa sổ tháng lịch theo timezone ở
 * bảng chi phí tháng.
 */
export async function getCostPerKm(
  accountId: string,
  vehicleId: string,
  monthsBack = 3,
): Promise<number | null> {
  const cutoff = new Date();
  cutoff.setUTCMonth(cutoff.getUTCMonth() - monthsBack);
  // So theo thời điểm: chuỗi từ server có thể mang offset khác "Z".
  const isRecent = (instant: string) => Date.parse(instant) >= cutoff.getTime();

  const [{ fuelLogs, serviceLogs }, readings] = await Promise.all([
    listCostLogs(accountId, vehicleId),
    listOdometerReadings(accountId, vehicleId),
  ]);

  const recentKm = readings.filter((r) => isRecent(r.recordedAt)).map((r) => r.odometerKm);
  if (recentKm.length < 2) return null;
  const kmDriven = Math.max(...recentKm) - Math.min(...recentKm);
  if (kmDriven <= 0) return null;

  const recentCosts = [
    ...fuelLogs.filter((log) => isRecent(log.recordedAt)),
    ...serviceLogs.filter((log) => isRecent(log.servicedAt)),
  ];
  return recentCosts.reduce((sum, log) => sum + (log.cost ?? 0), 0) / kmDriven;
}
