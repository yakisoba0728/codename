# Web console

[한국어 안내](../web-console.md)

The control plane serves the console from the configured management origin. The web bundle is part of `codename-server`. You do not need a separate web service.

## Sign in

Complete [first administrator registration](first-admin.md) on the installation host. For a default single-host installation, open `https://127.0.0.1:7400` there. From another computer, forward port 7400 over SSH and use the same URL. Verify the management CA fingerprint on the host before trusting its certificate. Use the exact host and port configured for management.

Use the account password and an authenticator code. See [OIDC](oidc.md) for optional identity provider sign-in, linking and emergency access. Session expiry or revocation returns you to sign-in and ends open log and operation streams.

## Deploy the first app

1. Choose the organization, then create a project and an environment. Check the environment protection setting.
2. Open **Servers** and add the server to the inventory. [Install the agent](node-install.md) on the target host. Compare the enrollment fingerprint with the value on that host before approving. Wait for the workload server to become ready and add it to a Docker placement group.
3. In the environment, select a registry and a deployment source. An image deployment needs the reviewed digest and [OCI approval](oci-approval.md). A Git deployment also needs a connected source, a build pool and an output registry.
4. Create the application, check placement and readiness, then review the plan. Follow the resulting operation through to completion. The release page shows previous revisions available for rollback.

## Review a change

Check the organization, project, environment and target before submitting a form. The plan shows its digest, expiry, changes and risk. Review the full change list, including any truncated values. Create a new plan if the target has changed or the plan has expired.

An approval decision and applying a plan are separate actions. If the policy requires approval, the approver checks the plan ID and digest before approving or rejecting it. The requester applies the reviewed plan. When challenged, verify the specific action with a fresh TOTP or a registered [passkey](passkeys.md).

## Operate the installation

| Task | Where to start |
| --- | --- |
| Change a deployment | App details show deployment, restart, replica and supported stop or resume actions. Check the release and placement before rollback. |
| Investigate a failure | Open the operation for step and target evidence. For an uncertain outcome, check the held operation before attempting recovery. Use logs to narrow the time range and service. |
| Deploy multiple services | [Render Compose declarations locally](data-workloads.md) and review the imported JSON in the environment. |
| Test a pull request | Configure [PR previews](pr-previews.md) on the GitHub application. Review which commits and file secrets it may use. |
| Grant read access | Follow [project readers](project-members.md) to invite a user to one project and revoke access later. |
| Back up data | Review the control plane policy separately from [node backup schedules](workload-backup-schedule.md). Confirm node jobs and restore drills on the host. |
| Receive alerts | Choose an approved webhook or Discord channel under [notifications](operation-notifications.md). Inspect delivery attempts and retry state. |

Use Ctrl+K or Command+K to search for pages and resource names. Where a command is offered, confirm its scope and run it on the indicated host. Never paste enrollment tokens or recovery material into app configuration.
