# Google OIDC: implementation and API flow

This document explains the **current** Google OpenID Connect (OIDC) implementation. It is a reading guide, not a second architecture specification; `.docs/decision.md` remains the source of truth for contracts and invariants.

## 1. Mental model

Google is only one way to prove an account's identity. It does **not** replace the application's normal authentication mechanism:

- Google handles the authorization-code + PKCE exchange and returns an OIDC ID token to the backend.
- The backend verifies that token and resolves the stable Google subject (`sub`) to a local account.
- The application then uses its existing opaque `sid` session cookie and double-submit CSRF cookie. The frontend never receives or stores Google tokens.
- Sign-in and sign-up use the same `login` flow. An unknown Google identity creates an account; an existing identity signs into its linked account.
- Settings has a separate `link` flow for attaching Google to an already authenticated password account.

There are two different callbacks/redirects to keep separate:

1. **Google -> backend:** `GOOGLE_REDIRECT_URL`, exactly `/auth/google/callback`. This receives `code` and `state` and performs authentication.
2. **Backend -> frontend:** `FRONTEND_REDIRECT_URL` plus `/`, `/sign-in`, or `/settings`. This only establishes browser navigation and user feedback; it does not pass Google credentials.

## 2. High-level request path

```text
React sign-in/sign-up page
  |  full-page navigation (not fetch)
  v
GET /auth/google/start
  |  create Redis transaction + browser-binding cookie
  |  302: state + nonce + PKCE challenge
  v
Google authorization endpoint
  |  user authenticates/consents
  |  302: code + state (or provider error)
  v
GET /auth/google/callback
  |  consume Redis state once; check browser and starting sid cookie
  |  exchange code + PKCE verifier; verify OIDC ID token
  |  resolve/create PostgreSQL account and identity
  |  create application session in Redis and rotate old sid
  |  set sid + csrf_token cookies
  v
Frontend `/`
  |  normal App startup calls GET /auth/session
  v
Authenticated workspace
```

The Settings link flow uses the same Google transaction and callback, but it inserts only an identity for the original account and does not create a new session.

## 3. Codebase map by layer

| Layer | Main files | Responsibility |
|---|---|---|
| Frontend entry | `client/src/pages/auth/SignInPage.tsx`, `SignUpPage.tsx` | Start a full-page navigation to the backend. Both pages intentionally share the login flow. |
| Frontend API | `client/src/api/client.ts` | Build the start URL; call status/link JSON APIs with cookies and CSRF handling. |
| Frontend callback feedback | `client/src/lib/googleAuth.ts`, `client/src/hooks/useGoogleCallback.ts` | Read allowlisted backend feedback and remove OAuth-related query parameters from browser history. This is not the OIDC callback itself. |
| Frontend account linking | `client/src/components/settings/GoogleAccountCard.tsx`, `client/src/lib/googleAccount.ts` | Load status, reauthenticate with a password, validate the returned Google URL, and navigate to Google. Session-generation guards reject stale responses. |
| Route registration | `server/internal/adapters/httpapi/server.go` | Register public start/callback routes and authenticated status/link routes. |
| HTTP adapter | `server/internal/adapters/httpapi/google_handlers.go` | Cookies, redirects, request/response translation, and handler-level rate limits. |
| Application use case | `server/internal/application/user/google.go` | Begin/complete transactions, reauthenticate linking, bind sessions, and create/rotate login sessions. |
| Application ports | `server/internal/application/user/google_port.go` | Define `GoogleState`, verified claims, and interfaces implemented by infrastructure adapters. |
| Google adapter | `server/internal/adapters/google/provider.go` | OIDC discovery, authorization URL, code exchange, PKCE, and ID-token/claim verification. |
| Redis adapter | `server/internal/adapters/redis/google.go` | Save and atomically consume short-lived OAuth transactions. |
| PostgreSQL adapter | `server/internal/adapters/postgres/google.go` | Resolve/create accounts, seed new-account data, and link Google identities. |
| Composition/configuration | `server/cmd/api/main.go`, `server/internal/platform/config/config.go` | Validate settings, initialize discovery, and inject the provider and the stores. |
| Schema | `server/db/migrations/1792981786_google_identities.up.sql`, `server/db/queries/google_identities.sql` | Persist `(provider, subject)` identity ownership and enforce one Google identity per account. |

## 4. HTTP API surface

