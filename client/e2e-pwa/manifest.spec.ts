import { expect, test } from '@playwright/test';

/**
 * Regression for Android 16 / installed PWA system navigation color.
 * The manifest's theme_color drives the WebAPK default window chrome and
 * system navigation background on many Android builds; it is the dark brand
 * neutral on purpose. background_color is the splash screen and matches the
 * app's light surface. While the app runs, ThemeColorSync sets the color
 * through the meta theme-color tag.
 */
test('production manifest uses the dark neutral theme on a light splash background', async ({
  request,
}) => {
  const response = await request.get('/manifest.webmanifest');
  expect(response.ok()).toBe(true);
  expect(response.headers()['content-type']).toContain('application/manifest+json');

  const manifest = await response.json();
  expect(manifest.theme_color).toBe('#18181b');
  expect(manifest.background_color).toBe('#f9f9fb');
});
