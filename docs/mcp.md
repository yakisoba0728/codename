# Codename MCP 사용법

> 예제 규칙: `<!-- mcp:request -->`와 `<!-- mcp:response -->` 주석 바로 뒤의 ` ```json ` 블록은 한 세션에서 차례로 주고받는 JSON-RPC 요청과 응답 전체다. [`test/contract/mcp/docs_test.go`](../test/contract/mcp/docs_test.go)가 가짜 관리 서버로 재생해 구조를 그대로 비교하며, 값이 바뀌는 필드는 없다.

알파의 `codename mcp serve`는 AI 클라이언트가 실행하는 로컬 stdio MCP 서버다. 관리 API를 CLI와 같은 생성 클라이언트로 호출한다.
사람이 쓰는 명령과 연결 설정은 [CLI 사용법](cli.md#연결-설정)을 본다.

원격 연결은 [비공개 원격 MCP](#비공개-원격-mcp)를 본다. 아래 실행과 도구 예제는 stdio 기준이다.

## 실행

- AI 클라이언트에 stdio 서버 명령 `codename mcp serve`를 등록한다. `--toolsets`에 쉼표로 구분한 도구 묶음(`read`, `deploy`, `config`, `routes`, `servers`, `backups`)을 지정할 수 있다. 기본값은 `read,deploy`다. `codename mcp serve --help`가 플래그, 기본값, 환경 변수를 `--lang`에 맞춰 보여 준다.
- `--response-budget`은 응답 한 건의 비신뢰 텍스트 예산을 바이트 단위로 정한다. 기본값은 16,384이며 1~65,536을 허용한다.
- 관리 출처는 `CODENAME_SERVER` 또는 저장 컨텍스트의 `server`다. 둘 다 있으면 같아야 한다. 전역 `--server` 플래그는 `mcp serve`가 받지 않는다(`codename --server … mcp serve`는 `E-CLI-001`로 거부한다). 신뢰 경계를 환경 변수와 저장 컨텍스트로 한정하기 위해서다.
- 자격은 `CODENAME_TOKEN` 또는 컨텍스트의 키링 자격이며, 사람이 발급한 AI 토큰(`cdn_ai_`로 시작)만 받는다. 다른 자격이면 시작하지 않고 종료 3으로 끝난다.
- 사설 CA는 CLI와 같이 `CODENAME_CA_FILE`(절대 경로) 또는 컨텍스트의 `caFile`로 지정한다.
- 시작 실패는 stderr에 한 줄로 알리고 종료 2(인수·출처·컨텍스트), 3(자격), 9(CA·명세·전송)로 끝난다. 출처나 자격 오류는 해결 방법을 함께 알린다. 예를 들어 자격이 없으면 `CODENAME_TOKEN`에 사람이 발급한 AI 토큰을 지정하거나 `codename context credential set`으로 저장하라고 안내한다.
- stdout은 JSON-RPC 전용이다. 요청 하나를 한 줄 JSON으로 stdin에 쓰고 응답 한 줄을 읽는다. 한 줄이 128 KiB를 넘으면 세션을 끝낸다. 아래 예제는 읽기 쉽게 줄을 나눴다.

## 세션 시작

지원하는 프로토콜 버전은 `2026-07-28` 하나다. 모든 요청의 `params._meta`에 프로토콜 버전, 클라이언트 능력, 클라이언트 정보를 넣어야 하며 빠지면 JSON-RPC 오류로 거부한다.
첫 요청은 `server/discover`이고 응답의 `serverInfo.name`은 `codename`이다.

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

## 도구 묶음과 알파 읽기 전용 게이트

도구 이름은 `<리소스>_<동사>` 형식이며 OpenAPI 작업과 1:1로 대응한다. 도구 묶음(toolset)은 다음과 같다.

| toolset | 범위 |
|---|---|
| `read` | 조회 등급(`x-codename-risk: read`) 작업 전체. 조회 도구는 자기 도메인 묶음과 `read`에 함께 속한다 |
| `deploy` | 배포·롤백·재시작·스케일·취소 |
| `config` | 설정·시크릿 참조·선언·소스·레지스트리·알림 |
| `routes` | 도메인·TLS·터널·DNS 공급자 |
| `servers` | 서버·클러스터·배치 |
| `backups` | 백업·검증·복원 |

기본 묶음은 `read` + `deploy`다. 서버는 세션을 열 때 관리 API에서 인증한 토큰의 도구 묶음·권한·위험 상한을 확인하고, 로컬에서 선택한 묶음과 겹치는 도구만 등록한다. 읽기 권한 전체가 있는 읽기 전용 토큰은 기본 묶음에서 최대 64개를 볼 수 있다. A.9.1의 v0.1 카탈로그는 100개다. 개별 세션에 표시되는 수는 토큰에 위임한 권한과 선택한 묶음에 따라 달라진다. 관리 API는 호출마다 대상 범위와 현재 정책을 검사한다.

쓰기 도구는 검토할 `ChangePlan`을 돌려준다. 적용하려면 별도로 `plan_apply`에 계획 ID, 동일한 digest, 멱등 키를 보낸다. MCP는 계획 ID를 받는 도구에서 계획의 원래 작업을 확인한다. 원래 도구가 이 세션에 활성화되지 않았으면 `E-AI-002`를 반환한다. `read`가 로컬 선택과 토큰 묶음 양쪽에 있는 세션에서는 API의 읽기 인가를 통과한 계획을 `plan_show`로 조회할 수 있다. 관리 API는 적용 요청을 수락하기 전에 원래 작업의 권한과 현재 정책을 다시 검사한다. 민감·파괴적 계획은 사람이 동작별 MFA로 승인해야 적용할 수 있다. 승인 도구는 사람용 CLI에 있다.

도구 설명은 OpenAPI `summary`에 위험 등급과 계획 여부를 알리는 고정 영어 문장을 붙인 정적 텍스트다. 읽기 도구는 `Read-only.`, 쓰기 도구는 `Creates a ChangePlan only (risk: …); nothing changes until plan_apply is called …`, `sensitive`·`destructive` 도구는 사람의 동작별 MFA 승인이 필요하다는 문장을 더한다. `plan_apply`는 검토한 계획을 적용하며 digest가 다르면 실패한다고 밝힌다. 도구 주석은 `readOnlyHint`가 `read` 등급, `destructiveHint`가 `destructive` 등급과 `plan_apply`, `idempotentHint`가 읽기 도구에 해당하고 `openWorldHint`는 항상 거짓이다. 주석은 클라이언트 UI를 위한 힌트일 뿐이다. 승인과 권한은 관리 API가 계속 강제하며 힌트가 위험 등급을 낮추지 못한다.

D-063의 알파 읽기 전용 프로필은 `codename mcp serve --toolsets=read`로 실행한다. 이 프로필은 토큰에 위임된 읽기 도구를 등록하며 상한은 읽기 도구 64개다. 아래 예제는 이 프로필에서 `plan_apply`를 이름으로 호출했을 때의 응답이다.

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

## 도구 호출

- `inputSchema`는 `additionalProperties: false`인 객체다. 경로·쿼리 매개변수와 `If-Match`·`Idempotency-Key`는 OpenAPI 이름 그대로 최상위 인자이고, 요청 본문은 `body` 하나로 받는다.
- 서버가 정하는 `scope`, 사람 전용 헤더 `Codename-Step-Up`·`Codename-Confirmation`, 사람 승인 근거 `approvalRef`, 로그의 `follow`는 도구 입력이 아니다. 이런 인자나 모르는 인자를 넣으면 `E-MCP-001`로 거부한다.
- 정상 결과는 REST 응답과 같은 JSON을 `structuredContent`에 담고 `content`는 비운다. 돌려주기 전에 모든 문자열에서 ANSI·제어 문자를 지우고 자격 문자열을 `[REDACTED]`로 가린다.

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

## 로그 읽기

`app_logs`는 상한이 있는 JSON 조회만 한다.

- `limit`을 생략하면 100개를 요청하고, `from`·`cursor`를 모두 생략하면 `until`(없으면 현재)까지의 최근 15분을 요청한다. `limit`은 1~200이며 범위를 벗어나면 `E-MCP-001`이다.
- 다음 페이지는 원래 필터에 반환된 `cursor`만 추가해 요청한다. 처음에 `from`을 생략했다면 다음 페이지도 생략한다. 서버가 첫 조회 시각을 기준으로 같은 범위를 유지한다.
- 받은 레코드가 `limit`보다 많으면 `limit`개만 돌려주고, `cursor`를 마지막으로 돌려준 레코드의 커서로 바꾸고 `truncated: true`로 표시한다.
- 로그 본문은 `{untrusted: true, source, text, truncated}` 블록이다. ANSI·제어 문자를 지우고 자격·카나리 문자열을 `[REDACTED]`로 가린다. `source`는 REST 응답에 기록된 출처를 유지한다.
- 한 응답의 비신뢰 텍스트는 합해서 기본 16 KiB까지이며 `--response-budget`으로 조절한다. 넘치면 UTF-8 경계에서 자르고 그 블록과 페이지에 `truncated: true`를 표시한다.
- 이미 한 건 이상 반환했고 다음 본문의 첫 글자조차 담을 수 없다면 다음 레코드는 다음 페이지로 넘긴다. 일부만 표시된 본문은 해당 레코드까지 읽은 것으로 간주한다. 잘린 줄 전체가 필요하면 예산을 늘려 같은 요청을 다시 보낸다.
- 페이지가 잘려도 서버가 알려 준 누락 구간(`gaps`)을 함께 돌려준다. 같은 구간이 다음 응답에 다시 나올 수 있으므로 여러 페이지를 합칠 때는 구간의 `cursor`를 비교한다. 페이지 커서가 없을 때는 반환한 마지막 로그의 커서를 사용하며, 로그 없이 누락 구간만 있으면 마지막 구간의 커서를 사용한다.

아래 응답은 관리 서버가 `\u001b[32mlistening\u001b[0m on :8080`과 `token=synthetic-canary ready`를 보낸 경우다.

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

`follow`는 입력이 아니므로 스트리밍 요청은 거부한다. 계속 읽으려면 `cursor`로 다음 페이지를 요청한다.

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

## 오류 대응

오류 코드의 뜻은 CLI와 같은 레지스트리를 쓴다([CLI 종료 코드](cli.md#종료-코드)).

| 상황 | MCP 응답 |
|---|---|
| 정상 | `result.structuredContent`에 REST와 같은 JSON |
| 관리 서버의 업무 거부(Problem) | `result.isError: true`, `structuredContent`에 Problem. `E-AUTH-003`이면 사람용 CLI의 `codename auth reauth` 안내를 `content`에 덧붙인다 |
| 인자 오류, 모르는 도구, 등록하지 않은 쓰기 도구 | JSON-RPC 오류 `-32602`, 메시지 `E-MCP-001` |
| 관리 서버 연결 실패·15초 초과, 형식이 맞지 않거나 1 MiB를 넘는 응답 | JSON-RPC 오류 `-32603`, 메시지 `E-MCP-002` |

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

관리 서버가 Problem이 아닌 응답(예: HTML 502)을 보내면 내용을 전달하지 않는다.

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

## 비공개 원격 MCP

기존 HTTPS 관리 출처에서 API 역할이 상태를 저장하지 않는 Streamable HTTP를 제공한다. 기본값은 꺼짐이다. 원격에서는 지정한 리소스를 조회하고 변경 계획을 작성할 수 있다. **원격 승인과 직접 적용은 지원하지 않는다.** 위의 stdio 실행 방법과 자격 증명, 도구 선택 방식은 그대로 유지된다.

### 리소스 서버 켜기

1. 기존 비공개 관리 프로필(`local`, `lan`, `tailscale`)을 사용한다. API가 직접 TLS를 처리하거나 지원하는 루프백 전용 TLS 종단을 사용한다. 종단에서는 관리 Host를 보존한다. API는 설정한 Host와 요청에 포함된 Origin을 확인한다. IP 허용 목록은 실제 연결 상대를 기준으로 검사한다. 종단 뒤에서는 루프백 주소가 적용된다. 전달 헤더는 주소나 신원 판단에 쓰지 않는다. 공개 리스너, 웹훅, 부트스트랩 소켓에는 원격 MCP를 노출하지 않는다.
2. 권한이 있는 사람이 기존 [토큰 발급 절차](cli.md)에서 MFA를 거쳐 필요한 권한만 갖는 전용 AI 토큰을 발급한다. `userId`에는 이 토큰을 발급한 로컬 사용자를 지정한다. `grantId`에는 AI 토큰의 `metadata.uid` 또는 `codename token list`의 UID를 넣는다. 토큰 원문은 비공개로 보관한다. 리소스 서버는 원문을 요구하지 않는다. 외부 주체와 클라이언트의 조합 하나에 로컬 사용자, 조직, AI 토큰을 하나씩 연결한다. 각 조합에 별도의 AI 토큰을 사용한다.
3. [설정 파일 예제](examples/mcp/remote.json)의 자리표시자를 실제 값으로 바꾼다. HTTPS 발급자 하나와 PKIX 형식의 RSA 공개 키 하나(2,048~8,192비트)를 지정한다. 서명용 개인 키는 발급자가 보관한다. Linux에서 API 역할이 소유하는 64 KiB 이하의 일반 파일을 권한 `0400`으로 준비한다. 심볼릭 링크를 사용하지 않는다. 정규화한 절대 경로를 API 역할의 `CODENAME_REMOTE_MCP_FILE` 환경 변수에 지정하고 API를 시작한다. 설정이 잘못되면 시작에 실패한다. 환경 변수를 지정하지 않으면 두 경로가 모두 꺼진다.

### 클라이언트 연결

- 같은 출처의 `GET /.well-known/oauth-protected-resource/mcp`에서 리소스, 인가 서버, 지원 범위를 확인한다. 리소스는 관리 출처 뒤에 `/mcp`를 붙인 정확한 URL이다. 설정된 발급자에게 해당 리소스용 액세스 토큰을 요청한다. Codename은 이 경로에서 인가 서버 운영, 클라이언트 등록, 비밀번호 처리, 서명 키 자동 탐색, REST로의 자격 증명 전달을 하지 않는다.
- JWT 헤더에는 `alg=RS256`, `typ=at+jwt`, 고정한 `kid`만 넣는다. 설정한 `iss`, 리소스 하나만 지정한 `aud`, `sub`, `client_id`, 고유한 `jti`, `iat`, `nbf`, `exp`, 공백으로 구분한 `scope`가 필요하다. 최대 수명은 5분이다. `cnf`가 없는 8,192바이트 이하의 Bearer 토큰을 사용한다. 모든 요청에 `mcp:read`가 필요하다. 계획 기능이 필요할 때만 `mcp:plan`을 추가한다.
- `POST /mcp` 한 번에 ID가 있는 128 KiB 이하의 JSON-RPC 요청 한 건을 보낸다. `Authorization: Bearer <access-token>`, `Content-Type: application/json`, `Accept: application/json, text/event-stream`, `Mcp-Protocol-Version: 2026-07-28` 및 메서드와 일치하는 `Mcp-Method`를 지정한다. `tools/call`에는 `Mcp-Name`도 지정한다. 위 예제의 프로토콜과 클라이언트 메타데이터를 포함한다. 지원하는 메서드는 `server/discover`, `ping`, `tools/list`, `tools/call`이다. 응답은 JSON이다. 쿠키, 쿼리 매개변수, 세션 ID는 보내지 않는다.

| OAuth 범위 | 파일에 허용할 작업 ID | 대응하는 MCP 도구 |
|---|---|---|
| `mcp:read` | `listOrg`, `getOrg`, `listProject`, `getProject` | `org_list`, `org_show`, `project_list`, `project_show` |
| `mcp:read` | `listEnv`, `getEnv`, `listApp`, `getApp` | `env_list`, `env_show`, `app_list`, `app_status` |
| `mcp:read` | `listRevision`, `getRevision`, `listRelease`, `getRelease`, `getOperation` | `revision_list`, `revision_show`, `release_list`, `release_show`, `operation_show` |
| `mcp:read mcp:plan` | `planAppDeploy`, `planAppRestart`, `planAppScale`, `planReleaseRollback` | `app_deploy`, `app_restart`, `app_scale`, `release_rollback` |
| `mcp:read mcp:plan` | `getChangePlan` | `plan_show` |

요청마다 설정 파일, OAuth 범위, 현재 AI 토큰에서 모두 허용한 작업만 제공한다. 조직·프로젝트·환경 범위, 권한, 도구 묶음, 최대 위험도를 확인한다. 실제 작업에는 기존 REST 검증, 호출 한도, 승인 규칙, AI 쓰기 중지 정책, 감사 주체를 그대로 적용한다. 감사 주체는 AI 토큰의 UID다. 누가 사용했는지 확인할 수 있도록 연결 이력을 관리한다. 로그, 비밀, 임의 설정 변경은 제외된다.

계획을 사용하려면 필요한 계획 작업을 추가하고 조회가 필요하면 `getChangePlan`을 함께 넣는다. AI 권한과 도구 묶음, 위험도도 해당 작업을 허용해야 한다. `plan_show`는 원래 계획 작업을 사용할 수 있어야 한다. 도구 스키마가 요구하는 세대, 리비전, 배치를 확인해 입력한다. `Idempotency-Key`는 영문자, 숫자, 하이픈, 밑줄로 구성한 16~128자 문자열이다. 같은 입력을 재시도할 때만 재사용한다. 반환된 `ChangePlan`과 다이제스트를 기존 승인·적용 절차에서 검토한다. 계획이 생성돼도 배포가 실행되지는 않는다.

### 접근 철회

연결을 삭제하거나 허용 작업을 줄이거나 해당 JWT의 `jti`를 `revokedTokenIds`에 추가한 뒤 같은 보호 요건을 갖춘 파일로 원자적으로 교체한다. 다음 인증 요청에서 파일과 AI 토큰의 멤버십, 만료, 철회 상태를 다시 확인한다. 교체한 파일을 읽지 못하거나 형식이 잘못되면 접근을 거부한다. 시작 시 허용한 범위를 넓히거나 새 연결을 추가하거나 발급자 또는 키를 교체할 때는 API를 재시작한다. 영구적으로 차단하려면 로컬 AI 토큰을 철회한다. 외부 발급자의 철회 목록은 조회하지 않는다. 만료 전에 차단하려면 해당 JWT를 로컬에서도 철회한다.

HTTP 401에는 메타데이터 위치가 담긴 인증 요청이 포함된다. 계획 범위가 없으면 HTTP 403이 반환된다. 완료된 도구 호출은 `isError`와 구조화된 Problem 코드를 확인한다. 문제를 조사할 때는 요청 ID를 기록하고 자격 증명은 로그에 남기지 않는다.

관련 규격은 [MCP Authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http), [RFC 9068](https://www.rfc-editor.org/rfc/rfc9068.html), [RFC 9728](https://www.rfc-editor.org/rfc/rfc9728.html)을 참고한다.
