import { describe, expect, it } from 'vitest';
import {
  createLogEntryDraft,
  displayedOdometer,
  validateLogEntry,
  type LogEntryDraft,
} from './logEntryDraft';

const clock = { originalTimestamp: '2026-03-01T01:02:03.456Z', timezone: 'UTC+07:00' };
const blank = createLogEntryDraft(null, clock);
const service: LogEntryDraft = { ...blank, entryType: 'service', partTypeId: 'part' };

it('starts a new entry as fuel at the current minute', () => {
  expect(blank).toMatchObject({
    entryType: 'fuel',
    occurredAt: '2026-03-01T08:02',
    odometerKm: null,
  });
});

it('suggests the current odometer only for service, until it is edited', () => {
  expect(displayedOdometer(blank, 1200)).toBe('');
  expect(displayedOdometer(service, 1200)).toBe('1200');
  expect(displayedOdometer(service, null)).toBe('');
  expect(displayedOdometer({ ...service, odometerKm: '' }, 1200)).toBe('');
});

describe('validateLogEntry', () => {
  it('parses blanks as null and keeps the exact original time when unchanged', () => {
    expect(validateLogEntry({ ...blank, note: '  ' }, '', clock)).toEqual({
      errors: {},
      values: {
        occurredAt: clock.originalTimestamp,
        cost: null,
        note: null,
        odometerKm: null,
        liters: null,
        isFullTank: false,
        partTypeId: null,
      },
    });
  });

  it.each([
    [{ occurredAt: '' }, '', { occurredAt: 'logEntry.invalidDate' }],
    [{ cost: '1.234' }, '', { cost: 'logEntry.invalidCost' }],
    [{ liters: '0' }, '', { liters: 'logEntry.invalidLiters' }],
    [{ note: 'x'.repeat(2001) }, '', { note: 'logEntry.noteTooLong' }],
    [{}, '1e999', { odometerKm: 'logEntry.invalidOdometer' }],
    [{}, '-1', { odometerKm: 'logEntry.odometerRange' }],
    [{}, '100000000', { odometerKm: 'logEntry.odometerRange' }],
  ])('rejects %o with odometer "%s"', (changes, odometerKm, errors) => {
    expect(validateLogEntry({ ...blank, ...changes }, odometerKm, clock)).toEqual({
      errors,
      values: null,
    });
  });

  it('checks only the fields of the chosen type', () => {
    expect(validateLogEntry({ ...service, liters: '0' }, '', clock).errors).toEqual({});
    expect(validateLogEntry({ ...service, partTypeId: null }, '', clock).errors).toEqual({
      partTypeId: 'logEntry.choosePart',
    });
  });
});
