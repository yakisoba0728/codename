# 패스키 검증 기준과 구현 자료

[관리자 패스키](../passkeys.md) · [Administrator passkeys](../en/passkeys.md)

- [W3C Web Authentication Level 3, Relying Party Operations](https://www.w3.org/TR/webauthn-3/#sctn-rp-operations)에서 등록과 인증 시 요구하는 챌린지, 출처, RP ID, 사용자 동작과 본인 확인 검사를 설명합니다.
- [go-webauthn v0.18.2](https://pkg.go.dev/github.com/go-webauthn/webauthn@v0.18.2/webauthn)의 등록·검증 API와 세션 자료형을 사용합니다. 라이브러리 버전은 [Go 모듈](../../go.mod)에 고정합니다.