| Endpoint | Authentication/middleware | Request | Success/result |
|---|---|---|---|
| `GET /auth/google/start` | Public; API and auth/IP rate limits | No body. Existing `sid`, if any, is read from the cookie. | `302` to Google. On failure, `302` to frontend sign-in with an allowlisted `google_error`. |
| `GET /auth/google/callback` | Public; no session or CSRF requirement. Valid single-use transaction state is the authorization boundary. | `state` plus `code`, or a provider `error`. | Login: set app cookies and redirect to `/`. Link: redirect to `/settings?google=linked`. Errors redirect to sign-in/settings. |
| `GET /auth/google/status` | Valid session | `?expected_account_id=<account-id>` | `200 {enabled, linked, has_password}`. Missing expected ID is `400`; an ID different from the session account is `409`. |
| `POST /auth/google/link` | Valid session + CSRF; auth/IP and 5-per-account/15-minute limits | `{password, expected_account_id}` | `200 {authorization_url}`. The frontend validates this URL, then performs a full-page navigation. |
| `GET /auth/session` | Valid session; used after login redirect | Session cookie | Returns the current account so the normal session store can hydrate. No Google-specific data is used for hydration. |

`expected_account_id` is a stale-tab/session precondition. It is never treated as proof that the caller owns that account; the session remains the authorization source.

## 5. What one OAuth transaction contains

`GoogleService.Begin` creates a `GoogleState` and the HTTP handler creates its browser binding. The record is stored for 10 minutes under `google:state:<state>` in Redis.

| Value | Where it lives | Purpose |
|---|---|---|
| `state` (`login.<random>` or `link.<random>`) | Google authorization URL, callback query, Redis key | Unpredictable transaction identifier and OAuth CSRF protection. The prefix is only a redirect-destination hint if the stored record is unavailable. |
| `browser` | Redis record + per-transaction HttpOnly cookie | Proves that the callback returns to the same browser transaction. It is compared in constant time. |
| `nonce` | Redis record; sent to Google and returned inside the ID token | Binds the verified ID token to this transaction and prevents token replay/substitution. |
| `verifier` | Redis record only | PKCE secret sent during code exchange. Google receives only its S256 challenge in the authorization URL. |
| `SessionID` (`sid`) | Redis snapshot + ordinary session cookie | Ensures the callback has the same session ID as when the flow started. Login also binds this value, even though login does not require an existing session. |
| `AccountID`, `AuthVersion` | Redis record for `link` only | Bind linking to the reauthenticated account and credential generation. |

The browser-cookie name contains a truncated SHA-256 digest of `state`, not the state itself. Consequently, each pending tab/attempt has its own cookie and callback cleanup cannot clear another transaction's binding. Production uses a Secure, host-only `__Host-...` cookie; both modes use HttpOnly and `SameSite=Lax`.

Redis `SETNX` prevents accidental state-key replacement. Callback processing uses `GETDEL`, so the transaction is single-use even when the user cancels or a later validation, provider exchange, or database operation fails. A replay normally becomes `expired`; retrying requires a new start/link operation.

## 6. Login and Google sign-up flow

1. **The user clicks Google on sign-in or sign-up.** Both `handleGoogle` functions assign `window.location.href` to `/auth/google/start`. This must be document navigation rather than `fetch`, because the backend responds with a chain of browser redirects. The PWA service worker must let that navigation reach the network: `navigateFallbackDenylist` in `client/vite.config.ts` exempts every nginx-proxied path from the cached app shell, covering both `/auth/google/start` here and `/auth/google/callback` on the way back.
2. **`googleStart` creates a login transaction.** It generates the browser binding, snapshots the current `sid` cookie when present, and calls `GoogleService.Begin(..., "login", ...)`.
3. **`Begin` generates state, nonce, and PKCE verifier.** It stores the complete transaction in Redis and asks the provider adapter for an authorization URL.
4. **The HTTP handler sets the transaction cookie and returns `302` to Google.** The URL requests only `openid email profile`, includes state/nonce/PKCE S256, and uses `prompt=select_account`. No offline access is requested.
5. **Google returns to the backend callback.** `googleCallback` derives the state-specific cookie name, reads the browser binding and current `sid`, expires only that transaction cookie, and calls `GoogleService.Complete`.
6. **`Complete` consumes and validates the transaction.** It consumes Redis state before provider work, then checks the browser value and exact starting `sid` cookie. Provider cancellation is handled only after those checks. Invalid, expired, replayed, or mismatched transactions cannot reach code exchange. Login does not revalidate the starting session server-side; the stronger active-session/auth-version checks are specific to linking.
7. **`Provider.Verify` performs the backend code exchange.** It sends the authorization code, client credentials, and PKCE verifier to Google; receives the ID token; and verifies it as described in section 8.
8. **`GoogleAccount` resolves or creates the local account.** Existing `(google, sub)` wins even if Google email/name changed. A new identity with an unused email creates a passwordless account and all required initial data. An existing email without that identity produces `email_exists`; there is no automatic email-based merge.
9. **`completeGoogleLogin` creates the normal application session.** The session contains the account ID, current auth version, CSRF token, and expiry in Redis. If a starting `sid` existed, it is deleted after the new session is created. Failure to delete the old session triggers a best-effort delete of the new one and returns `unavailable`; that cleanup error is ignored.
10. **The callback sets ordinary app cookies and redirects to `/`.** `sid` is HttpOnly; `csrf_token` is readable by the frontend for the CSRF header. Neither is a Google token or JWT.
11. **Normal application hydration establishes frontend state.** `App.tsx` calls the session store's `hydrate`, which requests `/auth/session`. The frontend does not infer authentication from a redirect query parameter.
12. **Google sign-up ends here too.** It does not use the email/password check-email page. New-account email verification depends on Google's authority for the address, as described below.

