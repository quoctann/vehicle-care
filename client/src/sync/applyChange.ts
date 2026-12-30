import type { PullChange, SyncEntityType } from '@/api/contract.types';
import { db } from '@/data/db';
import {
  fuelLogFieldsFromPayload,
  odometerLogFieldsFromPayload,
  partTypeFieldsFromPayload,
  reminderConfigFieldsFromPayload,
  serviceLogFieldsFromPayload,
  vehicleFieldsFromPayload,
} from '@/data/mappers';
import { SyncUpdateRequiredError } from './updateRequired';

async function assertReferencedVehicle(
  accountId: string,
  vehicleId: string,
  assertCurrent: () => void,
): Promise<void> {
  const vehicle = await db.vehicles.get(vehicleId);
  assertCurrent();
  if (!vehicle || vehicle.accountId !== accountId) {
    throw new Error(`Sync payload references a vehicle outside account ${accountId}`);
  }
}

/**
 * Áp 1 thay đổi từ pull vào Dexie.
 *
 * `createdAtClient` chỉ để hiển thị
 * (không dùng cho LWW/dedupe — xem `domain/types.ts`) và KHÔNG có mặt trong wire
 * payload (không hàm `*ToPayload` nào gửi field này). Khi insert 1 entity MỚI do
 * thiết bị khác tạo (mình chưa từng thấy), không có cách nào biết giá trị gốc — dùng
 * `serverSyncedAt` làm giá trị thay thế hợp lý nhất. Khi entity đã tồn tại cục bộ,
 * luôn giữ nguyên `createdAtClient`/`id`/`accountId` hiện có (chỉ `update()` phần
 * field đổi được, không bao giờ `put()` đè toàn bộ record đã tồn tại).
 */
