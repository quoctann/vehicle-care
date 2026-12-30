// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { toast } from 'sonner';
import { addFuelLog, updateFuelLog } from '@/data/repositories/fuelRepository';
import { addServiceLog, updateServiceLog } from '@/data/repositories/serviceRepository';
import type { FuelLog, PartType, ServiceLog } from '@/domain/types';
import { useSessionStore } from '@/stores/useSessionStore';
import { LogEntryForm } from './LogEntryForm';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('@/data/repositories/fuelRepository', () => ({
  addFuelLog: vi.fn(),
  updateFuelLog: vi.fn(),
}));
vi.mock('@/data/repositories/serviceRepository', () => ({
  addServiceLog: vi.fn(),
  updateServiceLog: vi.fn(),
}));
vi.mock('@/components/layout/SyncStatusBadge', () => ({ SyncStatusBadge: () => null }));

// jsdom has no ResizeObserver, which the real switch needs.
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const meta = {
  accountId: 'account',
  createdAtClient: '2026-01-01T00:00:00Z',
  serverSyncedAt: null,
  serverSeq: null,
};
const oil: PartType = {
  ...meta,
  id: 'part-oil',
  code: 'engine_oil',
  displayName: 'Dầu máy',
  displayOrder: 1,
  active: true,
};
const recordedAt = '2026-03-01T01:02:03.456Z';
const fuelLog: FuelLog = {
  ...meta,
  id: 'fuel',
  vehicleId: 'vehicle',
  recordedAt,
  liters: 3.5,
  cost: 90000,
  note: 'full',
  odometerLogId: 'reading',
  isFullTank: true,
  deletedAt: null,
};
const serviceLog: ServiceLog = {
  ...meta,
  id: 'service',
  vehicleId: 'vehicle',
  partTypeId: 'part-oil',
  servicedAt: recordedAt,
  odometerKmSnapshot: 1200,
  cost: null,
  note: null,
  deletedAt: null,
};

const onSaved = vi.fn();
type Props = Partial<Parameters<typeof LogEntryForm>[0]>;
function show(props: Props = {}) {
  const view = render(
    <LogEntryForm
      accountId="account"
      vehicleId="vehicle"
      currentOdometerKm={null}
      partTypes={[oil]}
      onCancel={vi.fn()}
      onSaved={onSaved}
      {...props}
    />,
  );
  return { submit: () => fireEvent.submit(view.container.querySelector('form')!) };
}
const input = (id: string) => document.getElementById(id) as HTMLInputElement;
const type = (id: string, value: string) => fireEvent.change(input(id), { target: { value } });
const chooseService = () =>
  fireEvent.click(screen.getByRole('button', { name: /logEntry\.service/ }));

beforeEach(() => {
  useSessionStore.getState().setAuthenticated({
    id: 'account',
    email: 'a@example.com',
    name: null,
    timezone: 'UTC+07:00',
    emailVerified: true,
  });
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  useSessionStore.getState().clear();
});

