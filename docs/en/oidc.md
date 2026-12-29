# OIDC sign-in and emergency administrator access

Administrators of the installation owner organization can configure an identity provider under **Security and access → OIDC sign-in**. The change applies to the entire installation. Register the [first administrator](first-admin.md) on the installation host first. A mapping becomes active only after the account holder proves control of the existing local account.

## Prepare the provider

- Use the `local` or `lan` profile with HTTPS terminated directly by the management server. Connect from loopback for `local`, or from a private address or loopback for `lan`. The server checks the socket peer. Public management, proxy or Tailscale TLS termination, and plain HTTP are unsupported.
- Use a trusted management certificate and keep clocks synchronized. Register one client for the **authorization code** flow with **S256 PKCE** and the `openid` scope. Select `none` for a public client or `client_secret_basic` for a confidential client.
- Register the exact **management origin with a trailing slash** shown in the console. For example, `https://admin.example.test:7400` uses `https://admin.example.test:7400/`. Omit fragments, queries and wildcards. The browser must be able to return to this private address.
- The HTTPS issuer must match discovery exactly. Omit user information, queries and fragments. Authorization, token and JWKS endpoints must share the issuer's HTTPS origin. The control plane makes bounded requests to public addresses permitted by its egress policy and refuses redirects. Supported ID token signatures are RS256, PS256 and ES256.
- Obtain each user's **exact case-sensitive `sub` for this client** from the provider. Each mapping needs an active local account, current membership of the owner organization and local MFA. Email, name and group claims never create accounts or grant roles.

## Connect and verify

1. Open **Security and access → OIDC sign-in → Configure OIDC**. Enter the issuer and client ID. For confidential clients, select **Use a client secret** and enter the secret. The server seals the secret at rest. Enter it again only when replacing it.
2. Check your own local account first and supply its `sub`. Use **Add account** for additional users, up to 64. Each account and each subject can occur only once. Saved subject values cannot be read back.
3. Enter your local Codename password and a **fresh authenticator code**. Review the full list of mappings and the effect on sessions. Select **Save and sign out**. A separate TOTP proof binds the settings to the administrator and the exact change. Saving invalidates everyone's web and CLI sessions, pending logins and OIDC requests. Existing passkeys and independently issued API tokens remain valid.
4. Select **Sign in with OIDC**. After provider authentication, continue in the same browser only if you initiated the request. Enter your **Codename password and authenticator code** on the first sign-in and your **authenticator code** on later sign-ins. Enter your provider password only at the provider. The console receives an HttpOnly session cookie. Provider tokens never go to the console or CLI.
5. Check for **Verified** next to your mapping. To require OIDC, reopen the settings, select **Turn off regular password sign-in**, and save with a fresh code. Your own verified mapping must remain in place. This also blocks regular password sign-in from the CLI. Review access needs before switching.

[Action-specific MFA and passkeys](passkeys.md) still apply to approvals, deployments and other protected operations. A code used for sign-in cannot be reused for an approval.

## Emergency access and recovery

The administrator saving the settings becomes the emergency administrator. Saving as a different administrator transfers this role. While OIDC is enabled, this account's local sign-in always requires a **direct private connection, local password and TOTP**. Recovery codes and passkeys cannot substitute for this check.

- During a provider outage, connect to the management address directly. Use the local sign-in form with the emergency account, local password and authenticator. This path makes no provider requests.
- On a single-host installation, run `codename auth login --local --context team --account owner` as a regular user on the installation host. Replace `owner` and `team` with the emergency account and your CLI context. Enter a fresh TOTP code at the emergency sign-in prompt. The CLI rejects `--recovery-code` for this account.
- A successful sign-in records an `emergencyLogin` audit event and an administrator notification in the same transaction as the session. Failure to record either prevents sign-in. Administrators see a console banner when access status refreshes in the next 24 hours. OIDC settings retain the latest emergency sign-in time. Notifications are in the console and require no external mail or chat service.
- Replace a subject by removing the old mapping and adding the new one. Remove inactive accounts. Enter subjects again after a change of issuer, client, management origin or trust generation. Replacing the client secret or switching its authentication method also requires fresh local account confirmation before regular passwords can be turned off.
- To recover, select **Turn off OIDC** and confirm with your password and a fresh TOTP. This removes the secret and mappings and restores regular password sign-in. Do this before switching to public or proxy-terminated management.
- Provider authorization and local verification each last five minutes. Use a single sign-in at a time in the same browser. After a refresh, interruption, timeout or another attempt in a second tab, start again from sign-in. A spent callback cannot be replayed. Keep authorization codes, full redirect URLs, cookies, secrets, tokens and subject identifiers out of support messages.

[Implementation references](../research/sources-oidc.md) · [한국어](../oidc.md)
