# Operation notifications

Connect a Discord bot or an HTTPS webhook to receive events such as a failed deployment and its recovery. Use an organization administrator with `notifications:read` to inspect channels and `notifications:write` to plan changes or tests. [Configure your CLI connection](cli.md) first. See the [Korean reference](../operation-notifications.md) for the full event and retry rules.

## Connect Discord in the console

1. Give your bot **View Channel** and **Send Messages** in the destination text channel. Copy its numeric channel ID. See [Discord’s Create Message reference](../research/sources-operation-notifications.md#discord-create-message).
2. Open **Secrets → Add secret**. Select the organization scope and the `notification` purpose. Enter the raw bot token without the `Bot ` prefix or a trailing newline. Review and apply the secret plan.
3. Open **Notifications → Add channel → Discord bot**. Enter a name, the Discord channel ID and the secret version. Select the events you want. Review the channel ID and subscriptions before applying. **Applying an enabled channel starts real deliveries for new events immediately.**
4. Select **Send test**, review its separate plan and apply it to send one message. Open **Delivery history** and match the test event ID with the Discord message. A test never replays the original event.

The bot posts a Korean and English title, event type, timestamp in UTC, operation ID and event ID. Mentions are disabled. Message text excludes logs, application data and credentials. Use a dedicated bot with access only to the intended channels.

Choose **View operation** in the delivery history to inspect the current state and hold reason. The optional `operationRef` identifies the original operation or test. Older events without a verified operation retain their history without a link. Group retries by `eventId`.

## Connect Discord from the CLI

Use an organization context without project or environment defaults. Set `ORG_ID` to the organization UUID and `DISCORD_CHANNEL_ID` to the destination channel's decimal ID. Keep the bot token out of arguments, environment variables, URLs and channel JSON.

Skip this first plan if a suitable organization secret already exists. The example reads only the raw bot token from an owner-only file through stdin.

```sh
codename secret set DISCORD_BOT_TOKEN --org-id "$ORG_ID" \
  --purpose notification --base-generation 0 --from-stdin --dry-run -o json \
  < ./discord-bot-token
```

For each plan, inspect its `metadata.uid`, subject, changes, expiry and full `status.digest`. Use that plan’s ID and reviewed digest in the following commands. Complete any required approval and MFA prompts. If approval is required, the original requester supplies the approved request ID with `--approval-ref` when applying.

```sh
codename plan show "$PLAN_ID" -o json
codename plan apply "$PLAN_ID" --plan-digest "$DIGEST"
```

Set `VERSION_ID` to the secret's `status.versionRef`. For a newly applied value this is the value plan's UUID. The SecretRef’s own UID and integer version are different. Use `codename secret list --org-id "$ORG_ID" -o json` to inspect available references.

```sh
codename notification set --org-id "$ORG_ID" --name chat-alerts \
  --discord-channel-id "$DISCORD_CHANNEL_ID" --credential-id "$VERSION_ID" \
  --event-type example.codename.deployment.failed \
  --event-type example.codename.deployment.recovered --dry-run -o json
```

Review `discordChannelId` and the event list. Apply this new plan separately. Channel reads omit the receiver and credential, so retain the channel ID and secret version ID for edits. The list returns the Codename channel UUID as `uid`. Use that value as `CHANNEL_ID`, and use the enabled channel's current `generation` as `GENERATION`.

```sh
codename notification list --org-id "$ORG_ID" -o json
codename notification show "$CHANNEL_ID" --org-id "$ORG_ID" -o json
codename notification test "$CHANNEL_ID" --org-id "$ORG_ID" \
  --base-generation "$GENERATION" --dry-run -o json
```

The dry run creates a plan without sending a message. Review and apply the **test plan** with its own ID and digest to authorize one delivery. Check the outcome with `codename notification show "$CHANNEL_ID" --org-id "$ORG_ID"`. If the channel has changed, refresh the generation and review a new plan.

For edits or token rotation, repeat `notification set` with the same name, the latest `--base-generation`, the destination, the desired version and all subscriptions. Include `--enabled=false` to stop future deliveries. Disabled channels cannot send tests.

## Supported destinations and events

- Discord uses the [Bot authorization header](../research/sources-operation-notifications.md#discord-bot-authentication) only in the worker. REST clients use the exact `endpoint` value `https://discord.com/api/v10/channels/<numeric-id>/messages` with an organization notification secret version UUID in `credentialRef`. Discord incoming webhook URLs with embedded tokens are rejected.
- For a generic HTTPS receiver, use `--endpoint-file ./receiver.url` in place of `--discord-channel-id`. The private file must contain only the HTTPS endpoint without user info, query or fragment. A generic receiver accepts structured CloudEvents and an optional Bearer credential. Deduplicate by `source` and `id`.
- Subscribe to `example.codename.<family>.<phase>` with one `--event-type` per event. Families are `operation`, `deployment`, `backup` and `route`. All support `queued`, `held`, `succeeded`, `failed` and `cancelled`. Only deployment, backup and route support `recovered`. If subscriptions overlap, recovery takes priority, followed by the specific family and then the generic operation.
- To receive a notice when a deployment needs attention, add `--event-type example.codename.deployment.held`. A reason update does not emit a notice. Retries retain the event ID, and a second hold after a resume gets a new ID. A delayed notification may arrive after completion. Use `data.operationRef` to check the current state and reason. The payload omits the reason and error details.

## Diagnose a delivery

Open **Delivery history** or run `notification show` to inspect the last ten attempts. The CLI table explains the latest recognized failure. JSON retains the stable codes and any `nextRetryAt` time.

| Code | What to check |
| --- | --- |
| `credential`, `http-401` | Verify the organization, notification purpose and pinned bot token version. |
| `http-403`, `http-404` | Verify the bot's channel permissions, server membership and numeric channel ID. |
| `http-429` | Check the next retry time. [Discord rate limits](../research/sources-operation-notifications.md#discord-rate-limits) can extend the usual 10-second and 60-second retry delays. |
| `network`, `timeout`, `lease-expired`, `result-unknown` | Search the receiver for the event ID before sending another test. A Discord success response without a matching channel and a valid message ID has an uncertain outcome. |
| `destination`, `invalid-request`, `http-5xx` | Check the outbound HTTPS policy, receiver settings and service health. Redirects are never followed. |

Tests have no automatic retry. A test can remain `pending` after a lost response. Subscribed events allow at most three attempts. Each retry keeps the event ID and the same destination-bound Discord nonce. Discord’s duplicate check covers only recent messages, so a delayed replay can still produce a duplicate.
