# 공인 IP 없이 쓰기: 사설 접속과 터널 선택

공유기 포트를 열 수 없거나 공인 IP가 없는 홈랩·사무실 환경에서도 Codename을 쓸 수 있습니다. 이 문서는 어떤 구성을 고를지 정하는 출발점입니다. 구성은 서로 독립된 세 가지를 따로 정하면 됩니다.

| 정할 것 | 질문 | 선택지 | 자세한 안내 |
| --- | --- | --- | --- |
| 관리 접속 | 관리 화면·API·MCP에 누가 어디서 들어오는가 | `local` · `lan` · `tailscale` | 아래 [관리 접속 프로필](#관리-접속-프로필) |
| 서버 간 연결 | 노드가 컨트롤 플레인(CP)에 어떻게 닿는가 | 사설 IP(BYO) · Tailscale 가입 | [Tailscale](tailscale.md) |
| 앱 공개 | 인터넷 사용자가 앱에 어떻게 닿는가 | `edge`(공인 IP) · `tunnel`(Cloudflare Tunnel) | [Cloudflare Tunnel](cloudflare-tunnel.md) |

> **등급과 한계를 먼저 읽으십시오.** 이 문서가 다루는 기능은 모두 알파이며 Docker 런타임의 `preview` 등급입니다. 실제 Cloudflare·Tailscale 계정을 대상으로 한 시험은 아직 끝나지 않았습니다. 현재까지 통과한 것은 합성 응답을 쓴 계약 시험입니다(`docs/design/00-decisions.md` 요약표 #19). 공급자 쪽 동작은 사양과 다를 수 있으므로 운영 앱보다 시험 존·시험 tailnet에서 먼저 확인하십시오. Kubernetes(K)와 Swarm(S)의 터널 경로, `cloudflare-access` 프로필, `external` 노출 경로는 이 버전에서 쓸 수 없습니다.

## 관리 접속 프로필

관리 화면·API·원격 MCP를 어디에 열지는 설치할 때 `--access`로 정합니다. 기본값은 비공개입니다. 공인 IP가 없다고 해서 관리 화면을 인터넷에 열 필요는 없습니다.

| 프로필 | 열리는 곳 | 공인 포트 | 이럴 때 고릅니다 |
| --- | --- | --- | --- |
| `local`(기본) | 호스트의 localhost만 | 0개 | 한 호스트에서 평가하거나, SSH 포워딩으로 관리하는 경우 |
| `lan` | 사설 IP(VPC·LAN·이미 쓰는 VPN) | 0개 | 같은 사설망 안에서만 관리하는 경우 |
| `tailscale` | tailnet에서만 `https://<호스트>.<tailnet>.ts.net` | 0개 | 공인 IP가 없고 밖에서도 관리해야 하는 경우. 공인 IP가 없는 설치에 권하는 값입니다 |
| `public` | 공개 도메인 + ACME | 80·443 | 설계상 존재하지만 이 버전의 `codename-server init`은 받지 않습니다 |
| `cloudflare-access` | Cloudflare Access 뒤 | — | 설계상 v0.5 이후입니다. 이 버전에는 없습니다 |

설치된 프로필은 어디서든 `codename status`로 확인할 수 있습니다. 출력의 `accessProfile`, `listenAddresses`, `listenPorts`, `publicExposure`를 보십시오. `publicExposure`가 `true`면 CLI가 경고를 씁니다. 자세한 출력은 [CLI 사용법](cli.md#관리-접속-확인)에 있습니다.

게이트웨이(노드가 접속하는 7443·7444 포트)는 이와 별개입니다. 노드 인증서를 쓰는 mTLS 전용이며 관리 API가 없습니다. 노드가 닿을 수 있는 사설 주소(`--gateway-ip`)나 tailnet 주소에만 열고, Cloudflare 같은 TLS 종단 프록시는 게이트웨이 앞에 두지 마십시오.

설치 도구별로 지원하는 범위가 다릅니다.

- `codename-server install control-plane`은 관리 API를 `https://127.0.0.1:7400`으로 고정합니다. 이 경로가 만드는 설치는 `local` 프로필이며 Tailscale 가입이나 공개 접속은 하지 않습니다([컨트롤 플레인 설치](control-plane-install.md#지원-범위와-한계)).
- `lan`과 `tailscale` 프로필은 `codename-server init --access lan|tailscale`로 설치 행을 직접 만드는 경로에서 고릅니다. `tailscale` 프로필의 순서는 [Tailscale](tailscale.md#cp-관리-화면을-tailnet-으로-열기)에 있습니다.
- 관리 출처(호스트 이름)는 설치할 때 정합니다. 설치한 뒤 바꾸는 절차는 아직 제공하지 않습니다(설계상 v0.3).

## 어떤 조합을 고를까

| 상황 | 관리 접속 | 서버 연결 | 앱 공개 |
| --- | --- | --- | --- |
| 한 호스트에서 먼저 써 본다 | `local` | 같은 호스트 | 없음(localhost) 또는 `tunnel` |
| 집·사무실 서버 한두 대, 공인 IP 없음 | `tailscale` 또는 `local`+SSH | 사설 IP 또는 Tailscale | `tunnel` + 관리 DNS |
| 클라우드 VPC 안의 여러 서버 | `lan` | 사설 IP(BYO) | `edge`(공인 IP가 있는 에지) 또는 `tunnel` |
| 공인 IP가 있고 도메인을 직접 운영한다 | `local`/`lan`/`tailscale` | 사설 IP | `edge`(Let's Encrypt) |

앱 공개 경로는 앱(라우트)마다 고릅니다. 한 설치에서 `edge`와 `tunnel`을 섞어도 됩니다. 단, 터널은 Docker 배치 그룹당 하나입니다.

## 각 구성이 노출하는 것

| 구성 | 인터넷에 열리는 것 | 인터넷이 아닌 곳에 열리는 것 | 트래픽을 보는 쪽 |
| --- | --- | --- | --- |
| `local` | 없음 | 호스트 localhost | 없음 |
| `lan` | 없음 | 사설망의 관리 주소 | 같은 사설망 사용자 |
| `tailscale`(관리) | 없음 | tailnet의 관리 주소 | Tailscale 조정 서버는 연결 정보를 알지만 WireGuard 암호화 내용은 보지 못합니다. 노드의 Serve 인증서 이름은 공개 CT 로그에 남습니다 |
| `tunnel`(앱) | Cloudflare 에지의 앱 호스트 이름 | 앱 서버에서 Cloudflare로 나가는 연결 | **Cloudflare가 평문 HTTP를 봅니다.** TLS가 Cloudflare 경계에서 끝납니다 |
| `edge`(앱) | 에지 서버의 80·443 | — | 종단 간 Codename 에지(Traefik)에서만 끝납니다 |

`tunnel`을 고르면 포트를 열지 않는 대신 응답 본문을 Cloudflare에 맡기게 됩니다. 응답에 개인정보나 비밀이 오가는 앱은 이 점을 먼저 판단하십시오. 같은 이유로 관리 화면을 앱 `tunnel` 경로로 공개하지 마십시오. 관리 화면에는 시크릿 값을 입력하는 화면이 있고, 앱 호스트 이름이 관리 주소와 같으면 라우트가 `E-ROUTE-001`로 거부됩니다.

### TLS가 끝나는 곳

| 노출 경로 | 브라우저 TLS 종단 | 인증서 | 에지의 ACME |
| --- | --- | --- | --- |
| `edge` | Codename 에지(Traefik) | Let's Encrypt(HTTP-01) | 요청함 |
| `edge` + Cloudflare 프록시 | Cloudflare, 에지까지 다시 암호화 | Cloudflare 경계 + 에지 인증서 | 요청함. Cloudflare SSL 모드를 Full(strict)로 두어야 합니다 |
| `tunnel`(Cloudflare) | Cloudflare 경계 | Cloudflare Universal SSL | 요청하지 않음 |
| Tailscale Serve(CP 관리) | 해당 노드 | `*.ts.net` 인증서(Let's Encrypt) | 요청하지 않음 |

Cloudflare Universal SSL은 최상위(apex)와 한 단계 하위 도메인(`app.example.com`)만 덮습니다. `tunnel`에서 두 단계 이상(`a.b.example.com`)은 유료 인증서가 있어야 하며, 그렇지 않으면 라우트 계획이 거부됩니다.

## 보안상 알아 둘 점

- **관리 화면의 기본값은 비공개입니다.** `public`은 관리자 전원의 MFA와 로그인 속도 제한이 확인될 때만 열리도록 설계돼 있고, 열리면 `codename status`가 경고를 냅니다.
- **공급자 자격증명은 시크릿입니다.** Cloudflare API 토큰과 Tailscale OAuth 클라이언트 비밀은 쓰기 전용으로 저장되고 응답·CLI 출력·로그에 나오지 않습니다. 공급자 API는 CP의 worker만 부르며 노드에는 터널 커넥터 토큰 하나만 전달됩니다. 노드나 지원 번들에서 공급자 자격이 나오지 않는 것이 설계 목표입니다.
- **Cloudflare 토큰은 최소 권한으로 만드십시오.** 연결할 때 범위를 검사하지만 과다 권한은 경고만 하는 경우가 있습니다. 앱 전용 존과 가능하면 전용 Cloudflare 계정을 쓰십시오([Cloudflare Tunnel](cloudflare-tunnel.md#api-토큰-만들기)).
- **기본 정책의 tailnet은 모든 장치가 서로 통신합니다.** Tailscale의 기본 ACL은 전체 허용입니다. 서버를 가입시키면 앱 하나의 침해가 tailnet의 다른 장치(노트북·NAS)로 번질 수 있습니다. 가입 전에 최소 권한 ACL을 적용하십시오([Tailscale](tailscale.md#acl)).
- **제품은 사용자의 tailnet 정책을 고치지 않습니다.** 권장 ACL은 문서로 제공하며 적용은 운영자의 몫입니다.
- **Git push 배포는 폴링이 기본입니다.** 설계(D-051)는 공인 주소가 없는 사설 설치가 GitHub를 60초마다 조건부로 조회하고, 웹훅 입구는 `public` 설치에만 두도록 정합니다.

## 현재 구현의 한계

문서와 설계가 먼저 나온 부분이 있습니다. 아래는 이 버전에서 직접 확인한 한계입니다.

- 설치 도구에 Tailscale 자동 설치·가입 단계가 없습니다. CP 호스트와 각 노드에서 `tailscale`을 설치하고 가입하는 일은 운영자가 직접 합니다. CP는 일회용 가입 키를 발급해 줄 뿐입니다.
- 설계에는 가입 전 호스트 방화벽(격리 참가), 가입 뒤 CP 탐침, `--accept-open-tailnet` 명시 수락, 5분 주기 규칙 점검이 있습니다. 이 버전의 `codename server add`와 `codename-server init`에는 `--accept-open-tailnet` 입력이 없고 호스트 방화벽을 설치하는 경로도 확인되지 않습니다. 서버의 `IsolationDegraded` 조건은 관측 보고에서 표시되지만, 방화벽 규칙을 만들어 주는 것은 아닙니다. 가입 전에 ACL과 호스트 방화벽을 직접 준비하십시오.
- Tailscale 가입 키 수령(`issueTailnetJoin`)은 CP가 해당 기능을 켠 설치에서만 가능합니다. 꺼져 있으면 `codename status`의 `tailnetJoinAvailable`이 거짓이고 `codename server add --network tailscale`이 시작 전에 거절합니다.
- 실제 공급자 계정 시험이 끝나지 않았습니다. 앞서 적은 최소 권한 판정, 토큰 회전, 일회 키 만료는 합성 응답에서만 확인됐습니다.

## 다음 문서

- [Cloudflare Tunnel로 앱 공개하기](cloudflare-tunnel.md)
- [Tailscale로 서버 연결하고 관리하기](tailscale.md)
- 설치 순서는 [컨트롤 플레인 설치](control-plane-install.md), [노드 설치](node-install.md), [첫 앱 배포](first-deployment.md)를 따릅니다.
