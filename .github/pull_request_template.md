## 요약

<!-- 무엇을, 왜 바꾸는지 한두 문장으로. 관련 이슈·판정이 있으면 링크. -->

## 변경

-

## 검증

<!-- 실행한 명령과 결과. 예: make lint vet arch-lint, go test -race ./internal/<pkg>/..., web/에서 npm run check -->

-

## 확인

- [ ] (선택, 권장) 커밋에 DCO `Signed-off-by:`를 남겼다(`git commit -s`; 아직 자동 검사나 필수 조건은 아니다. 빠졌다면 `git rebase --signoff main` 후 `git push --force-with-lease`).
- [ ] 커밋 메시지는 영어 Conventional Commits다.
- [ ] 동작·계약을 바꿨다면 시험과 관련 문서를 같은 PR에서 갱신했다.
- [ ] `web/src`·`web/package-lock.json`을 바꿨다면 같은 커밋에서 `make web-dist`로 내장 번들을 갱신했다.
- [ ] 제3자·AI 보조 코드나 템플릿이 있다면 출처와 라이선스를 확인하고 아래에 적었다.
- [ ] 시크릿·토큰·내부 도메인·고객 데이터가 없다.
