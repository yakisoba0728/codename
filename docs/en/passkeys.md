# Administrator passkeys

Administrators of the installation owner organization can use a passkey in the web console to verify **one action**, such as approving, denying or applying a change. Regular password sign-in requires an account, a password and an authenticator code (TOTP) or a single-use recovery code. [OIDC and emergency sign-in](oidc.md) require a local authenticator code. Register the [first administrator](first-admin.md) locally on the installation host.

## Before you start

- **Check the management address.** Use the exact HTTPS management hostname and port registered for this installation, with a certificate your browser trusts. On the [default single-host installation](control-plane-install.md), the management address is an IP address. Keep using TOTP there. Do not substitute `localhost` in the address bar or bypass a certificate warning.
- If you provision the control plane separately, prepare the listener, DNS and certificate for the `--management-origin` passed to `codename-server init`. For example, a private management origin of `https://admin.example.test:7400` uses `admin.example.test` as its relying party ID and verifies the full origin including the port. Private management access is sufficient.
- Use a WebAuthn browser and a device that supports verification with a PIN or biometrics. Codename requires user presence and user verification on each ceremony. Synced passkeys are supported. Codename does not verify the hardware vendor or device provenance. [WebAuthn references](../research/sources-passkeys.md)
- **Adding or revoking a key ends all existing web and CLI sessions for your account and invalidates the PAT, AI and CI tokens it issued.** Check which tools and scheduled jobs depend on those tokens, then reissue the ones you need after the change.

## Register a passkey

1. Sign in to the management console and open **Security and access → My passkeys → Add passkey**.
2. Choose a unique name of up to 64 characters. Keep secrets and recovery codes out of the name. Each account can have up to eight active keys.
3. Select **Verify on device** and complete the device prompt. Cancelling or closing the dialog at this stage leaves the key unregistered on the server.
4. Review the name, deadline and impact on tokens. Check the confirmation box, enter a **fresh authenticator code** and select **Register and sign out**. A code already used to sign in cannot be reused. Finish within two minutes of starting device verification or before your session expires, whichever comes first.
5. Sign in again and check the name and creation time in **My passkeys**. Last used records a successful passkey check. Check the approval or operation separately for the outcome of the action.

## Approve or apply a change

Compare the plan ID and digest with your independent review materials before making a decision. To apply a change, review the target and impact and type the exact target name when required. Choose **Verification for this action → Passkey** and submit to start the device prompt.

Approval and apply are separate actions. Each proof is bound to your session, action, target, scope and request digest. It can be used once for up to 90 seconds. If you cancel or cannot use a device, explicitly select **Authenticator code** and enter a fresh code. There is no automatic fallback.

## Loss and recovery

- For a lost device, sign in with your authenticator, open **My passkeys → Revoke passkey**, check the name and enter a fresh authenticator code. Select **Revoke and sign out**. You can do this without the missing device. Your other active keys remain registered.
- If you lost your authenticator, follow [Recovery](recovery.md). **Signing in with a recovery code invalidates the previous passkeys.** Recovery codes cannot replace the authenticator code required to register or revoke a passkey.
- After the management origin changes or a restore advances the trust generation, sign in again and register keys for the current origin. Returning to the previous address does not reactivate the previous keys.
- If you cancelled or timed out after creating a device credential, check the server’s list before retrying. The credential may remain in your passkey manager even if registration did not finish. Revoking a key on the server does not remove it from your manager.

## API boundaries

Settings require a management web cookie session. The endpoints are `GET /api/v1/auth/passkeys`, `POST /api/v1/auth/passkeys/registration`, `POST /api/v1/auth/passkeys/registration/verify` and `POST /api/v1/auth/passkeys/revoke`. Writes require the session CSRF token and an exact Origin check.

In the [API contract](../../api/openapi/openapi.yaml), omitting `method` from `startStepUp` keeps TOTP as the default. Only a web session requesting `passkey` can complete the corresponding WebAuthn challenge. Registration and revocation require separate TOTP proofs. Do not pass device responses to CLI or MCP clients.

[한국어](../passkeys.md) · [Management origin changes](../design/03-security.md#82-관리-출처-변경)
