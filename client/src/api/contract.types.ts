import type { components } from './openapi.gen';

/**
 * Tên gọi phía client cho contract trong `api/openapi.yaml` (nguồn sự thật dùng chung
 * FE/BE). Muốn đổi JSON: sửa file yaml rồi chạy `make generate-api`, không khai báo lại
 * shape ở đây. Wire dùng snake_case; domain/Dexie dùng camelCase qua `data/mappers.ts`.
 * TypeScript không thay thế validation JSON tại runtime.
 */
type Schemas = components['schemas'];

/** Giữ danh sách hằng runtime khớp đúng enum trong spec: thừa hay thiếu đều lỗi compile. */
type Vocabulary<T extends string> = Record<string, T>;
type SameUnion<A, B> = [A, B] extends [B, A] ? A : never;
type ValuesOf<T> = T[keyof T];

// MARK: Auth & device

export type AccountDto = Schemas['Account'];
export type SignupRequest = Schemas['SignupRequest'];
export type SignupResponse = Schemas['SignupResponse'];
export type VerifyEmailRequest = Schemas['VerifyEmailRequest'];
export type VerifyEmailResponse = Schemas['VerifyEmailResponse'];
export type ResendVerificationRequest = Schemas['EmailRequest'];
export type LoginRequest = Schemas['LoginRequest'];
export type LoginResponse = Schemas['AccountResponse'];
export type ForgotPasswordRequest = Schemas['EmailRequest'];
export type ResetPasswordRequest = Schemas['ResetPasswordRequest'];
export type ResetPasswordResponse = Schemas['ResetPasswordResponse'];
/** 200 = còn phiên hợp lệ; 401 (ApiErrorBody) = chưa đăng nhập/hết hạn. */
export type SessionResponse = Schemas['AccountResponse'];
export type UpdateAccountTimezoneRequest = Schemas['UpdateAccountTimezoneRequest'];
export type UpdateAccountTimezoneResponse = Schemas['AccountResponse'];
export type RegisterDeviceRequest = Schemas['RegisterDeviceRequest'];
export type RegisterDeviceResponse = Schemas['RegisterDeviceResponse'];
export type GoogleStatusResponse = Schemas['GoogleStatusResponse'];
export type GoogleLinkRequest = Schemas['GoogleLinkRequest'];
export type GoogleLinkResponse = Schemas['GoogleLinkResponse'];

// MARK: Sync

export const SyncEntityType = {
  Vehicle: 'vehicle',
  ReminderConfig: 'reminder_config',
  OdometerLog: 'odometer_log',
  FuelLog: 'fuel_log',
  ServiceLog: 'service_log',
  PartType: 'part_type',
} as const satisfies Vocabulary<Schemas['SyncEntityType']>;
export type SyncEntityType = SameUnion<Schemas['SyncEntityType'], ValuesOf<typeof SyncEntityType>>;

export const SyncOperation = {
  Create: 'create',
  Update: 'update',
} as const satisfies Vocabulary<Schemas['SyncOperation']>;
export type SyncOperation = SameUnion<Schemas['SyncOperation'], ValuesOf<typeof SyncOperation>>;

// Full outgoing snake_case snapshots. Incoming JSON still needs runtime checks;
// these types neither validate JSON nor replace the mappers' legacy defaults.
export type VehiclePayload = Schemas['VehiclePayload'];
export type ReminderConfigPayload = Schemas['ReminderConfigPayload'];
export type OdometerLogPayload = Schemas['OdometerLogPayload'];
export type FuelLogPayload = Schemas['FuelLogPayload'];
export type ServiceLogPayload = Schemas['ServiceLogPayload'];
export type PartTypePayload = Schemas['PartTypePayload'];

export type SyncPayloadMap = {
  [E in SyncEntityType]: Extract<Schemas['SyncEntity'], { entity_type: E }>['payload'];
};

export type SyncOperationFor<E extends SyncEntityType> = Extract<
  Schemas['SyncEntity'],
  { entity_type: E }
>['operation'];

export type PushMutation = Schemas['PushMutation'];
export type PushRequest = Schemas['PushRequest'];

export const MutationResultStatus = {
  Applied: 'applied',
  Duplicate: 'duplicate',
  Rejected: 'rejected',
  RetryableError: 'retryable_error',
} as const satisfies Vocabulary<Schemas['MutationResultStatus']>;
export type MutationResultStatus = SameUnion<
  Schemas['MutationResultStatus'],
  ValuesOf<typeof MutationResultStatus>
>;

export type MutationResult = Schemas['MutationResult'];
export type PushResponse = Schemas['PushResponse'];
export type PullChange = Schemas['PullChange'];
export type PullResponse = Schemas['PullResponse'];

// MARK: Part type catalog

/**
 * Entity mutable thật đi qua push/pull như vehicle. Seed rows cũng có server sequence
 * và changefeed entry; endpoint này chỉ là read-only catalog phụ trợ.
 */
export type PartTypeDto = Schemas['PartType'];
export type PartTypesResponse = Schemas['PartTypesResponse'];

// MARK: Errors

export const ApiErrorCode = {
  AuthInvalid: 'auth_invalid',
  SessionExpired: 'session_expired',
  ValidationFailed: 'validation_failed',
  OwnershipInvalid: 'ownership_invalid',
  RateLimited: 'rate_limited',
  InternalError: 'internal_error',
} as const satisfies Vocabulary<Schemas['ApiErrorCode']>;
export type ApiErrorCode = SameUnion<Schemas['ApiErrorCode'], ValuesOf<typeof ApiErrorCode>>;

export type ApiErrorBody = Schemas['ApiError'];