PostgreSQL account creation and Redis session creation are not one distributed transaction. If session creation fails after a new account commits, retrying Google login resolves the already-created identity instead of duplicating the account.

## 7. Settings link flow

1. **`GoogleAccountCard` loads status.** It calls `GET /auth/google/status?expected_account_id=...` online and captures the account ID plus session generation. Responses from an old account/session cannot update the current form.
2. **The card offers linking only when appropriate.** Google must be enabled, the account must not already be linked, and the account must have a password. This is an online-only security action; it does not write entities, the outbox, or local session caches.
3. **The user reauthenticates.** The card clears its local password state before awaiting the request and sends `{password, expected_account_id}` to `/auth/google/link` through the normal credentialed/CSRF API wrapper.
4. **`googleLink` and `Begin(..., "link", ...)` validate the operation.** The original session must exist; expected account must equal the session account; session/account auth versions must match; bcrypt password verification must succeed; and the account must not already have Google linked.
5. **The backend returns a Google authorization URL.** It also creates the same kind of Redis transaction and browser cookie as login, but now the record includes the reauthenticated account and auth version.
6. **The frontend validates before navigating.** `trustedGoogleAuthorizationUrl` requires HTTPS, exact host `accounts.google.com`, no non-default port, and no userinfo. Then the browser performs a full-page navigation.
7. **The callback revalidates the original session.** Browser and exact `sid` checks still apply. `checkLinkSession` runs both before and after the provider exchange so logout, session replacement, or auth-version changes invalidate the attempt.
8. **PostgreSQL performs the final conditional link.** `LinkGoogle` locks the subject/account work, checks the expected auth version again, and inserts the identity. Unique constraints distinguish `identity_linked` (this Google subject belongs elsewhere) from `already_linked` (this account already has Google).
9. **No new session is created.** Success redirects to `/settings?google=linked`. That query is only feedback; the card independently fetches status to determine the actual linked state. There is no unlink flow in the current implementation.

## 8. OIDC verification and identity rules

`server/internal/adapters/google/provider.go` is the only layer that speaks Google's protocol.

At startup, `New` performs OIDC discovery for `https://accounts.google.com` and configures Google's endpoints and an ID-token verifier for this client ID. During `Verify`:

1. Exchange the code with the PKCE verifier.
2. Require an ID token in the token response.
3. Let `go-oidc` verify token signature/JWKS, issuer, audience, and time validity.
4. Extract `sub`, email, name, `email_verified`, hosted domain (`hd`), and authorized party (`azp`).
5. Require verified email, nonempty subject, exact constant-time nonce match, and an acceptable `azp` when present/needed.
6. Normalize email to trimmed lowercase. The application service additionally limits subject length and validates email syntax before persistence.

Two email concepts are deliberately different:

- `email_verified=true` is required to accept the Google identity.
- `EmailTrusted` is true only for `@gmail.com` or an address with a Workspace `hd` claim. Only this stronger authority marks a newly created local account's email as verified for account-recovery purposes.

Identity ownership is keyed by **Google `sub`, not email**. Existing identities never overwrite local email/name merely because Google profile data changed. A new local account, account sequence, seeded part types/changefeed rows, and identity are committed in one PostgreSQL transaction. Email uniqueness rejects implicit account linking; the user must sign in with the existing password account and explicitly use Settings linking instead.

