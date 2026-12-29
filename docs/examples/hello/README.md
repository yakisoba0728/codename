# Hello로 배포와 롤백 확인하기

첫 OCI 이미지가 필요할 때 쓰는 작은 HTTP 앱이다. 같은 저장소에 `v1`과 `v2`를 올려 처음 배포하고, 버전을 교체한 뒤 이전 버전으로 돌아가는 과정을 확인한다. 환경 변수, 토큰, 영구 볼륨은 필요 없다.

| 요청 | 성공 응답 |
| --- | --- |
| `GET /` | 현재 버전을 표시하는 HTML |
| `GET /ready` | HTTP 200과 `ok` |
| `GET /version.txt` | HTTP 200과 `v1` 또는 `v2` |

한 노드로 시작한다면 아래 빌드 절차와 [첫 실행 마법사](../../quickstart.md#서명한-이미지-배포와-복귀)를 함께 사용하세요.
`codename first-run hello --digest "$IMAGE_DIGEST"`가 없는 배치 그룹과 앱을 만들고, 승인된 다이제스트 등록과 배포를 따로 확인합니다.
`codename first-run status -o json`에서 v1의 `activeRevision`을 기록한 뒤 v2를 배포하고, `rollbackRevision`이 기록과 일치할 때만
`codename first-run hello --rollback-to "$V1_REVISION"`으로 복귀합니다.

## 1. CI에서 이미지 만들기

[Dockerfile](Dockerfile)은 [버전 잠금 파일](../../../tools/versions.lock)의 BusyBox 이미지와 루트가 아닌 UID 65532를 쓴다. Bash와 Docker Buildx가 있는 빌드 호스트의 저장소 루트에서 실행한다. `evaluation` 제어면은 이미지 배포만 담당한다. 이 예는 Linux amd64 단일 플랫폼용이다.

```bash
set -eu
cd docs/examples/hello
read -r -p '태그를 뺀 레지스트리 호스트와 저장소 경로 입력 ' REPOSITORY
for version in v1 v2; do
  docker build --platform linux/amd64 --network=none --provenance=false --load \
    --build-arg RELEASE="$version" --tag "$REPOSITORY:$version" .
  bash check.sh "$REPOSITORY:$version" "$version"
done
```

예를 들어 `REPOSITORY`에는 `registry.example.test/team/hello`를 실제 경로로 바꿔 입력한다. [확인 스크립트](check.sh)는 각 이미지를 읽기 전용으로 실행하고 컨테이너 내부 루프백에서 세 경로를 확인한다. 호스트 포트를 열거나 레지스트리에 게시하지 않는다. Docker에서 기본 이미지를 처음 내려받을 때는 네트워크 연결이 필요하다.

## 2. 첫 버전 배포

게시할 레지스트리와 권한을 확인한 뒤 먼저 `docker push "$REPOSITORY:v1"`을 실행한다. 푸시 결과에 나온 매니페스트 다이제스트를 기록한다. `docker image inspect`의 로컬 이미지 ID로 대체하면 안 된다.

1. [첫 앱 배포](../../first-deployment.md#앱-선언)의 `IMAGE`에 `$REPOSITORY:v1`을 사용해 저장소를 등록한다.
2. [OCI 승인](../../oci-approval.md)의 `--platform linux/amd64`와 방금 기록한 다이제스트로 서명한다. 처음이라면 [제어면에 공개 키를 등록](../../oci-trust-install.md)하고 승인 객체를 게시한다.
3. 앱 포트는 `8080`, 준비 경로는 `/ready`를 지정한다. `artifact submit`과 `app deploy`에 같은 이미지 다이제스트를 전달하고 각각의 계획을 검토해 적용한다.
4. `codename app status hello -o json`에서 준비 상태를 확인하고 `codename release list hello -o json`의 최신 항목에서 `status.placements[0].activeRevision`을 기록한다. HTTPS를 연결했다면 아래 명령도 실행한다.

```bash
read -r -p '앱 도메인 입력 ' HOST
curl -fsS "https://$HOST/ready"
curl -fsS "https://$HOST/version.txt"
```

## 3. 교체 후 복귀

CI에서 `docker push "$REPOSITORY:v2"`를 실행한다. 새 다이제스트에 대해 서명과 승인 객체 게시를 반복한다. 저장소 세대와 CI 키가 그대로면 신뢰 키 재등록은 생략한다. 같은 앱에 새 다이제스트를 제출해 배포한다. `/version.txt`의 응답이 `v2`가 되는지 확인한다.

[이전 정상 리비전으로 복귀](../../first-deployment.md#확인과-복귀)할 때는 2단계의 리비전과 복귀 계획의 대상을 비교한다. 적용 후 앱 상태와 `/version.txt` 응답이 다시 `v1`인지 확인한다. 이 예제는 외부 DB나 볼륨의 데이터 복구를 검증하지 않는다.
