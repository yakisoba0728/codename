# Docker 노드에 첫 앱 배포하기

승인된 Docker 노드에서 HTTP 8080을 수신하는 OCI 이미지를 실행한다. 준비한 이미지의 저장소와 매니페스트 다이제스트를 알아야 한다. 명령은 Bash와 jq를 사용한다. 설치를 시작한다면 [컨트롤 플레인](control-plane-install.md), [첫 관리자](first-admin.md), [노드 등록](node-install.md)을 먼저 진행한다.

## 대상과 계획 확인

[CLI 접속 설정](cli.md)에 관리 주소, 조직, 프로젝트와 환경을 지정한다. 아래에서 사용할 배치 그룹에 연결된 워크로드 노드가 있는지 확인한다. 로그가 필요하면 배포 전에 [앱 로그 수집](workload-logs.md)을 켠다.

```bash
codename status
codename auth status
codename server list -o json
codename placement-group list -o json
codename registry list -o json
```

아래의 모든 쓰기 예제는 `--dry-run`으로 서버에 계획만 만든다. **각 계획이 나올 때마다** 대상과 차이를 확인하고 다음 절차로 적용한 뒤 다음 단계로 넘어간다. `PLAN`은 계획의 `metadata.uid`, `DIGEST`는 검토한 `status.digest`다. 따옴표를 포함한 값을 `--if-match`에 전달한다. 이미지 다이제스트와 계획 다이제스트는 용도가 다르다.

```bash
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
```

다른 사람의 승인이 필요한 경우에는 승인이 끝난 뒤 같은 계획을 다시 조회한다. 대기 중 연결이 끊겼다면 `codename operation wait "$OPERATION"`으로 이어 본다. `Succeeded`가 확인되기 전에 같은 변경을 다시 접수하지 않는다.

## 앱 선언

[예제 JSON](examples/application.json)을 작업 디렉터리에 `application.json`으로 복사한다. `groupRef`를 실제 배치 그룹 UID로, `source.image`를 등록된 저장소의 이미지로 바꾼다. 레지스트리가 없다면 먼저 조직에서 `codename registry set`으로 등록한다. 예를 들어 예제 이미지의 원본은 `https://registry.example.test`, 저장소는 `team/hello`다. 예제 도메인은 실제 접속 주소로 바꾼다.
볼륨·비밀·Git 소스·워커 같은 다른 형태의 선언은 [예제 모음](examples/README.md)에 있다.

```bash
codename spec validate --from-stdin -o json < application.json
codename spec diff --from-stdin -o json < application.json
jq '. + {baseGenerations: {"Application/hello": 0}}' application.json > create.json
codename spec apply --request-file create.json --dry-run -o json
```

검증 응답에서 `valid`가 참이고 차이가 의도한 신규 앱 한 건인지 확인한다. `Application/hello`는 선언 종류와 이름을 조합한 키다. 새 앱에만 세대 0을 쓴다. 기존 앱 변경에는 현재 `metadata.generation`을 넣는다. 적용 후 `codename app list -o json`에서 새 앱의 UID를 찾아 `APP`으로 지정한다.

## 이미지 등록과 배포

`REGISTRY`는 등록된 레지스트리의 UID, `IMAGE`는 배포할 매니페스트의 `sha256:` 접두사와 64자리 16진수다. 앱이 참조한 저장소에 그 이미지가 있어야 한다.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg r "$REGISTRY" --arg d "$IMAGE" \
  '{baseGeneration:$g,registryRef:$r,digest:$d}' > artifact.json
codename artifact submit "$APP" --request-file artifact.json --dry-run -o json
```

위 계획을 적용하고 `codename artifact list -o json`에서 다이제스트를 확인한다. 앱 세대를 다시 읽고 등록한 이미지를 배포한다.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg d "$IMAGE" \
  '{baseGeneration:$g,oci:{digest:$d}}' > deploy.json
codename app deploy "$APP" --request-file deploy.json --dry-run -o json
```

GitHub 소스와 빌드 풀이 연결된 앱에서는 배포 본문의 `oci` 대신 `git` 객체에 승인한 커밋의 전체 `sourceSha`와 필요한 경우 `buildPoolRef`를 지정한다. 이미지 전용 `evaluation` 구성에서는 빌드를 요청할 수 없다. 수동 배포를 승인하면 이전에 대기하던 GitHub 관측은 무효화된다.

## 확인과 복귀

```bash
codename app status "$APP" -o json
codename release list "$APP" -o json
codename revision list "$APP" -o json
codename app logs "$APP" --service web --follow
```

예제는 앱만 배포한다. 외부 공개에는 별도 라우트와 DNS 설정이 필요하며 [도메인·라우트·HTTPS 연결](domains.md)에서 안내한다. 기존 경로는 `codename route list`와 `codename route show "$ROUTE" -o json`에서 현재 세대의 조정 상태, 마지막 탐침과 인증서 만료일을 확인한다. 라우트 반영 직후에는 다음 탐침까지 만료일이 비어 있을 수 있다.

두 번째 배포 뒤 이전 버전으로 복귀할 때는 해당 앱의 이전 성공 릴리스에서 `spec.placementRefs`의 대상 UID와 `spec.revisionRef`를 각각 `PLACEMENT`와 `REVISION`으로 지정한다. 여러 배치가 있으면 실제로 복귀할 배치를 한 번에 하나씩 확인한다.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg p "$PLACEMENT" --arg r "$REVISION" \
  '{baseGeneration:$g,placementRef:$p,revisionRef:$r}' > rollback.json
codename release rollback "$APP" --request-file rollback.json --dry-run -o json
```

적용 후 배치별 리비전과 실제 응답을 다시 확인한다. `Held`나 `PartiallyApplied`인 경우 [오류 안내](problems.md)와 작업 이력을 먼저 확인한다. 앱 롤백은 외부 데이터베이스의 내용을 되돌리지 않는다.
