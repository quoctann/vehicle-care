import { expect, test, type Page } from '@playwright/test';

const vehiclePath = '/v/13038800-180d-4bf0-97b7-1b30086c07a2';

function isControlled(page: Page) {
  return page.evaluate(() => !!navigator.serviceWorker.controller);
}

/**
 * Logging a refuel at a petrol station without signal is a core use. The page
 * must come from the precache even if this device never opened it online.
 */
test('the log entry page opens and saves offline without having been visited', async ({
  page,
  context,
}) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await context.addCookies([
    { name: 'pwa-fixture', value: 'signed-in', url: 'http://localhost:4180' },
  ]);
  await page.goto('/');
  await page.waitForURL(`**${vehiclePath}/home`);
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.reload();
  await expect.poll(() => isControlled(page)).toBe(true);

  await context.setOffline(true);
  // A full load leaves no module in memory: everything comes from the worker.
  await page.goto(`${vehiclePath}/log-entry`);
  expect(await page.evaluate(() => fetch('/__pwa/ready').then(Boolean, () => false))).toBe(false);
  await expect(page.getByRole('heading', { name: 'Mục ghi mới' })).toBeVisible();

  await page.locator('#log-cost').fill('50000');
  await page.getByRole('button', { name: 'Lưu mục ghi' }).click();
  await page.waitForURL(`**${vehiclePath}/home`);
  await page.goto(`${vehiclePath}/history`);
  await expect(page.getByText(/50\.000/).first()).toBeVisible();
  expect(errors).toEqual([]);
});
