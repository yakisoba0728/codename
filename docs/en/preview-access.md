# Open a PR preview and revoke a share link

[한국어](../preview-access.md) · [Edge installation](../edge-install.md) · [Project members](project-members.md) · [Design decision D-070](../design/00-decisions.md#d-070-pr-프리뷰-접근-증표와-에지-집행-d-026-보강)

Preview access is off by default. Once an operator has configured the dedicated zone, signer and edge, project members can open previews for same-repository pull requests. Knowing a hostname alone grants no access.

## Open or share a deployment

1. Sign in with a human account at the configured HTTPS management origin. Administrators select **Access and sharing** on a deployed pull request.
   Project readers open the environment and application in the granted project and select **Preview access** for the PR number.
   Check the generation and commit, then choose **Open preview** to continue in the same tab.
2. Administrators can select **Create share link**, choose a lifetime and authenticate again. Copy the URL when it first appears.
   Anyone who receives it can open the preview repeatedly without signing in. Keep the link out of public issues, logs and analytics.
3. To end access, check the link ID and expiry, select **Revoke** and authenticate again.
   If a response was lost, refresh the list and revoke that link by ID. Retrying an issuance cannot recover its URL.

For the CLI, use a human session at the same management origin. Set the organization, project and preview group UUIDs for the following Bash examples.
Read the pull request number, current generation and full lowercase commit SHA from `status`. Set `NUMBER`, `GENERATION` and `HEAD_SHA` accordingly.
For revocation, set `LINK_ID` to the link UUID from `share` or `status`. Run only the actions you need.

```bash
scope=(--org-id "$ORG" --project-id "$PROJECT" --preview-group-id "$GROUP")
codename preview status "${scope[@]}" -o json

pr=(--number "$NUMBER" --generation "$GENERATION" --head-sha "$HEAD_SHA")
codename preview open "${scope[@]}" "${pr[@]}" --link-file member.url
codename preview share "${scope[@]}" "${pr[@]}" --ttl-seconds 3600 --link-file share.url
codename preview revoke "${scope[@]}" "${pr[@]}" --link-id "$LINK_ID"
```

`--link-file` creates a new private file. Open its complete URL in a trusted browser and remove the file securely when finished.
Use a member URL **once within 60 seconds**. A member session lasts at most 12 hours and ends when either the original login or preview expires.
Share links default to one hour and last up to seven days or the preview expiry, whichever comes first. A new commit, a reopened or closed PR,
withdrawal of access or a trust generation change invalidates previous access.

## Operator prerequisites

- Dedicate a DNS zone to one configured installation, organization, preview group and enrolled edge.
  Keep the management origin, ordinary routes and unrelated content outside this zone.
  For example, PR 17 of `blog` uses `pr-17-blog-preview.pr.example.test`. The first label must fit in 63 characters.
- Provision DNS, a matching HTTPS certificate, a Traefik HTTPS entry point and the file provider separately.
  Preview access does not provision DNS or certificates. Traefik and the verifier must share a loopback network.
  Preserve Host, discard untrusted forwarding headers and set `X-Forwarded-Proto: https` after TLS termination.
  Exclude exchange bodies, cookies, responses and signed state files from logging and diagnostics.
- Use the edge assigned to the preview placement group. The supported profile is a verified PR build with one Docker web service,
  one replica, one HTTP port and no ordinary route. Registries requiring separate pull credentials are unsupported.
  The server's private address and the latest signed workload port must match the provisioned `peers` or `peerRanges`.
- Keep a persistent journal on this single edge. Independent verifiers cannot share the one-use guarantee.
  Arrange read-only delivery of signed state to the edge. The feature does not include a remote file transport.

## Management API and signer

Run each Linux service under its own non-root account. Set `CODENAME_PREVIEW_ACCESS_FILE` separately on each service to the absolute path
of a mode `0400` JSON file owned by that account. Leaving the variable unset disables the feature for that role.
Replace the example IDs, account numbers, enrollment generation, key, paths and DNS zone with deployment values. Use the preview group ID for `groupId`.

The API configuration uses the signer's UID for `peerUid`.

```json
{
  "scope": {
    "installationId": "<installation UUID>",
    "orgId": "<organization UUID>",
    "groupId": "<preview group UUID>",
    "agentId": "<edge agent UUID>",
    "enrollmentGeneration": 1,
    "zone": "pr.example.test"
  },
  "socket": "/run/codename/preview-ipc/signer.sock",
  "peerUid": 32002,
  "publicKey": "<64 lowercase hexadecimal characters>"
}
```

Keep the same `scope`, `socket` and `publicKey` in the signer file. Merge the following fields into it, setting `peerUid` to the API's UID.

```json
{
  "peerUid": 32001,
  "seedFile": "/etc/codename/preview-keys/preview.seed",
  "stateFile": "/var/lib/codename/preview-state/preview-access.v1"
}
```

- Supply a dedicated Ed25519 key distinct from the work signing key. The seed is a regular, single-link file of exactly 32 raw bytes,
  owned by the signer with mode `0400` or `0600`. Give only the public key to the API and edge.
- Use separate directories for the seed, socket and state. The signer owns the socket and state directories.
  For example, set each directory to `2750`, with a dedicated socket group for the API and a separate read group for state delivery.
  The signer creates a `0660` socket and a `0640` state file.
- The management API accepts local TLS or a configured TLS terminator on loopback. Preview credentials grant no management API access.

## Enrolled edge

Add this **`preview` value** to the existing `edge` object in `CODENAME_AGENT_RUNTIME_CONFIG_JSON` on the Docker edge.
Keep its enrolled session settings and journal. Deployments with a separate edge session file continue to use `CODENAME_AGENT_EDGE_SESSION_FILE`.

```json
{
  "groupId": "<preview group UUID>",
  "zone": "pr.example.test",
  "listener": "127.0.0.1:17742",
  "publicKey": "<same public key>",
  "stateFile": "/run/codename-preview/preview-access.v1",
  "publishHttps": true
}
```

Use a dedicated loopback listener separate from Traefik and the management API. The state file must contain the exact bytes of the
signer's atomically replaced `preview-access.v1`. Mount the containing directory read-only or use protected delivery with atomic replacement.
Forbid group writes and all access by other users. The signer normally refreshes every ten seconds. Keep the edge and signer clocks synchronized.
State expires 60 seconds after issuance or receipt, whichever is earlier.

## Verification and recovery

- After verifying the active deployment's signed workload report, the edge publishes a locked exchange page at its exact hostname.
  Opening a bare address shows the lock. Opening the same generation through management removes the URL fragment before exchanging the code.
  The host-only `__Host-codename-preview` cookie is `Secure`, `HttpOnly` and `SameSite=Lax`.
  The application receives no cookies, authorization headers or exchange body. Application cookie login and service workers are unsupported.
- Listing a successful deployment does not guarantee issuance. The signer must verify its current revision, completed work,
  agent session and private uplink. Check the origin, group, edge enrollment, recent report, public key, state delivery, journal permissions and Traefik.
- If an exchange fails, open it again through management. If you lose a share URL, revoke the ID and issue another link.
  Expiry and withdrawal also terminate in-flight requests and both directions of WebSocket and SSE connections.
  Even when disconnected, the edge can use the previous state for at most 60 seconds.
  Restarting the edge drops browser sessions while the journal retains spent codes and the revocation sequence.
- To turn off access, revoke links and disable auto-deployment for the group first. After confirming closure, remove the edge's `preview` field
  and both services' dedicated environment variables. Previous PR hostnames remain reserved to prevent another group from taking them over.
