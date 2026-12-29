# Compose 검증 라이브러리의 열린 선택

> 2026-12-29 후속 구현의 CLI·Docker 지원 범위는 [앱 데이터와 Compose 운영 판정](data-workload-operations.md)을 참조한다.

2026-12-15. 대상은 브랜치 `feat/compose-validate`의 `internal/domain/compose`다. 이 패키지는 이미지 기반 단일 호스트 Compose(F-CMP-001~003·010, D-025)의 파싱·정규화·검증만 하는 순수 라이브러리다. REST·에이전트·NativeStack 저장에는 아직 연결하지 않았다.

정본은 D-025 2·3항, 07 §3.2 허용 목록과 §3.3 원본·렌더링 증거, 01 §6.2·§8.11, SEC-REQ-007·008·016이다. 아래는 정본이 정하지 않아 구현에서 보수적으로 고른 것이다. 모두 **사용자 확인 필요**다. 바꾸려면 해당 항목만 고치면 되고 되돌리기 비용은 낮다.

## 입력과 YAML

1. **크기 한도**: Compose 파일 256KiB, `.env`·env_file 하나 64KiB, 서비스 64개. 크기 초과만 `E-REQ-003`이고 나머지는 `E-REQ-006`이다.
2. **YAML 기능**: 앵커·별칭·병합 키(`<<`)·사용자 태그(`!reset`·`!override` 포함)·두 번째 문서는 거부한다. 문서에 보이는 것과 다른 뜻이 생기거나 위치를 하나로 가리킬 수 없기 때문이다. 같은 매핑의 중복 키도 거부한다(07 §3.2 「모호한 중복 키」).
3. **무시하는 키**: 최상위 `version`(Compose에서도 폐기)과 `x-` 확장 키는 읽지 않고 버린다. 최상위 `name`은 소문자 프로젝트 이름으로만 받는다.

## 허용 목록 해석

4. **이미지**: 네이티브 앱 스펙과 같은 표기(`validate.RegistryImage`)만 받는다. 레지스트리 호스트가 없는 짧은 이름(`nginx:1.27`)은 거부한다. 태그도 digest도 없으면 암묵적 `latest`라 거부한다. 태그만 있으면 받고, 계획 단계에서 digest로 확정한다(`Image.Pinned()`).
5. **command·entrypoint**: 배열(exec) 형식만 받는다. 문자열 형식은 셸 단어 분할이 필요해 거부한다(07 §3.1 「명령을 추측해 분할하지 않는다」). 생략(nil)과 빈 배열은 구분해 보존한다. `healthcheck.test`의 문자열 형식은 Compose 정의대로 `CMD-SHELL`로 받는다.
6. **포트**: `ports`는 컨테이너 포트만 적어도 호스트 발행이라 모두 거부한다. 라우트가 가리킬 포트는 `expose`의 TCP 단일 포트로 받는다.
7. **볼륨·네트워크 선언**: 최상위 항목의 값은 비거나 null만 받는다. `external`·`driver`·`driver_opts`·`name`은 `compose.external-resource`다. 서비스 네트워크의 `aliases` 같은 옵션과 익명 볼륨, `ro`·`rw` 밖의 마운트 모드도 거부한다. 서비스가 네트워크를 적지 않으면 기본 네트워크다.
8. **허용 목록 밖으로 둔 흔한 키**: `working_dir`, `user`, `hostname`, `container_name`, `extra_hosts`, `dns`, `tmpfs`, `cap_drop`, `read_only`, `init`, `ulimits`, `logging`, `stop_grace_period`, `profiles`, `extends`, `include`, 최상위·서비스 `secrets`·`configs`, `deploy`의 `resources.limits.cpus`·`memory` 밖 전부(`replicas` 포함). `security_opt`는 강화 옵션도 함께 거부한다. 허용하려면 키마다 의미와 실행기 검사를 정한 뒤 넓힌다.
9. **depends_on**: `condition`만 받는다(`restart`·`required` 거부). 자기 참조·없는 대상·순환은 `compose.reference`다. `service_healthy` 대상에 헬스체크가 있는지는 보지 않는다. 이미지의 HEALTHCHECK일 수 있어서다.
10. **이름**: 서비스 이름은 Route 대상이 되므로 소문자 DNS 라벨만 받는다. 볼륨·네트워크 이름은 `[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}`이다.
11. **라벨**: `codename.example/`(플랫폼 예약)과 `com.docker.compose.`(Compose 엔진 예약) 접두어는 거부한다. 첫 구간이 `traefik`·`caddy`인 키는 라우팅 라벨로 보고 실행 스펙에서 지운 뒤 경고로 알린다(07 §3.2, F-CMP-002).
12. **자원 한도**: CPU는 0.01~1024, 메모리는 정수와 `b`·`k(b)`·`m(b)`·`g(b)` 단위만 받는다.

## 보간과 시크릿

13. **보간 우선순위**: SecretRef > Codename 제공 값 > 명시한 `.env` 순으로 덮고, 덮인 출처를 기록한다. Compose의 「셸 > `.env`」에서 셸 자리를 Codename 제공 값이 맡는다. 호스트 환경은 읽지 않는다.
14. **정의되지 않은 변수**: Compose는 빈 문자열로 바꾸고 경고하지만 여기서는 오류다. 기본값 안의 보간(`${A:-${B}}`)도 거부한다.
15. **시크릿 위치**: 시크릿 변수는 `environment` 값 전체가 `${NAME}` 또는 `$NAME`일 때만 받아 그 항목을 SecretRef로 둔다. 부분 문자열, 이미지, 명령, 라벨 같은 다른 위치는 `compose.secret-placement`로 거부한다. 라이브러리는 시크릿 값을 받지 않으므로 모델·차이·문제 보고에 값이 들어갈 수 없다.
16. **env_file 문법**: `KEY=VALUE`, `export`, 주석, 한 줄 작은·큰따옴표만 받는다. 이스케이프, 여러 줄 값, 작은따옴표 밖의 `$`는 거부한다. env_file 안의 보간은 호스트 환경에 기대게 되므로 지원하지 않는다. long syntax(`path`·`required`)도 받지 않는다. 우선순위는 Compose대로 뒤 파일이 앞 파일을, 서비스 `environment`가 파일을 덮는다.

## 파일 경계와 보고

17. **원본 루트**: Compose 파일이 있는 디렉터리다. 참조 경로는 파일을 열기 전에 글자로 검사한다. 앞의 `./`를 지운 뒤 `validate.RelativePath`를 통과해야 하고, `~`로 시작하면 거부한다. 열 때는 경로의 구간마다 Lstat해 링크와 정규 파일이 아닌 것을 거부한다. 호출자는 원본 루트의 `os.Root.FS()`를 넘긴다.
18. **보고 형식**: 문제 하나는 JSON Pointer, 안정 규칙 문자열(`compose.*`), 등록 코드, 심각도로 이뤄진다. 값은 넣지 않는다(07 §3.3 「규칙과 키·범위만」). `Problems.Err()`는 오류만 모아 `errcode.Invalid`로 바꾼다. 라우팅 라벨 제거만 `warning`이다.

## 이번 범위 밖

- 다중 Compose 파일 병합과 compose-go 고정 픽스처 대조(D-062, 02 §8.3)
- 정규화 결과의 재직렬화·렌더링 digest, NativeStack 저장, `planNativeStackApply`, 실행기 재검사(D-025 4항)
