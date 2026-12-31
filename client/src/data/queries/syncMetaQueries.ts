import { db, type SyncMeta } from '../db';

export function getSyncMeta(accountId: string): Promise<SyncMeta | undefined> {
  return db.syncMeta.get(accountId);
}
