import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import LoginPage from '@/pages/login/LoginPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

// The two-factor setting protects the panel admin only. A reseller has no TOTP
// secret and the reseller endpoint never asks for a code, but the login page
// used to render the required field in reseller mode too, so every reseller
// was blocked behind a code it could not produce.
describe('login page two-factor field', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('is shown for the admin and hidden for a reseller', async () => {
    vi.spyOn(HttpUtil, 'post').mockImplementation(async (url: string) => {
      if (url === '/getTwoFactorEnable') {
        return new Msg(true, '', true);
      }
      return new Msg(true);
    });

    renderWithProviders(<LoginPage />);

    // Admin mode: the global setting is on, so the TOTP field is required.
    expect(await screen.findByPlaceholderText('Code')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Reseller Login' }));

    // Reseller mode: no code exists for this account, so the field disappears
    // and the form can be submitted with username and password alone.
    await waitFor(() => expect(screen.queryByPlaceholderText('Code')).toBeNull());
    expect(screen.getByRole('button', { name: 'Reseller Login' })).toBeTruthy();
  });
});
