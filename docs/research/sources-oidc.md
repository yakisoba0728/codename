# OIDC 검증 기준과 구현 자료

[OIDC 로그인](../oidc.md) · [OIDC sign-in](../en/oidc.md)

- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation)은 인가 코드 흐름의 ID 토큰 서명, 발급자, 대상, 만료, nonce 검증과 계정 식별에 쓰는 `iss`·`sub`를 정의합니다.
- [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html#section-2.1)은 리디렉션 URI 일치와 인가 코드 흐름, PKCE 및 요청 결속에 대한 보안 권고를 설명합니다.
- [go-oidc](https://pkg.go.dev/github.com/coreos/go-oidc/v3/oidc)로 메타데이터와 ID 토큰을 검증하고 [oauth2](https://pkg.go.dev/golang.org/x/oauth2)로 인가 URL과 S256 검증, 코드 교환을 처리합니다. 사용 버전은 [Go 모듈](../../go.mod)에 고정합니다.
- Codename은 설치별 발급자 한 곳, 같은 출처의 제공자 엔드포인트, 명시적 계정 매핑과 로컬 MFA를 추가로 요구합니다. 보존하는 식별자는 발급자와 `sub`에 결속한 키 기반 다이제스트입니다. 서버 간 통신에는 제어 서버의 기존 HTTPS 송신 정책을 적용합니다.
