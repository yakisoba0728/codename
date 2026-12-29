# Using Codename MCP

> Example conventions: the ` ```json ` block right after an `<!-- mcp:request -->` or `<!-- mcp:response -->` comment is a whole JSON-RPC request or response exchanged in turn within one session. [`test/contract/mcp/docs_test.go`](../../test/contract/mcp/docs_test.go) replays them against a fake management server and compares the structure exactly; no field has a changing value. CI replays the Korean original, [`docs/mcp.md`](../mcp.md); the JSON blocks on this page are identical to it. The only non-English text in them is the `title` and `detail` of the Problem fixture in [Error handling](#error-handling), which is human-readable server text, not something to parse.

The alpha `codename mcp serve` is a local stdio MCP server that an AI client runs. It calls the management API with the same generated client as the CLI. For the commands people use and the connection settings, see [Using the CLI](cli.md#connection-settings).

For a remote connection, see [Private remote MCP](#private-remote-mcp). The following command and tool examples use stdio.

## Running

- Register the stdio server command `codename mcp serve` with the AI client. `--toolsets` takes a comma-separated list of toolsets.
- `--response-budget` sets the budget of untrusted text per response, in bytes. The default is 16,384, and 1 to 65,536 is allowed.
- The management origin is `CODENAME_SERVER` or the `server` of the stored context. If both are present they must be equal.
- The credential is `CODENAME_TOKEN` or the context's keyring credential, and only an AI token issued by a person (starting with `cdn_ai_`) is accepted. With any other credential it does not start and ends with exit 3.
- As with the CLI, specify a private CA with `CODENAME_CA_FILE` (an absolute path) or the context's `caFile`.
- A startup failure is reported as one line on stderr and ends with exit 2 (arguments, origin, context), 3 (credential) or 9 (CA, spec, transport).
- stdout is for JSON-RPC only. Write one request as one line of JSON to stdin and read one response line. If a line exceeds 128 KiB, the session ends. The examples below break lines for readability.

## Starting a session

There is only one supported protocol version, `2026-07-28`. The `params._meta` of every request must contain the protocol version, the client capabilities and the client info; a request that omits them is rejected with a JSON-RPC error. The first request is `server/discover`, and `serverInfo.name` in the response is `codename`.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "server/discover",
  "params": {
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "resultType": "complete",
    "_meta": {"io.modelcontextprotocol/serverInfo": {"name": "codename", "version": "0.1.0"}},
    "ttlMs": 0,
    "cacheScope": "public",
    "supportedVersions": ["2026-07-28"],
    "capabilities": {"logging": {}, "tools": {"listChanged": true}}
  }
}
```

## Toolsets and the alpha read-only gate

Tool names have the form `<resource>_<verb>` and correspond 1:1 to OpenAPI operations. The toolsets are as follows.

| toolset | Scope |
|---|---|
| `read` | All operations of the read risk class (`x-codename-risk: read`). A read tool belongs both to its own domain toolset and to `read` |
| `deploy` | Deploy, roll back, restart, scale, cancel |
| `config` | Settings, secret references, declarations, sources, registries, notifications |
| `routes` | Domains, TLS, tunnels, DNS providers |
| `servers` | Servers, clusters, placements |
| `backups` | Backups, verification, restore |

The default toolsets are `read` + `deploy`. When a session opens, the server checks the authenticated token's toolsets, permissions and risk ceiling against the management API, and registers only the tools that overlap with the toolsets selected locally. A read-only token with the full read permission can see at most 64 tools in the default toolsets. The v0.1 catalog in A.9.1 has 100 tools. The number shown in a given session depends on the permissions delegated to the token and the toolsets selected. The management API checks the target scope and the current policy on every call.

A write tool returns a `ChangePlan` to review. To apply it, separately send the plan ID, the same digest and an idempotency key to `plan_apply`. For tools that take a plan ID, MCP checks the plan's original operation. If the original tool is not enabled in this session, it returns `E-AI-002`. In a session where `read` is in both the local selection and the token's toolsets, a plan that passed the API's read authorization can be queried with `plan_show`. Before accepting an apply request, the management API checks again the permissions of the original operation and the current policy. A sensitive or destructive plan can be applied only after a person approves it with per-action MFA. The approval tool is in the human CLI.

