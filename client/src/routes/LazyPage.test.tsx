// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { Component, type ReactNode } from 'react';
import '@/i18n';
import { vi as locale } from '@/i18n/locales/vi';
import { LazyPage } from './LazyPage';
import { lazyPage } from './lazyPageLoader';

const text = locale.translation.common;

beforeEach(() => void vi.spyOn(console, 'error').mockImplementation(() => undefined));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it('shows progress, then the page', async () => {
  const { Page } = lazyPage(async () => () => <p>ready</p>);
  render(
    <LazyPage>
      <Page />
    </LazyPage>,
  );
  expect(screen.getByRole('status').textContent).toBe(text.loadingPage);
  expect(await screen.findByText('ready')).toBeTruthy();
});

it('offers a reload when the code of the page cannot be fetched', async () => {
  const { Page } = lazyPage(() => Promise.reject(new TypeError('Failed to fetch')));
  render(
    <LazyPage>
      <Page />
    </LazyPage>,
  );
  expect(await screen.findByText(text.pageLoadFailed)).toBeTruthy();
  expect(screen.getByRole('button', { name: text.reloadPage })).toBeTruthy();
});

it('does not disguise a bug inside the page as a loading problem', async () => {
  class Outer extends Component<{ children: ReactNode }, { message?: string }> {
    state = { message: undefined };
    static getDerivedStateFromError = (error: Error) => ({ message: error.message });
    render() {
      return this.state.message ?? this.props.children;
    }
  }
  const { Page } = lazyPage(async () => () => {
    throw new Error('page bug');
  });
  render(
    <Outer>
      <LazyPage>
        <Page />
      </LazyPage>
    </Outer>,
  );
  expect(await screen.findByText('page bug')).toBeTruthy();
  expect(screen.queryByText(text.pageLoadFailed)).toBeNull();
});

it('preloading ignores failures and fetches the module once', async () => {
  const load = vi.fn(async () => () => <p>ready</p>);
  const { Page, preload } = lazyPage(load);
  await preload();
  render(
    <LazyPage>
      <Page />
    </LazyPage>,
  );
  expect(await screen.findByText('ready')).toBeTruthy();
  expect(load).toHaveBeenCalledOnce();

  const offline = vi.fn().mockRejectedValueOnce(new TypeError('offline'));
  const failing = lazyPage(offline.mockResolvedValue(() => <p>later</p>));
  await expect(failing.preload()).resolves.toBeUndefined();
  render(
    <LazyPage>
      <failing.Page />
    </LazyPage>,
  );
  expect(await screen.findByText('later')).toBeTruthy();
});
