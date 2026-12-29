# 라우팅·관리 접속 시험

저장소 루트에서 `deploy/lab/access/run.sh`를 실행한다. 로컬 Docker 기본 컨텍스트,
Go, OpenSSL이 필요하다. 시험은 `cn-r5b-` 접두어와 실행별 라벨을 사용하고 종료 시
자원 정리를 확인한다.

- 공개 에지는 loopback에 게시한다. 시험 CA를 신뢰하는 HTTPS 요청으로 앱 응답을 확인한다.
- Cloudflare 커넥터 원본과 tailnet 관리 진입을 각각 내부 브리지로 모사한다. 공개
  브리지에서 두 리스너로 TCP 접근이 실패하고, 앱 진입점의 관리 호스트 요청은 404다.
- 데이터 경로에서 실패한 후보를 적용한 뒤 기존 응답과 개정 헤더가 복구되는지 확인한다.

관리 접속 경계에는 로컬 시험 CA를 사용한다. ACME 시험은 고정된 Pebble과
DNS 픽스처를 전용 브리지에서 실행한다. DNS가 모의 터널을 가리키는 동안
챌린지 경로만 에지로 전달해 Traefik이 HTTP-01로 인증서를 발급한다. 그 뒤
DNS 응답을 SERVFAIL로 바꿔 갱신 실패를 재현한다. 장애 중 HTTPS 응답과 기존
인증서가 유지되는지 확인하고, DNS 복구 뒤 새 일련번호와 연장된 만료를 검증한다.
처음 열린 WSS 연결에서도 장애 중과 갱신 뒤에 pong을 확인한다.

ACME 셀만 실행하려면 `deploy/lab/access/run.sh -run '^TestPebbleHTTP01Renewal$'`을
사용한다. 실계정 Cloudflare·Tailscale 연결은 별도 환경에서 검증한다.

## 제품 라우트의 인증서 발급과 관측

저장소 루트에서 준비된 Linux 시험 러너로 다음 두 시험을 실행한다.

```bash
python3 -I scripts/lab/suite.py docker-r4 --run '^TestProductDockerACME$'
python3 -I scripts/lab/suite.py k3s-product
```

Docker 시험은 격리된 DinD에 앱을 배포하고 제품 API로 수동 DNS 라우트를 만든다.
소유권 TXT는 시험용 조회기를 거치고 Pebble은 내부 DNS를 통해 Traefik의 HTTP-01 응답을
확인한다. 빈 ACME 저장소로 시작해 Pebble이 발급한 일련번호와 Traefik이 저장한 인증서를
응답 인증서와 대조한다. 같은 라우트를 다시 적용해 1·2세대 각각에서 확인한다.

k3s 시험은 일회용 Gateway의 운영자 Issuer와 Certificate를 사용한다. cert-manager가
저장한 Secret과 승인·준비를 마친 CertificateRequest 한 건이 응답 인증서와 일치해야 한다.
두 시험 모두 배포한 리비전의 HTTPS 응답, 같은 인증서를 사용한 WSS 에코, 적용한 라우트
세대와 서명된 노드 관측을 확인한다. 라우트 조회의 `status.certificateExpiresAt`은
응답 인증서의 `NotAfter`와 같아야 한다. 공인 DNS나 공인 CA는 사용하지 않는다.
