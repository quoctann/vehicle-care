import { useLiveQuery } from 'dexie-react-hooks';
import { getSyncMeta } from '@/data/queries/syncMetaQueries';
import type { SyncMeta } from '@/data/db';

/** `loaded` phân biệt "chưa đọc xong" với "account chưa có syncMeta". */
export function useSyncMeta(accountId: string | undefined): {
  loaded: boolean;
  meta: SyncMeta | undefined;
} {
  const query = useLiveQuery(
    async () => ({ accountId, meta: accountId ? await getSyncMeta(accountId) : undefined }),
    [accountId],
    { accountId: null, meta: undefined },
  );
  // Kết quả của account trước không được dùng cho account vừa chuyển sang.
  const loaded = query.accountId === accountId;
  return { loaded, meta: loaded ? query.meta : undefined };
}
