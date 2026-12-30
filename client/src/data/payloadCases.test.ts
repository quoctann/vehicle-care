import { describe, expect, it } from 'vitest';
import type { SyncEntityType } from '@/api/contract.types';
import { findEntityDefinition } from './entityRegistry';

type PayloadCase = {
  entity_type: SyncEntityType;
  name: string;
  valid: boolean;
  client_rejects?: boolean;
  payload: Record<string, unknown>;
};

// A glob, unlike an import, still type-checks where only client/ exists (Docker build).
const [{ cases }] = Object.values(
  import.meta.glob<{ cases: PayloadCase[] }>('../../../testdata/sync-payload-cases.json', {
    eager: true,
    import: 'default',
  }),
);

/** The Go server runs the same file; see its description for what each flag means. */
describe('shared sync payload cases', () => {
  it.each(cases.filter((test) => test.valid))(
    'round-trips a valid $entity_type: $name',
    ({ entity_type, payload }) => {
      const { fromPayload, toPayload } = findEntityDefinition(entity_type)!;
      const record = {
        id: 'id',
        accountId: 'account',
        createdAtClient: '',
        serverSeq: null,
        serverSyncedAt: null,
      };
      expect(toPayload({ ...record, ...fromPayload(payload) })).toEqual(payload);
    },
  );

  it.each(cases.filter((test) => !test.valid))(
    'handles an invalid $entity_type: $name',
    ({ entity_type, payload, client_rejects }) => {
      const map = () => findEntityDefinition(entity_type)!.fromPayload(payload);
      if (client_rejects) expect(map).toThrow(/Invalid sync/);
      else expect(map).not.toThrow();
    },
  );
});