async function applyEntityChange(
  accountId: string,
  entityType: SyncEntityType,
  entityId: string,
  payload: Record<string, unknown>,
  serverSeq: number,
  serverSyncedAt: string,
  assertCurrent: () => void,
): Promise<void> {
  switch (entityType) {
    case 'vehicle': {
      const existing = await db.vehicles.get(entityId);
      assertCurrent();
      if (!existing) {
        const fields = vehicleFieldsFromPayload(payload);
        await db.vehicles.put({
          id: entityId,
          accountId,
          ...fields,
          createdAtClient: serverSyncedAt,
          serverSeq,
          serverSyncedAt,
        });
      } else {
        if (existing.accountId !== accountId)
          throw new Error(`Vehicle ${entityId} belongs to another account`);
        if (existing.serverSeq != null && existing.serverSeq > serverSeq) return;
        await db.vehicles.update(entityId, {
          ...vehicleFieldsFromPayload(payload),
          serverSeq,
          serverSyncedAt,
        });
      }
      return;
    }
    case 'reminder_config': {
      const existing = await db.reminderConfigs.get(entityId);
      assertCurrent();
      const fields = reminderConfigFieldsFromPayload(payload);
      await assertReferencedVehicle(accountId, fields.vehicleId, assertCurrent);
      if (!existing) {
        await db.reminderConfigs.put({
          id: entityId,
          accountId,
          ...fields,
          createdAtClient: serverSyncedAt,
          serverSeq,
          serverSyncedAt,
        });
      } else {
        if (existing.accountId !== accountId)
          throw new Error(`Reminder config ${entityId} belongs to another account`);
        if (existing.serverSeq != null && existing.serverSeq > serverSeq) return;
        await db.reminderConfigs.update(entityId, {
          ...fields,
          serverSeq,
          serverSyncedAt,
        });
      }
      return;
    }
    case 'odometer_log': {
      const existing = await db.odometerLogs.get(entityId);
      assertCurrent();
      if (existing) {
        if (existing.accountId !== accountId)
          throw new Error(`Odometer log ${entityId} belongs to another account`);
        // Push ACK already set this version, but only pull carries the canonical
        // payload (e.g. PostgreSQL numeric rounding). Equal versions must apply.
        if (existing.serverSeq == null || existing.serverSeq <= serverSeq) {
          await db.odometerLogs.update(entityId, {
            ...odometerLogFieldsFromPayload(payload),
            serverSeq,
            serverSyncedAt,
          });
        }
        return;
      }
      const fields = odometerLogFieldsFromPayload(payload);
      await assertReferencedVehicle(accountId, fields.vehicleId, assertCurrent);
      await db.odometerLogs.put({
        id: entityId,
        accountId,
        ...fields,
        createdAtClient: serverSyncedAt,
        serverSeq,
        serverSyncedAt,
      });
      return;
    }
    case 'fuel_log': {
      const existing = await db.fuelLogs.get(entityId);
      assertCurrent();
      const fields = fuelLogFieldsFromPayload(payload);
      await assertReferencedVehicle(accountId, fields.vehicleId, assertCurrent);
      if (!existing) {
        await db.fuelLogs.put({
          id: entityId,
          accountId,
          ...fields,
          createdAtClient: serverSyncedAt,
          serverSeq,
          serverSyncedAt,
        });
      } else {
        if (existing.accountId !== accountId)
          throw new Error(`Fuel log ${entityId} belongs to another account`);
        if (existing.serverSeq != null && existing.serverSeq > serverSeq) return;
        await db.fuelLogs.update(entityId, {
          ...fields,
          serverSeq,
          serverSyncedAt,
        });
      }
      return;
    }
    case 'service_log': {
      const existing = await db.serviceLogs.get(entityId);
      assertCurrent();
      const fields = serviceLogFieldsFromPayload(payload);
      await assertReferencedVehicle(accountId, fields.vehicleId, assertCurrent);
      if (!existing) {
        await db.serviceLogs.put({
          id: entityId,
          accountId,
          ...fields,
          createdAtClient: serverSyncedAt,
          serverSeq,
          serverSyncedAt,
        });
      } else {
        if (existing.accountId !== accountId)
          throw new Error(`Service log ${entityId} belongs to another account`);
        if (existing.serverSeq != null && existing.serverSeq > serverSeq) return;
        await db.serviceLogs.update(entityId, {
          ...fields,
          serverSeq,
          serverSyncedAt,
        });
      }
      return;
    }
    case 'part_type': {
      const existing = await db.partTypes.get(entityId);
      assertCurrent();
      const fields = partTypeFieldsFromPayload(payload);
      if (!existing) {
        await db.partTypes.put({
          id: entityId,
          accountId,
          ...fields,
          createdAtClient: serverSyncedAt,
          serverSeq,
          serverSyncedAt,
        });
      } else {
        if (existing.accountId !== accountId)
          throw new Error(`Part type ${entityId} belongs to another account`);
        if (existing.serverSeq != null && existing.serverSeq > serverSeq) return;
        await db.partTypes.update(entityId, {
          ...fields,
          serverSeq,
          serverSyncedAt,
        });
      }
      return;
    }
    default:
      // Unreachable for this build's own types, but the server may be newer.
      throw new SyncUpdateRequiredError(entityType satisfies never);
  }
}

/**
 * Áp 1 `PullChange` — 1 Dexie transaction riêng (sẽ tự gộp vào transaction ngoài nếu
 * được gọi từ trong 1 transaction khác đang chạy, vd `sync/pull.ts` gộp nhiều change +
 * cập nhật `syncMeta` cùng lúc — xem ghi chú trong `outbox.ts`).
 */
export async function applyPulledChange(
  change: PullChange,
  accountId: string,
  assertCurrent: () => void = () => undefined,
): Promise<void> {
  await db.transaction(
    'rw',
    [db.vehicles, db.reminderConfigs, db.odometerLogs, db.fuelLogs, db.serviceLogs, db.partTypes],
    async () => {
      assertCurrent();
      await applyEntityChange(
        accountId,
        change.entity_type,
        change.entity_id,
        change.payload,
        change.server_seq,
        change.server_synced_at,
        assertCurrent,
      );
      assertCurrent();
    },
  );
}
