# Invite and remove a project reader

[한국어](../project-members.md) · [Design decision (Korean)](../design/rulings/project-reader-membership.md) · [Sign in](first-admin.md)

An organization administrator can give an existing account **read access to one project in the organization**.
Readers can see its environments, applications, configuration and status. Keep secrets out of plain settings.
The grant excludes deployments, approvals, logs, secrets, infrastructure, token administration and the member directory.
It cannot promote anyone to administrator.

## Identify the recipient

If the recipient can already sign in, skip account creation. Ask them to share the account ID shown on the invitation
acceptance screen or the `subjectRef` from `codename auth status -o json`. This works before they join an organization.

Only if the account is missing, an installation operator can run the following on the control-plane host in a **private,
unrecorded terminal**. The first administrator must already be enrolled. Use the installed API service identity.

```sh
sudo -u codename-api /usr/local/bin/codename-server member-account \
  --administrator owner --account reader
```

1. The administrator enters their password. The recipient enters a new password twice, registers the displayed key in their own authenticator and enters the six-digit code.
2. The administrator confirms with a fresh authenticator code. Keep each person's credentials private. The terminal displays the enrollment key and ten recovery codes once. The recipient should store the recovery codes securely.
3. On success, standard output contains `userRef`. **No session or organization access is granted.** The recipient signs in through an approved management connection. They do not need shell access to the host.

If the account was created but the recovery codes could not be displayed, have the recipient check sign-in first. Do not repeat enrollment.

## Issue an invitation

In organization settings, verify the recipient UUID and project, confirm read access and enter a fresh authenticator code.
For the CLI, set the organization, project and account UUIDs below. Read `GEN` from the reviewed project's
`metadata.generation`. Use a human session and supply a fresh code at the prompt for each change.

```sh
codename org list -o json
codename project list --org-id "$ORG" -o json
codename project show --org-id "$ORG" --project-id "$PROJECT" -o json
codename member list --org-id "$ORG"
codename member invites --org-id "$ORG"

private_dir=$(mktemp -d) || exit 1
codename member invite --org-id "$ORG" --user-id "$USER_ID" \
  --project-id "$PROJECT" --base-generation "$GEN" \
  --invite-file "$private_dir/invite.code"
```

Read the invitation `id` from the output. Privately send the verified recipient the **organization ID, project ID,
invitation ID and one-time code**. No email is sent. The code expires in ten minutes. The CLI writes it only to a new
private file (`0600`) and refuses to overwrite a file. Keep codes out of command arguments, URLs, screenshots and logs.
If the receipt was closed or the file was lost, cancel the pending invitation before issuing a replacement.
For long lists use `--page-size` and the returned `--page-token`.

## Accept the invitation

Sign in as the recipient and use the console, or save the single line of code in a private regular file (`0600`).
Set `CODE_FILE` to its path. Check the organization and project before proceeding.

```sh
codename member accept --org-id "$ORG" --invitation-id "$INVITE_ID" \
  --project-id "$PROJECT" --invite-file "$CODE_FILE"
```

Acceptance ends every session for this account. Both parties should securely dispose of the code files.
Sign in again to browse the project, its environments and applications in the console or use the CLI.

```sh
codename org list -o json
codename project list --org-id "$ORG"
codename env list --org-id "$ORG" --project-id "$PROJECT"
codename app list --org-id "$ORG" --project-id "$PROJECT" --environment-id "$ENV"
```

## Cancel or revoke

Only `Pending` invitations can be canceled. Check the lists first if delivery is uncertain or if credentials, policy
or the project's generation changed. Expired invitations cannot be used. If the recipient accepted, revoke their grant.

```sh
# Cancel an unused invitation
codename member cancel --org-id "$ORG" --invitation-id "$INVITE_ID"

# Permanently revoke a reader's grant
codename member revoke --org-id "$ORG" --user-id "$USER_ID"
```

**The revoked account cannot be invited back into this organization.** Revocation ends all its sessions and invalidates
tokens it issued in this organization. The account and application data are preserved. Accept, cancel and revoke use
generation `1` for an active record. Administrators cannot remove themselves or other administrators with this command.