The alpha read-only profile of D-063 is run with `codename mcp serve --toolsets=read`. This profile registers the read tools delegated to the token, with a ceiling of 64 read tools. The example below is the response when `plan_apply` is called by name in this profile.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": {
    "name": "plan_apply",
    "arguments": {
      "planId": "00000000-0000-4000-8000-000000000041",
      "If-Match": "\"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"",
      "Idempotency-Key": "example-apply-key"
    },
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{"jsonrpc": "2.0", "id": 2, "error": {"code": -32602, "message": "E-MCP-001"}}
```

## Calling tools

- `inputSchema` is an object with `additionalProperties: false`. Path and query parameters and `If-Match` and `Idempotency-Key` are top-level arguments under their OpenAPI names, and the request body is received as a single `body`.
- The server-determined `scope`, the human-only headers `Codename-Step-Up` and `Codename-Confirmation`, the human approval basis `approvalRef`, and the `follow` of logs are not tool inputs. Passing these or unknown arguments is rejected with `E-MCP-001`.
- A normal result puts the same JSON as the REST response in `structuredContent` and leaves `content` empty. Before returning, it strips ANSI and control characters from all strings and masks credential strings as `[REDACTED]`.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "plan_show",
    "arguments": {"planId": "00000000-0000-4000-8000-000000000041"},
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "result": {
    "_meta": {"io.modelcontextprotocol/serverInfo": {"name": "codename", "version": "0.1.0"}},
    "content": [],
    "structuredContent": {
      "apiVersion": "codename.example/v1alpha1",
      "kind": "ChangePlan",
      "metadata": {
        "uid": "00000000-0000-4000-8000-000000000041",
        "name": "deploy-web",
        "generation": 1,
        "resourceVersion": "rv-1",
        "createdAt": "2026-12-03T00:00:00Z",
        "updatedAt": "2026-12-03T00:00:00Z",
        "org": "00000000-0000-4000-8000-000000000001",
        "project": "00000000-0000-4000-8000-000000000002",
        "environment": "00000000-0000-4000-8000-000000000003"
      },
      "spec": {"subjectRef": {"kind": "Application", "uid": "00000000-0000-4000-8000-000000000042"}},
      "status": {
        "phase": "Ready",
        "observedGeneration": 1,
        "conditions": [],
        "digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        "diff": [],
        "impact": "rolling",
        "risk": "change",
        "irreversible": false,
        "expiresAt": "2026-12-03T00:15:00Z",
        "baseGeneration": 7,
        "requiredApprovals": []
      }
    },
    "resultType": "complete"
  }
}
```

## Reading logs

`app_logs` only does bounded JSON queries.

- If `limit` is omitted, 100 records are requested, and if both `from` and `cursor` are omitted, the most recent 15 minutes up to `until` (the current time if absent) are requested. `limit` is 1 to 200; a value outside the range is `E-MCP-001`.
- For the next page, add only the returned `cursor` to the original filter. If you omitted `from` the first time, omit it for the next page too. The server keeps the same range based on the time of the first query.
- If more records than `limit` were received, only `limit` records are returned, `cursor` is replaced with the cursor of the last record returned, and `truncated: true` is set.
- The log body is a `{untrusted: true, source, text, truncated}` block. ANSI and control characters are stripped, and credential and canary strings are masked as `[REDACTED]`. `source` keeps the origin recorded in the REST response.
- The untrusted text in one response is at most 16 KiB in total by default, adjustable with `--response-budget`. If it overflows, it is cut at a UTF-8 boundary and `truncated: true` is set on that block and on the page.
- If one or more records have already been returned and not even the first character of the next body fits, the next record is deferred to the next page. A partially shown body is considered read up to that record. If you need the whole truncated line, raise the budget and send the same request again.
- Even when a page is truncated, the gaps (`gaps`) reported by the server are returned with it. The same gap may appear again in the next response, so when merging several pages, compare the gaps' `cursor`. When there is no page cursor, the cursor of the last log returned is used, and if there are only gaps and no logs, the cursor of the last gap is used.