describe('new entries', () => {
  it('saves fuel with blanks as null and trimmed text', async () => {
    const { submit } = show();
    type('log-time', '2026-03-01T08:00');
    type('log-odometer', '1500');
    type('log-cost', '85000.5');
    type('log-note', '  shell  ');
    fireEvent.click(screen.getByRole('switch'));
    submit();
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(addFuelLog).toHaveBeenCalledWith({
      accountId: 'account',
      vehicleId: 'vehicle',
      recordedAt: '2026-03-01T01:00:00.000Z',
      liters: null,
      cost: 85000.5,
      note: 'shell',
      odometerKm: 1500,
      isFullTank: true,
    });
    expect(toast.success).toHaveBeenCalledWith('logEntry.fuelSaved');
  });

  it('saves service with the current odometer prefilled and shared fields kept', async () => {
    const { submit } = show({ currentOdometerKm: 1200 });
    expect(input('log-odometer').value).toBe('');
    type('log-time', '2026-03-01T08:00');
    type('log-cost', '100');
    chooseService();
    expect(input('log-odometer').value).toBe('1200');
    expect(input('log-liters')).toBeNull();
    submit();
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(addServiceLog).toHaveBeenCalledWith({
      accountId: 'account',
      vehicleId: 'vehicle',
      partTypeId: 'part-oil',
      servicedAt: '2026-03-01T01:00:00.000Z',
      odometerKmSnapshot: 1200,
      cost: 100,
      note: null,
    });
    expect(toast.success).toHaveBeenCalledWith('logEntry.serviceSaved');
  });

  it('lets a service entry leave the odometer empty', async () => {
    const { submit } = show({ currentOdometerKm: 1200 });
    chooseService();
    type('log-odometer', '');
    submit();
    await waitFor(() =>
      expect(addServiceLog).toHaveBeenCalledWith(
        expect.objectContaining({ odometerKmSnapshot: null }),
      ),
    );
  });

  it('asks before saving a lower odometer', async () => {
    const { submit } = show({ currentOdometerKm: 1200 });
    type('log-odometer', '1000');
    submit();
    fireEvent.click(await screen.findByRole('button', { name: 'logEntry.review' }));
    expect(addFuelLog).not.toHaveBeenCalled();
    submit();
    fireEvent.click(await screen.findByRole('button', { name: 'logEntry.saveAnyway' }));
    await waitFor(() =>
      expect(addFuelLog).toHaveBeenCalledWith(expect.objectContaining({ odometerKm: 1000 })),
    );
  });

  it('reports every invalid field at once and clears errors when the type changes', async () => {
    const { submit } = show();
    type('log-time', '');
    type('log-cost', '1.234');
    type('log-liters', '0');
    submit();
    expect(await screen.findByText('logEntry.invalidDate')).toBeTruthy();
    expect(screen.getByText('logEntry.invalidCost')).toBeTruthy();
    expect(screen.getByText('logEntry.invalidLiters')).toBeTruthy();
    chooseService();
    expect(screen.queryByText('logEntry.invalidCost')).toBeNull();
    expect(addFuelLog).not.toHaveBeenCalled();
  });

  it('stays open and can be retried after a failed save', async () => {
    vi.mocked(addFuelLog).mockRejectedValueOnce(new Error('disk full'));
    const { submit } = show();
    submit();
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('logEntry.saveFailed'));
    expect(onSaved).not.toHaveBeenCalled();
    submit();
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  });
});

describe('editing', () => {
  it('updates fuel without touching its odometer or its exact time', async () => {
    const { submit } = show({
      editingEntry: { kind: 'fuel', log: fuelLog },
      currentOdometerKm: 9999,
    });
    expect(input('log-odometer')).toBeNull();
    expect(screen.queryByText('logEntry.entryType')).toBeNull();
    expect(input('log-time').value).toBe('2026-03-01T08:02');
    type('log-liters', '4');
    submit();
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(updateFuelLog).toHaveBeenCalledWith('account', 'fuel', {
      recordedAt,
      liters: 4,
      cost: 90000,
      note: 'full',
      isFullTank: true,
    });
    expect(addFuelLog).not.toHaveBeenCalled();
  });

  it('updates service without its odometer snapshot', async () => {
    const { submit } = show({ editingEntry: { kind: 'service', log: serviceLog } });
    expect(input('log-odometer')).toBeNull();
    type('log-note', 'changed');
    submit();
    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
    expect(updateServiceLog).toHaveBeenCalledWith('account', 'service', {
      partTypeId: 'part-oil',
      servicedAt: recordedAt,
      cost: null,
      note: 'changed',
    });
  });

  it('keeps the wall clock in the timezone the form was opened with', async () => {
    const { submit } = show({ editingEntry: { kind: 'fuel', log: fuelLog } });
    type('log-time', '2026-03-01T09:00');
    const { account, setAuthenticated } = useSessionStore.getState();
    await waitFor(() => setAuthenticated({ ...account!, timezone: 'UTC+00:00' }));
    expect(input('log-time').value).toBe('2026-03-01T09:00');
    submit();
    await waitFor(() =>
      expect(updateFuelLog).toHaveBeenCalledWith(
        'account',
        'fuel',
        expect.objectContaining({ recordedAt: '2026-03-01T02:00:00.000Z' }),
      ),
    );
  });
});
