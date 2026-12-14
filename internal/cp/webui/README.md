# internal/cp/webui

`dist/`와 `dist.sha256`은 **생성물**이다. 손으로 고치지 않는다.

- 원본은 `web/`다. `web/src`나 `web/package-lock.json`을 바꾸면 같은 커밋에서 `make web-dist`로 이 둘을 갱신한다.
- `make web-dist`는 `web/`에서 `npm ci --ignore-scripts`, `npm run build`를 돌리고, `web/dist/`를 `dist/`로 옮기고(남은 파일은 지운다), `dist.sha256`을 쓴다.
- CI `web` 잡이 다시 빌드해 이 디렉터리와 바이트 단위로 대조한다. 다르면 실패한다.
- Go 빌드는 Node 없이 커밋된 `dist/`만 `go:embed`한다.
- 근거: [웹 UI v0.2 판정](../../../docs/design/rulings/web-ui-v02.md) R-2, R-11.
- `.js`, `.css`, `.txt` 에셋은 시작할 때 한 번 gzip으로 압축해 두고, 클라이언트가 받아들이면 `Content-Encoding: gzip`으로 보낸다. `index.html`은 응답마다 nonce가 달라지므로 압축하지 않는다.