The response below is for the case where the management server sent `\u001b[32mlistening\u001b[0m on :8080` and `token=synthetic-canary ready`.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "method": "tools/call",
  "params": {
    "name": "app_logs",
    "arguments": {
      "orgId": "00000000-0000-4000-8000-000000000001",
      "projectId": "00000000-0000-4000-8000-000000000002",
      "environmentId": "00000000-0000-4000-8000-000000000003",
      "appId": "00000000-0000-4000-8000-000000000042"
    },
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "result": {
    "_meta": {"io.modelcontextprotocol/serverInfo": {"name": "codename", "version": "0.1.0"}},
    "content": [],
    "structuredContent": {
      "items": [
        {
          "kind": "log",
          "cursor": "c1",
          "at": "2026-12-03T00:00:00Z",
          "stream": "runtime",
          "entry": {"untrusted": true, "source": "runtime", "text": "listening on :8080", "truncated": false}
        },
        {
          "kind": "log",
          "cursor": "c2",
          "at": "2026-12-03T00:00:00Z",
          "stream": "runtime",
          "entry": {"untrusted": true, "source": "runtime", "text": "[REDACTED] ready", "truncated": false}
        }
      ],
      "cursor": "c2",
      "truncated": false
    },
    "resultType": "complete"
  }
}
```

`follow` is not an input, so a streaming request is rejected. To keep reading, request the next page with `cursor`.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "method": "tools/call",
  "params": {
    "name": "app_logs",
    "arguments": {
      "orgId": "00000000-0000-4000-8000-000000000001",
      "projectId": "00000000-0000-4000-8000-000000000002",
      "environmentId": "00000000-0000-4000-8000-000000000003",
      "appId": "00000000-0000-4000-8000-000000000042",
      "follow": true
    },
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{"jsonrpc": "2.0", "id": 5, "error": {"code": -32602, "message": "E-MCP-001"}}
```

## Error handling