## 9. Redirects and error handling

Backend redirect targets are fixed from configuration and purpose; the frontend does not supply an arbitrary return URL.

| Public code | Typical cause |
|---|---|
| `cancelled` | Google returned `access_denied` for an otherwise valid transaction. |
| `expired` | Missing/replayed/expired state, browser or `sid` mismatch, or invalidated link session/auth version. |
| `email_exists` | A new Google identity uses an email already owned by another local account. |
| `identity_linked` | The Google subject is already linked to a different account. |
| `already_linked` | The current local account already has a Google identity. |
| `unavailable` | Google is disabled or a required dependency/session operation is unavailable. |
| `failed` | Invalid provider response/code/token/claims or any error not safe to expose separately. |

- Login start/callback errors go to `/sign-in?google_error=<code>`.
- Post-Google link callback errors go to `/settings?google_error=<code>`.
- Status and link API failures before Google navigation return normal JSON errors instead; `GoogleAccountCard` displays those directly.
- `googleRedirect` and the frontend each allowlist these codes; unknown values become `failed`.
- `useGoogleCallback` handles the **backend's frontend redirect**, displays feedback, and strips Google/OAuth parameters from history while preserving unrelated query values. It performs no token exchange and grants no authentication.
- Raw provider error descriptions, codes, state, tokens, and secrets are not forwarded to the UI.

## 10. Security and consistency invariants

When modifying this flow, preserve these properties:

- State, nonce, PKCE, browser binding, and session binding protect different things; one does not replace another.
- Consume state atomically before provider work. Never change the transaction to reusable state.
- Keep `sid` and Google transaction cookies HttpOnly and `SameSite=Lax`; keep production transaction cookies Secure and host-only with the `__Host-` requirements.
- The callback is registered outside session/CSRF middleware because the user is returning from Google. Its authority comes from valid single-use state plus browser/session binding, not from skipping validation.
- Verify ID tokens at the backend and never pass Google access/ID/refresh tokens to React or IndexedDB.
- Never auto-link by email. Only `(provider, subject)` establishes an existing identity, and each account can have at most one Google identity.
- Link only to the exact reauthenticated account/session/auth version. Repeat checks after provider work and in the database transaction.
- Keep error redirects allowlisted and avoid logging callback query values. Google handlers also set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.
- Linking and login method changes do not clear local IndexedDB entities or outbox data and do not change the sync protocol.

## 11. Configuration and startup

Relevant environment variables are shown in `.env.example`:

- `GOOGLE_OAUTH_ENABLED`: disabled by default. When disabled, login redirects with `unavailable`; status still reports account information with `enabled=false`; link returns unavailable.
- `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET`: required when enabled; backend-only secrets.
- `GOOGLE_REDIRECT_URL`: exact public **backend** callback, with path `/auth/google/callback`; register this exact URI in Google Cloud.
- `FRONTEND_REDIRECT_URL`: frontend origin used for fixed post-auth redirects. It is different from `FRONTEND_ORIGIN`, which controls CORS.
- `COOKIE_SECURE`: required in production when Google is enabled. Production redirect URLs must use HTTPS; local HTTP is allowed only for localhost/loopback configuration.

`config.Load` validates these settings. During composition in `server/cmd/api/main.go`, enabled Google authentication performs discovery with a startup deadline; discovery failure prevents API startup. The resulting provider, the PostgreSQL account store and the Redis store are injected into `GoogleService`, then into the HTTP server.

## 12. Suggested reading order

For the shortest path through the implementation:

1. `client/src/pages/auth/SignInPage.tsx` (`handleGoogle`)
2. `server/internal/adapters/httpapi/google_handlers.go` (`googleStart`, then `googleCallback`)
3. `server/internal/application/user/google.go` (`Begin`, then `Complete`)
4. `server/internal/adapters/redis/google.go` (transaction lifetime)
5. `server/internal/adapters/google/provider.go` (`AuthorizationURL`, then `Verify`)
6. `server/internal/adapters/postgres/google.go` (`GoogleAccount`, then `LinkGoogle`)
7. `client/src/hooks/useGoogleCallback.ts` and `client/src/lib/googleAuth.ts` (feedback only)
8. `client/src/components/settings/GoogleAccountCard.tsx` and `client/src/lib/googleAccount.ts` (separate linking flow)
