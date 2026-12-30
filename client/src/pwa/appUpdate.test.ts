import { expect, it, vi } from 'vitest';
import { offerAppUpdate, requestAppUpdate } from './appUpdate';

it('checks for an update, reloads when there is none, and accepts a waiting one', async () => {
  const reload = vi.fn();
  const update = vi.fn(async () => undefined);
  const registration = { update, installing: null, waiting: null as object | null };
  const getRegistration = async () => registration as unknown as ServiceWorkerRegistration;

  await requestAppUpdate({ getRegistration, reload });
  expect(update).toHaveBeenCalledOnce();
  expect(reload).toHaveBeenCalledOnce();

  // Prompt mode announces a found update itself, so a reload here would skip consent.
  registration.waiting = {};
  await requestAppUpdate({ getRegistration, reload });
  expect(reload).toHaveBeenCalledOnce();

  const accept = vi.fn(async () => undefined);
  offerAppUpdate(accept);
  await requestAppUpdate({ getRegistration, reload });
  expect(accept).toHaveBeenCalledOnce();
  expect(update).toHaveBeenCalledTimes(2);
});
