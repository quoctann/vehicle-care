import type { PullChange } from '@/api/contract.types';
import { db } from '@/data/db';
import { ENTITY_TABLES, findEntityDefinition } from '@/data/entityRegistry';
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
 * `server_synced_at` làm giá trị thay thế hợp lý nhất. Khi entity đã tồn tại cục bộ,
 * luôn giữ nguyên `createdAtClient`/`id`/`accountId` hiện có (chỉ `update()` phần
 * field đổi được, không bao giờ `put()` đè toàn bộ record đã tồn tại).
 */
async function applyEntityChange(
  change: PullChange,
  accountId: string,
  assertCurrent: () => void,
): Promise<void> {
  // This build's types are closed, but the server may be newer.
  const definition = findEntityDefinition(change.entity_type);
  if (!definition) throw new SyncUpdateRequiredError(change.entity_type);
  const { label, table, fromPayload, vehicleOf } = definition;

  const existing = await table.get(change.entity_id);
  assertCurrent();
  if (existing && existing.accountId !== accountId)
    throw new Error(`${label} ${change.entity_id} belongs to another account`);
  // Push ACK already set this version, but only pull carries the canonical
  // payload (e.g. PostgreSQL numeric rounding). Equal versions must apply.
  if (existing?.serverSeq != null && existing.serverSeq > change.server_seq) return;

  const fields = fromPayload(change.payload);
  if (vehicleOf) await assertReferencedVehicle(accountId, vehicleOf(fields), assertCurrent);

  const synced = {
    ...fields,
    serverSeq: change.server_seq,
    serverSyncedAt: change.server_synced_at,
  };
  if (existing) await table.update(change.entity_id, synced);
  else
    await table.put({
      id: change.entity_id,
      accountId,
      createdAtClient: change.server_synced_at,
      ...synced,
    });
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
  await db.transaction('rw', ENTITY_TABLES, async () => {
    assertCurrent();
    await applyEntityChange(change, accountId, assertCurrent);
    assertCurrent();
  });
}
