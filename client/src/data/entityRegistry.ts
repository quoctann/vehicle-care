import type { Table } from 'dexie';
import { SyncEntityType, type SyncPayloadMap } from '@/api/contract.types';
import type {
  FuelLog,
  OdometerLog,
  PartType,
  ReminderConfig,
  ServiceLog,
  Vehicle,
} from '@/domain/types';
import { db } from './db';
import {
  fuelLogFieldsFromPayload,
  fuelLogToPayload,
  odometerLogFieldsFromPayload,
  odometerLogToPayload,
  partTypeFieldsFromPayload,
  partTypeToPayload,
  reminderConfigFieldsFromPayload,
  reminderConfigToPayload,
  serviceLogFieldsFromPayload,
  serviceLogToPayload,
  vehicleFieldsFromPayload,
  vehicleToPayload,
} from './mappers';

export type EntityMap = {
  vehicle: Vehicle;
  reminder_config: ReminderConfig;
  odometer_log: OdometerLog;
  fuel_log: FuelLog;
  service_log: ServiceLog;
  part_type: PartType;
};

/** Fields every synced record has that never come from its wire payload. */
export type SyncedRecord = Pick<
  Vehicle,
  'id' | 'accountId' | 'createdAtClient' | 'serverSeq' | 'serverSyncedAt'
>;

type EntityDefinition<Entity extends SyncedRecord, Payload> = {
  /** Used in error messages. */
  label: string;
  table: Table<Entity, string>;
  toPayload: (entity: Entity) => Payload;
  /** Validates an untrusted payload and maps it to local fields. */
  fromPayload: (payload: Record<string, unknown>) => Omit<Entity, keyof SyncedRecord>;
  /** The vehicle these fields must reference, for vehicle-scoped entities. */
  vehicleOf?: (fields: Omit<Entity, keyof SyncedRecord>) => string;
};

/**
 * Everything sync needs to know about each entity. Adding one means adding its
 * mappers, its Dexie table and one entry here; the compiler lists what is missing.
 */
const definitions: {
  [E in SyncEntityType]: EntityDefinition<EntityMap[E], SyncPayloadMap[E]>;
} = {
  vehicle: {
    label: 'Vehicle',
    table: db.vehicles,
    toPayload: vehicleToPayload,
    fromPayload: vehicleFieldsFromPayload,
  },
  reminder_config: {
    label: 'Reminder config',
    table: db.reminderConfigs,
    toPayload: reminderConfigToPayload,
    fromPayload: reminderConfigFieldsFromPayload,
    vehicleOf: (fields) => fields.vehicleId,
  },
  odometer_log: {
    label: 'Odometer log',
    table: db.odometerLogs,
    toPayload: odometerLogToPayload,
    fromPayload: odometerLogFieldsFromPayload,
    vehicleOf: (fields) => fields.vehicleId,
  },
  fuel_log: {
    label: 'Fuel log',
    table: db.fuelLogs,
    toPayload: fuelLogToPayload,
    fromPayload: fuelLogFieldsFromPayload,
    vehicleOf: (fields) => fields.vehicleId,
  },
  service_log: {
    label: 'Service log',
    table: db.serviceLogs,
    toPayload: serviceLogToPayload,
    fromPayload: serviceLogFieldsFromPayload,
    vehicleOf: (fields) => fields.vehicleId,
  },
  part_type: {
    label: 'Part type',
    table: db.partTypes,
    toPayload: partTypeToPayload,
    fromPayload: partTypeFieldsFromPayload,
  },
};

/** The definition for one known entity type, with its exact types. */
export function entityDefinition<E extends SyncEntityType>(
  entityType: E,
): EntityDefinition<EntityMap[E], SyncPayloadMap[E]> {
  return definitions[entityType];
}

/** For code that handles whichever entity it is given and only needs the shared fields. */
export type AnyEntityDefinition = EntityDefinition<SyncedRecord, unknown>;

/** Looks up a type named by stored or remote data; undefined when this build lacks it. */
export function findEntityDefinition(entityType: string): AnyEntityDefinition | undefined {
  return Object.hasOwn(definitions, entityType)
    ? (definitions[entityType as SyncEntityType] as unknown as AnyEntityDefinition)
    : undefined;
}

export function entityTable(entityType: SyncEntityType): Table<SyncedRecord, string> {
  return definitions[entityType].table as unknown as Table<SyncedRecord, string>;
}

/** Every synced table, for transactions that may touch any entity. */
export const ENTITY_TABLES = Object.values(SyncEntityType).map(entityTable);

/** ACKs update metadata only; canonical business fields arrive through pull. */
export async function updateEntitySyncMeta(
  entityType: SyncEntityType,
  entityId: string,
  serverSeq: number,
  serverSyncedAt: string,
): Promise<void> {
  await entityTable(entityType).update(entityId, { serverSeq, serverSyncedAt });
}