The meaning of error codes uses the same registry as the CLI ([CLI exit codes](cli.md#exit-codes)).

| Situation | MCP response |
|---|---|
| Normal | The same JSON as REST in `result.structuredContent` |
| Business rejection by the management server (Problem) | `result.isError: true`, with the Problem in `structuredContent`. For `E-AUTH-003`, a pointer to the human CLI's `codename auth reauth` is appended to `content` |
| Argument error, unknown tool, unregistered write tool | JSON-RPC error `-32602`, message `E-MCP-001` |
| Management server connection failure or a 15-second timeout, a malformed response or one over 1 MiB | JSON-RPC error `-32603`, message `E-MCP-002` |

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "method": "tools/call",
  "params": {
    "name": "operation_show",
    "arguments": {"operationId": "00000000-0000-4000-8000-000000000049"},
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "result": {
    "_meta": {"io.modelcontextprotocol/serverInfo": {"name": "codename", "version": "0.1.0"}},
    "content": [],
    "structuredContent": {
      "type": "about:blank",
      "title": "찾을 수 없음",
      "status": 404,
      "detail": "요청한 작업을 찾을 수 없습니다.",
      "instance": "/api/v1/operations/00000000-0000-4000-8000-000000000049",
      "code": "E-RES-001",
      "requestId": "00000000-0000-4000-8000-000000000001",
      "retryable": false
    },
    "isError": true,
    "resultType": "complete"
  }
}
```

If the management server sends a non-Problem response (for example an HTML 502), its content is not passed on.

<!-- mcp:request -->
```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {
    "name": "operation_show",
    "arguments": {"operationId": "00000000-0000-4000-8000-000000000050"},
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
      "io.modelcontextprotocol/clientInfo": {"name": "example-client", "version": "1.0.0"}
    }
  }
}
```

<!-- mcp:response -->
```json
{"jsonrpc": "2.0", "id": 7, "error": {"code": -32603, "message": "E-MCP-002"}}
```

## Private remote MCP

The API role can serve stateless Streamable HTTP at the existing HTTPS management origin. The endpoint is disabled by default. Remote calls can read selected resources and prepare changes. **Remote approval and direct apply are unavailable.** The stdio instructions above keep their own credentials and tool selection.

### Enable the resource server

1. Use an existing private management profile (`local`, `lan` or `tailscale`). Serve TLS on the API or use its supported loopback-only TLS terminator. Preserve the management Host. The API checks the exact Host and any Origin header. IP allowlists use the connection peer, which is loopback behind the terminator. Forwarded headers cannot select an identity or network. No public, webhook or bootstrap endpoint is added.
2. An authorized person creates a dedicated, narrowly scoped AI grant through the existing MFA-protected [token workflow](cli.md). Match `userId` to that local issuer. Use the AI token's `metadata.uid` or the UID in `codename token list` as `grantId`. Keep the token value private. The resource server never needs the value. Each pair of external subject and client maps to one local user, organization and grant. Use a distinct grant per pair.
3. Replace all placeholders in the [sample configuration file](../examples/mcp/remote.json). Supply exactly one HTTPS issuer and one PKIX RSA public key (2,048–8,192 bits). The private signing key stays with the issuer. On Linux set `CODENAME_REMOTE_MCP_FILE` on the API role to an absolute, normalized path to a regular file owned by that role, mode `0400`, at most 64 KiB, without symlinks. Start the API with that environment. Invalid configuration prevents startup. Leave the variable unset to disable both routes.

### Connect a client

- Fetch `GET /.well-known/oauth-protected-resource/mcp` on the same origin for the resource, authorization server and supported scopes. The resource is the exact management origin plus `/mcp`. Request an access token for this resource from the configured issuer. Codename does not provide the authorization server, register clients, accept passwords, discover signing keys or forward credentials to REST.
- The accepted JWT profile uses only `alg=RS256`, `typ=at+jwt` and the pinned `kid` in the header. Require the configured `iss`, a single matching `aud`, `sub`, `client_id`, a unique `jti`, `iat`, `nbf`, `exp` and space-separated `scope`. The maximum lifetime is five minutes. Send a bearer token up to 8,192 bytes without a `cnf` claim. Use `mcp:read` for every call. Request `mcp:plan` only when planning is required.
- Send one JSON-RPC request with an ID per `POST /mcp`, up to 128 KiB. Use `Authorization: Bearer <access-token>`, `Content-Type: application/json`, `Accept: application/json, text/event-stream`, `Mcp-Protocol-Version: 2026-07-28` and a matching `Mcp-Method`. For `tools/call` also supply `Mcp-Name`. Include the protocol and client metadata shown above. Supported methods are `server/discover`, `ping`, `tools/list` and `tools/call`. Responses use JSON. Omit cookies, query parameters and session IDs.

| OAuth scopes | Allowed operation IDs in the file | Corresponding MCP tools |
|---|---|---|
| `mcp:read` | `listOrg`, `getOrg`, `listProject`, `getProject` | `org_list`, `org_show`, `project_list`, `project_show` |
| `mcp:read` | `listEnv`, `getEnv`, `listApp`, `getApp` | `env_list`, `env_show`, `app_list`, `app_status` |
| `mcp:read` | `listRevision`, `getRevision`, `listRelease`, `getRelease`, `getOperation` | `revision_list`, `revision_show`, `release_list`, `release_show`, `operation_show` |
| `mcp:read mcp:plan` | `planAppDeploy`, `planAppRestart`, `planAppScale`, `planReleaseRollback` | `app_deploy`, `app_restart`, `app_scale`, `release_rollback` |
| `mcp:read mcp:plan` | `getChangePlan` | `plan_show` |

Each call intersects the file, OAuth scopes and current AI grant, including organization, project, environment, permissions, toolsets and maximum risk. Business actions use the same REST validation, rate limits, approval rules, AI write switch and audit identity as a local AI grant. The audit actor is the grant UID. Keep the binding history for attribution. Logs, secrets and arbitrary configuration are excluded.

To enable planning, add the required plan operation and optionally `getChangePlan` for readback. Allow the corresponding AI permissions, toolsets and risk. `plan_show` requires an enabled original plan operation. Supply the reviewed generation, revision and placement fields required by the tool schema. Set `Idempotency-Key` to 16–128 letters, digits, hyphens or underscores. Reuse it only for an identical retry. Review the returned `ChangePlan` and digest through the normal authorized approval and apply workflow. A returned plan does not confirm deployment.

### Revoke access

Remove a binding, narrow its operations or add the JWT's `jti` to `revokedTokenIds` by atomically replacing the file with another protected file. The next authenticated request rechecks the file and the live AI credential, including membership, expiry and revocation. An unreadable or invalid replacement denies access. Restart after adding grants, expanding the startup policy or changing the issuer or key. Revoke the local AI grant for a permanent cutoff. External revocations are not polled. Deny the JWT locally to cut access before expiry.

HTTP 401 includes the metadata challenge. A missing planning scope returns HTTP 403. Inspect `isError` and the structured Problem code on a completed tool call. Keep the request ID for investigation and omit credentials from logs.

Protocol references include [MCP Authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http), [RFC 9068](https://www.rfc-editor.org/rfc/rfc9068.html), [RFC 9728](https://www.rfc-editor.org/rfc/rfc9728.html).
