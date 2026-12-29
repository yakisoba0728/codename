# GitHub pull request previews

[한국어 안내](../pr-previews.md) · [Access and sharing](preview-access.md)

Previews are off by default. Start with **Intake only** and check which pull requests are accepted before turning on automatic deployment.

## Prepare the template

1. [Connect a GitHub App](../automation.md) to the repository and select its approved base branch. Set the webhook URL to the public webhook origin followed by the source's `webhookPath`. Grant read access to pull requests and subscribe to `pull_request` events. Branch polling alone does not discover new pull requests.
2. Configure a build pool and output registry. The template needs a GitHub source, a Dockerfile build, one replicated web service with a single HTTP port, and one placement. The app name can contain up to 41 characters. Volumes and build secrets are unsupported.
3. Create a separate Docker placement group and a dedicated variables environment in the same project. Check the hosts in this group before running PR code. Do not use a production environment or a generated `preview-pr-*` environment for preview variables.

## Enable previews

Open **PR previews** on the app details page in the [web console](web-console.md). Select the placement group and variables environment. Set a lifetime of 1–720 hours and a limit of 1–100 active candidates. The default is 72 hours and five candidates. Check the app and group in the plan before applying it.

- **Intake only** records PR numbers and commits verified against GitHub. Forks, closed PRs and changes targeting a different branch cannot deploy. The candidate label indicates admission. Use the deployment operation to check the outcome.
- With **Auto-deploy**, each newly admitted commit gets a protected environment with one replica. The platform verifies the build result. Template runtime variables and build arguments are excluded. Deployment does not open a public domain.
- Limit changes apply to new candidates. To change the group, variables environment, selected keys or deployment mode, first pause intake. Pausing retires every active candidate and requests cleanup. Resuming requires a fresh observation from GitHub.

## Supply dedicated file secrets

Code in a pull request can read any file mounted in its container. Only allow credentials intended for this purpose, even in a trusted repository. No keys are selected by default.

Create ready `runtime` secrets in the variables environment. Select auto-deploy and enter up to 64 names such as `PR_API_KEY, TEST_TOKEN`. Each name accepts up to 64 uppercase ASCII letters, digits and underscores. It cannot start with a digit. Duplicate entries and pairs such as `KEY` and `KEY_FILE` are rejected.

The app reads the file named by `PR_API_KEY_FILE`. The build receives no runtime secrets. The selected versions are pinned for this generation. A missing key shows **Check configuration**. The system never falls back to a project or template value. Correct the keys and purpose in the dedicated environment and check the next retry.

## Understand replacements and cleanup

A new commit, PR closure, base branch change, expiry or pause revokes the previous generation. Pending builds receive a cancellation request. A healthy deployment is retired through a signed stop operation. Capacity remains reserved until cleanup is confirmed. A new generation of the same PR waits for that confirmation.

| Status | Next action |
| --- | --- |
| Check configuration | Check the dedicated keys and their environment and purpose, build inputs and registry. |
| Check builder or runtime capacity | Check the build pool, Docker hosts and pending retirements. |
| Cleanup blocked | Open the linked deployment or cleanup operation. Review the evidence and recovery options before taking further action. Avoid replaying a command with an uncertain outcome. |
| Cleanup completed | Check the completion time. Follow the new generation through its own deployment operation. |

App details show up to 100 active candidates, 100 PRs awaiting cleanup and the five highest-numbered other retired PRs.
