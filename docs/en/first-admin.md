# First administrator registration and resuming

Start the API on the Linux [control plane installation](control-plane-install.md) host and have your
authenticator ready. The local Unix socket accepts the first administrator once. Keep the management
port private and leave the setup token in place. To enroll a second host, select a private IPv4 address
reachable from that node with `--gateway-ip` during installation.

With `--first-admin owner`, the [candidate installer](control-plane-install.md) starts the same local registration flow after startup checks.
Once registration is complete, switch to a regular account without transferring secrets. To prepare the Hello scope at login,
use `codename first-run --local --context team --account owner` as shown in the [quickstart](quickstart.md#save-the-profile-and-registry).
The wizard cannot create or recover the first administrator.

## First-time registration

Run the status check on the installation host. Continue with the second command if `next` is `begin`.
For any other value, see [If you were interrupted](#if-you-were-interrupted).

```sh
sudo /usr/local/bin/codename setup --status -o json
sudo /usr/local/bin/codename setup --account owner
```

1. Replace `owner` with your account name, up to 254 UTF-8 bytes without whitespace or control characters.
   Enter the same password twice at the hidden prompts. Use at least 12 characters and at most 1,024 UTF-8 bytes.
2. Import the indicated `/run/.codename-setup-*` file with a trusted authenticator provisioning tool.
   The root-only `0600` file contains a single TOTP URI. The CLI removes it after input, interruption or expiry.
   If your app cannot import a file directly, use a local offline provisioning tool that reads it from disk.
   Keep the URI out of terminal output, command arguments, shell history and logs.
3. Enter the six-digit time-based code (TOTP, SHA-1, 30 seconds). Check for `phase=Ready` and `next=done`.
   Sign in separately as your normal OS user after registration.

`setup` uses the file interface of `/usr/local/bin/codename-server init --first-admin`.
The server tool connects to `/run/codename/bootstrap/local.sock` as `codename-api`.
Root retains control of `/etc/codename/setup-token` and the pending record. For a different API account,
socket or path, use the [direct invocation](#custom-installations) below.

### Store both recovery files

| Output field and default path | Purpose and checks |
| --- | --- |
| `recoveryKitFile` · `/etc/codename/recovery-master.age` | The master key copy created at installation for backup recovery. The CLI checks only that it is a nonempty regular file owned by root with mode `0400`. |
| `recoveryCodesFile` · `/etc/codename/setup-token.recovery-codes` | Ten single-use codes for signing in as the first administrator, one per line. The server tool checks root ownership, mode `0600` and the ten-line format. It does not check whether individual codes have been used. |

Move each file to a secure offline location away from the installation host and verify the saved copy.
Keep their contents out of screen output and diagnostics. A file you already moved may be absent from status.
The server cannot display the codes again, even if the completion response was lost or the disk write failed.
If the account is `Ready` but the code file is missing, check earlier copies and keep your authenticator.

## Connection profile and first login

Use your **normal OS account** with an unlocked OS keyring. Wait for the authenticator code to change
and use a fresh code. On the installation host the following command selects `https://127.0.0.1:7400`
and the installed public management CA at `/etc/codename/management-ca.pem`.

```sh
codename auth login --local --context team --account owner
codename context show
codename auth status -o json
codename status -o json
codename org list -o json
```

- Successful login creates or updates the `team` context and makes it active. The user configuration directory
  holds connection settings and a copy of the public CA used for verification. The OS keyring holds the session.
  If a saved server or CA differs, verify the installation before choosing another name. `--local` rejects SSH,
  `CODENAME_TOKEN` and conflicting server or CA settings.
- Check that `auth status` reports `mfaVerified=true` and `status` reports `accessProfile=local` and
  `publicExposure=false`. Select the intended organization's `metadata.uid` from the list, set
  `export CODENAME_ORG='<organization UUID>'` and continue to [enrolling a second server and checking resources](node-install.md).
  Use `codename token create --node-config-file` to prepare separate files for the enrollment token and installation settings.
  For an existing node with an expired certificate, [return with the same identity](node-install.md#returning-after-certificate-expiry).
  For permanent retirement, [revoke the agent and decommission the server](node-install.md#revoking-an-agent-and-decommissioning-a-server).
- For automation prepare two separate `0600` files owned by the CLI user. Put one password line in the first
  and a fresh six-digit TOTP in the second. Do not reuse the enrollment code. The OS keyring is still required.

```sh
codename auth login --local --context team --account owner --non-interactive \
  --password-file /private/password --totp-file /private/login-code
```

Remove the caller-owned input files immediately after use. Existing integrations can use
`--account owner --from-stdin` for two lines containing the password and a fresh code, or omit `--account`
and use `--from-stdin` for JSON containing `account`, `password` and `totp`. Keep the file and stdin modes
separate. Keep credentials out of shell history, arguments and environment variables.

**If the server has no keyring**, sign in from a management workstation with one. Obtain only the public
management CA from the installation host through a trusted channel and prepare your SSH agent or `--ssh-identity`.
Replace the SSH host below and independently verify its host key fingerprint on first connection.
For a non-interactive first connection, supply the verified `--ssh-fingerprint`.

```sh
CODENAME_SERVER=https://127.0.0.1:7400 CODENAME_CA_FILE="$HOME/codename-management-ca.pem" \
  codename auth login --ssh ops@cp.example.test --context team --account owner
codename auth status -o json
codename status -o json
```

The context retains the SSH settings and management CA, so subsequent commands can omit those two variables.
See [CLI connection settings](cli.md#connection-settings) for context and environment precedence.

If your installation uses an HTTPS management hostname, you can add an [administrator passkey](passkeys.md) after sign-in to verify your identity when approving or applying changes in the console. On the default IP-based installation, continue using TOTP.

## If you were interrupted

`sudo codename setup --status -o json` leaves registration and files unchanged. If another terminal is
registering the account, finish or stop that operation before checking `next`.

| `phase` | `next` | What to do |
| --- | --- | --- |
| `Pending` | `begin` | Run `sudo codename setup --account owner`. The server validates the setup token at this point. |
| `Pending` | `verify` | Run `sudo codename setup --resume` before `expiresAt`. If the app is already configured, just enter a fresh code. |
| `Pending` | `renew` | Reissue the token with the installation UUID and command below. |
| `Ready` | `done` | Registration is complete. Use `sudo codename setup --resume` to clear any leftover pending record without a code. This never recreates the account or recovery codes. |

Use the single-use setup token within 10 minutes of issuance. At the start of registration the server tool saves
the consumed token and enrollment details in `/etc/codename/setup-token.pending` (root-only `0600`) and removes
the original token file. **Never transfer this whole record to the authenticator.** Verification must finish within
5 minutes of starting. If a code is refused, check your clock and resume with a fresh code. Move any pre-existing
recovery codes file to safety. After a forced termination, confirm the process has stopped, then secure and remove
any leftover `/run/.codename-setup-*` files from that attempt.

If the initial reply was lost, a spent token file may remain and status may report `begin`. Retry with the same
account. If status then reports `renew`, follow the steps below. `codename-server init --resume` invalidates the
incomplete registration. Replace its entry in the authenticator with the new URI.

```sh
sudo /usr/local/bin/codename-server init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key \
  --setup-token-file /etc/codename/setup-token
sudo codename setup --account owner
```

## When called from an installer

Prepare the password and the six-digit code separately, one line each in regular `0600` files owned by root.
Use absolute paths in a root-owned directory that other users cannot write. The example assumes
`/run/first-admin` has already been prepared with mode `0700`.

```sh
sudo codename setup --account owner --password-file /run/first-admin/password \
  --totp-uri-file /run/first-admin/authenticator.uri --non-interactive -o json
# Import the URI into the authenticator and prepare a fresh code file.
sudo codename setup --resume --totp-file /run/first-admin/code --non-interactive -o json
```

The first call stops at `verify`. `--totp-uri-file` creates a new `0600` file containing only the URI and
refuses to overwrite an existing file. To repeat the first call for the same pending account, omit that
option or supply a new path. This reuses the pending challenge without rereading the password. At `done`,
both calls skip all input files. The caller must delete the input files and exported URI immediately after use.

`-o json` writes one JSON line to stdout and guidance to stderr. Exit code 0 means that the query or step
succeeded. A `renew` query can also succeed, so check for `next=done` to confirm completion. Invalid arguments
or execution privileges return 2. Authentication refusal or expiry returns 3. For other errors or interrupted
output, verify the API service and paths, then check `--status` again.

### Custom installations

For a manual [role layout](../../deploy/roles/README.md#설치-db-초기화와-설정-토큰) (Korean), use the server
tool's file interface from a root shell with the actual API account, socket and token path. The server tool
returns 2 for bad arguments or privileges and 1 for other failures.

```sh
first_admin() {
  /usr/local/bin/codename-server init --first-admin --api-uid "$(id -u codename-api)" \
    --socket /run/codename/bootstrap/local.sock --setup-token-file /etc/codename/setup-token "$@"
}
first_admin --status
first_admin --account owner --password-file /run/first-admin/password
# Have your provisioning tool pass only the totpURI field in pendingFile JSON to the app.
first_admin --resume --totp-file /run/first-admin/code
```
