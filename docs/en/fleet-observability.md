# Server status and resource history

Open **Servers and clusters**, choose a server and scroll to **Resource history**. The control plane keeps receiving signed heartbeats while the console is closed. Switch between 15 minutes, 30 minutes and one hour without another request. Refresh the detail page for new data. Expand **Minute-by-minute readings** to check individual readings and gaps, newest first.

## Read a server from the CLI

```sh
codename server list --org-id "$ORG_ID" -o json
codename server show "$SERVER_ID" --org-id "$ORG_ID" --include-metrics-history -o json
```

Use your normal server read permission. The REST request is `GET /api/v1/organizations/{orgId}/servers/{serverId}?includeMetricsHistory=true`. Lists and ordinary detail requests keep their previous response. If an older API rejects the extra parameter, the console retries once without it. Omit the flag on older CLI versions.

## Interpret the chart

Each bar shows the last valid sample received in that minute. Each chart scales to the highest value it displays. Brief spikes between samples may go unseen. A short mark at the baseline means a measured zero. A slash means the value is unknown. **Last value** is the most recent reading within the selected range. Use the separate **Resources** section for current usage.

| Field in `status.metricsHistory` | Meaning |
| --- | --- |
| `windowEnd`, `points[].minute` | UTC minutes based on database receipt time. The window ends just before `windowEnd`. Its final minute is still in progress. The console uses your local time zone. |
| `sample`, `lastObservedAt` | The last valid sample per minute and the latest retained collection time for this agent. That time may predate the chart window. |
| `hadGap` | A reading was missing, or at least 30 seconds elapsed between heartbeats. A good sample from the same minute can still be present. Missing minutes and absent fields stay unknown. |
| `clockAnomaly` | A sample was rejected because its timestamp went backwards within the session, fell outside the accepted interval, or could not be verified. Check the control plane and agent clocks. |
| `sessionChanged`, `previousSession` | A session transition was observed in this minute, or this reading belongs to a previous session. Avoid comparing counters across reconnects. |

All roles and sessions of one server share 60 fixed slots. The next observation for the same minute of another hour replaces its slot. A detail read uses at most those 60 slots. It does not contact the agent. Only data for the selected agent, organization, target, enrollment and trust generation can appear. A disconnected server can still show previous observations while its approval and certificate remain valid. Quarantined identities and decommissioned servers do not expose history.

## Read connection status

| `status.phase` | What to check |
| --- | --- |
| `Pending` | No approved agent in the current trust generation. Check enrollment and revocation. |
| `Unknown` | Wait for a verified heartbeat from the current session. |
| `Ready` | Both the session and observation lease are current. Application readiness, capacity and data-path connectivity need separate checks. |
| `Lost` | Check the last contact time, agent process, gateway connection, lease and certificate. |
| `Degraded` | Inspect the isolation conditions. |
| `Decommissioned` | The server is retired. |

`status.lastSeenAt` tracks contact with the control plane. A fresh heartbeat can carry no measurements. The current reading then disappears and the session keeps its last accepted timestamp as a lower bound. Older readings never replace it. In a normal session the agent sends a heartbeat every 15 seconds. A live connection needs a heartbeat less than 30 seconds old, a valid session and a valid observation lease.

## Understand the measurements

A Linux server agent that negotiates `server-metrics-v1` samples every ten seconds independently of lease renewal. It sends the most recent reading on a signed heartbeat. Cluster connectors do not collect server measurements. The control plane rejects samples at least 30 seconds old or more than five seconds ahead of its clock.

| Field under `status.metrics` or `sample` | Interpretation |
| --- | --- |
| `observedAt` | Collection start time aligned with the signed control plane clock. |
| `cpuMillicores` | Average busy time between two CPU readings. One fully busy logical CPU is 1000m. The first reading, a core-count change, a decreasing counter or an empty interval leaves CPU unknown. |
| `memoryBytes` | Estimated used memory from `MemTotal - MemAvailable` in `/proc/meminfo`, converted to bytes. |
| `diskBytes` | Used blocks of the root filesystem visible to the agent, in bytes. Other mounts are excluded. |
| `networkRxBytes`, `networkTxBytes` | Cumulative received and sent bytes from `/proc/net/dev`, excluding `lo`. Only present on an opted-in detail read when the session also negotiated `server-network-metrics-v1`. |

Container namespaces and mounts can change what the agent sees. Virtual devices can count traffic more than once. Network counters may decrease after restarts or device changes and cannot measure billing usage or instantaneous throughput. The agent sends only the two totals. It omits both if the input is malformed, exceeds 128 KiB or 512 non-loopback devices, or either total exceeds 2⁵³−1. Interface names, addresses and remote identities are never sent.

## Upgrade and retention

Apply migrations through `0186_server_metric_minutes`, then update the signer, gateway, API and console, and finally the agents. Keep the agents on their earlier version until the control plane upgrade is complete. Old agents keep their negotiated capabilities. Existing checkpoints do not backfill history. A test downgrade removes the minute records. Restore older backups with the release that supports their schema.

The separate operator-only Prometheus endpoint is independent of these server readings. See the [Korean operations guide](../fleet-observability.md) for its configuration.
