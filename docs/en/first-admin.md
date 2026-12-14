# First administrator registration and resuming

Run this once, on a new installation, **from a root terminal on the installation host**. Have an authenticator app ready. Registration uses the local Unix socket, so you do not need to expose the management port externally.

Finish the [control plane installation](control-plane-install.md), or complete the steps up to [installation database initialization and the setup token](../../deploy/roles/README.md#설치-db-초기화와-설정-토큰) (Korean), and start the API service. The examples below assume an installation where the API service account is `codename-api` and `CODENAME_BOOTSTRAP_SOCKET` is `/run/codename/bootstrap/local.sock`. If you changed the paths at installation time, change the two paths below to the same values.

```sh
api_uid=$(id -u codename-api)
socket=/run/codename/bootstrap/local.sock
token=/etc/codename/setup-token

first_admin() {
  codename-server init --first-admin --api-uid "$api_uid" \
    --socket "$socket" --setup-token-file "$token" "$@"
}

first_admin --status
```

The function above is valid only in the current shell. If you opened a new terminal, run this part again. You do not need to copy the setup token to the API account or change file permissions.

## First-time registration

1. Run `first_admin --account owner`. You may use the account name you want to log in with instead of `owner`. It may be up to 254 bytes in UTF-8, with no spaces.
2. Enter the password twice. The characters you type are not shown. It must be at least 12 characters and at most 1,024 bytes in UTF-8.
3. In your authenticator app, add the account manually and enter the key shown in the terminal. Choose time-based (TOTP), 6 digits, 30 seconds, SHA-1, and type the 6 digits shown in the app into the terminal. Do not share or record your screen while the registration key is visible.
4. Registration is complete when `"phase":"Ready"` appears. The file shown in `recoveryCodesFile` holds 10 one-time recovery codes, one per line. Move it to a safe place outside the installation host. These codes serve a different purpose from the backup recovery kit created at installation.

Registration alone does not log you in. For a [regular CLI login](cli.md#human-sessions-and-per-action-mfa), wait until the number in your authenticator app changes and use the new number.

## If you were interrupted

First run `first_admin --status` with the same API account, socket and setup token path, and check `next`. The status query does not change the registration or delete files. If a registration is in progress in another terminal, finish or abort it and then query again.

| `phase` | `next` | What to do |
| --- | --- | --- |
| `Pending` | `begin` | The setup token file exists. Run `first_admin --account owner`. The server validates the token at this point. |
| `Pending` | `verify` | Run `first_admin --resume`. The same registration key is shown. If you have already added it to the app, enter only the current number. |
| `Pending` | `renew` | Re-issue the setup token with the procedure below. |
| `Ready` | `done` | Registration is complete. Running it again does not create a new account or recovery codes. |

Use the setup token within 10 minutes of issuance. Once registration starts, the registration data is stored in `setup-token.pending` in the same folder instead of the token file. Do not share this file or leave it in logs. You have 5 minutes after the registration starts to enter the verification number. If you stop before `expiresAt` or enter the number wrongly, you can continue with `first_admin --resume`. On completion, the temporary file is deleted. If the phase is `Ready` but a notice about cleaning up the temporary file appears, run `first_admin --resume`. Since registration is already finished, it only cleans up the temporary file, without a verification number. If you get an error that a file cannot be verified, check the API account and socket path used for registration, and the file owner and permissions. Files that cannot be verified are not deleted.

If the response is lost right after the registration start request, the token file may remain and show `begin`. The token may already have been used in that case, too. If a re-issue notice appears when you start again with the same account, follow the procedure below.

**If the token or the registration time has expired**, run the command below with the UUID and files used for the installation. The paths shown are those written by `install control-plane`; manual (`deploy/roles`) installs use the key path chosen at install time. `init --resume` invalidates the existing registration and issues a new token. If you had added an unfinished entry to your authenticator app earlier, replace it with the new registration key.

```sh
codename-server init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key \
  --setup-token-file "$token"
first_admin --account owner
```

`Ready` means the first administrator is registered on the server. `recoveryCodesFile` is shown only when the file owner, the permissions and the format of the 10 recovery code lines in `setup-token.recovery-codes` in the same folder have been verified. Whether each code is still usable is not queried. If the response is lost right after completion, if the write to disk failed, or if the file was moved or its content truncated, this entry may be missing. The server does not show the codes again. First check your existing storage location and keep the account in your authenticator app.

If a recovery code file already exists before registration is finished, the CLI stops before reading the verification number. Move the existing file to a safe place and then continue with `first_admin --resume`.

## When called from an installer

Interactive registration uses the `--account` call above. File input is run in two steps. Prepare the password and the verification number each in a root-owned `0600` regular file, on one line. Use absolute paths everywhere. The directory holding the files must be owned by root and not writable by other users.

```sh
first_admin --account owner --password-file /root/first-admin.password
# After registering in the authenticator app, save the new number in a separate file and then run:
first_admin --resume --totp-file /root/first-admin.totp
```

The first call, which starts a new registration, stops at `verify`. A person may also continue from the terminal at that point with `first_admin --resume`. Repeating the first call with the same account reuses the registration in progress; the password file is not read again. If registration is already finished, neither call reads the input files. It returns `done` once the temporary file cleanup is complete. If you integrate with a provisioning tool, pass only `totpURI` from the JSON in `pendingFile` to the authenticator app. The caller should delete the password and verification number input files right after use. The setup token, the temporary registration data and the recovery code file are all root-owned `0600`.

In automation, specify `--password-file` and `--totp-file` explicitly at each step. If you omit an option, the terminal is used when input is needed. Passing an empty string as a path is treated as an invalid argument.

On success it exits with code 0 and writes one line of JSON to standard output. Notices and errors go to standard error. Even when `--status` returns `renew`, the query itself succeeded. Judge registration complete only when `next` is `done`, and check separately whether the recovery codes are stored. Invalid arguments or insufficient run privileges exit with 2; other failures exit with 1. If the exit code is 1 or the output was cut off, check the API service and the paths, then query `--status` again from the start.
