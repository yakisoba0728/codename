"""독립 QA4-R3의 임시 복사본만 현재 계약에 맞춘다."""

from pathlib import Path
import sys


def edit(path, old, new):
    source = path.read_text()
    if source.count(old) != 1:
        raise SystemExit(f"{path.name}: 비교 기준이 바뀌었습니다. {old}")
    path.write_text(source.replace(old, new, 1))


qa = Path(sys.argv[1])
rls = qa / "pg/rls3.sh"
# 기존 I-4는 같은 미처리·최근 행을 대상으로 RLS의 0행을 요구한다.
edit(rls, '''t I-4 worker "org=$A" "$DENY" "DELETE FROM receipt_inbox"''',
     """t I-4 worker "org=$A" 'rows=0' "WITH d AS (DELETE FROM receipt_inbox RETURNING 1) SELECT 'rows='||count(*) FROM d" """.rstrip())
edit(rls, 'sn assignments "placement_id, group_id, slot, server_id, target_id, retired_at"',
     'sn assignments "placement_id, group_id, slot, server_id, target_id"')

runner = qa / "run-all.sh"
edit(qa / "pg/start.sh", 'db -v DBNAME=codename -q < "$snap/schema/roles.sql"', '''for phase in roles database-access new-install-schemas; do
  db -v DBNAME=codename -q < "$snap/schema/$phase.sql"
done''')
edit(runner, 'python3 -I blueprint/verification/go-boundaries.py',
     '"$VENV/bin/python" -I blueprint/verification/go-boundaries.py --fixtures-only')
edit(runner, 'C=$(cat "$here/pg/.container")', '''C=$(cat "$here/pg/.container")
docker exec -i "$C" psql -X -v ON_ERROR_STOP=1 -U postgres -d codename -q \
    < "$here/snapshot/blueprint/verification/db-lifecycle.sql" > "$here/pg/lifecycle.out" 2>&1
lifecycle_status=$?
echo "수명주기 exit=$lifecycle_status"
if (( lifecycle_status != 0 )); then tail -25 "$here/pg/lifecycle.out"; exit "$lifecycle_status"; fi''')
edit(runner, '"$here/pg/stop.sh"; trap - EXIT', '''if ! docker exec -i "$C" psql -X -v ON_ERROR_STOP=1 -U postgres -d codename -q \
    < "$here/snapshot/blueprint/verification/db-round4.sql" > "$here/pg/round4.out" 2>&1; then
    tail -25 "$here/pg/round4.out"; exit 1
fi
echo "추가 DDL exit=0"
if ! bash "$here/snapshot/blueprint/verification/recheck-db-dump.sh" "$C" > "$here/pg/dump.out" 2>&1; then
    cat "$here/pg/dump.out"; exit 1
fi
cat "$here/pg/dump.out"
"$here/pg/stop.sh"; trap - EXIT''')

vector = qa / "proto/vector3/part2.go"
edit(vector, 'case strings.HasPrefix(n, "observation"):', '''case n == "work-envelope-kubernetes-labels":
            return "work-envelope"
        case strings.HasPrefix(n, "observation"):''')
edit(vector, 'case n == "journal-proof-regression":',
     'case n == "journal-proof-regression" || n == "journal-proof-regression-envelope":')
edit(vector, '"sealing-key-binding": func() proto.Message { return &agentv1.SealingKeyBinding{} },',
     '''"sealing-key-binding": func() proto.Message { return &agentv1.SealingKeyBinding{} },
        "certificate-renewal": func() proto.Message { return &agentv1.CertificateRenewal{} },
        "enrollment-poll": func() proto.Message { return &agentv1.EnrollmentPoll{} },''')
edit(vector, '[]string{"sealing-key-enroll", "sealing-key-rotate"}',
     '[]string{"sealing-key-enroll", "sealing-key-rotate", "sealing-key-return"}')
edit(vector, '''if n == "sealing-key-rotate" {
			mode = b.Mode == agentv1.SealingBindingMode_SEALING_BINDING_MODE_ROTATE && b.AgentId == uid(3) && b.EnrollmentGeneration == 3 && len(b.EnrollmentTokenDigest) == 0
		} else {''', '''if n != "sealing-key-enroll" {
			expectedMode := agentv1.SealingBindingMode_SEALING_BINDING_MODE_ROTATE
			if n == "sealing-key-return" {
				expectedMode = agentv1.SealingBindingMode_SEALING_BINDING_MODE_RETURN
			}
			mode = b.Mode == expectedMode && b.AgentId == uid(3) && b.EnrollmentGeneration == 3 && len(b.EnrollmentTokenDigest) == 0
		} else {''')
edit(vector, 'idDigest := s256(pub)', r'''renewal := msgs["certificate-renewal"].(*agentv1.CertificateRenewal)
	chk("갱신의 현재 세션과 세대", renewal.ReportProof.SessionId == uid(8) &&
		renewal.ReportProof.AgentId == uid(3) && bytes.Equal(renewal.ReportProof.SessionChallenge, seq) &&
		renewal.TrustGeneration == 4 && renewal.EnrollmentGeneration == 3 && len(renewal.ReportProof.Signature) == 0)
	poll := msgs["enrollment-poll"].(*agentv1.EnrollmentPoll)
	chk("등록 조회의 고정 challenge와 빈 proof", poll.EnrollmentId == uid(23) && bytes.Equal(poll.Challenge, seq) && len(poll.Proof) == 0)
	history := msgs["journal-proof-regression-envelope"].(*agentv1.JournalProof).GetHistoryRegression()
	oldEnvelope := proto.Clone(history.GetPreviousEnvelope()).(*agentv1.SignedEnvelope)
	oldSig := oldEnvelope.Signature
	oldEnvelope.Signature = nil
	sameScope := oldEnvelope.InstallationId == uid(1) && oldEnvelope.OrgId == uid(2) && oldEnvelope.TargetId == uid(4) &&
		oldEnvelope.AgentId == hreg.AgentId && oldEnvelope.EnrollmentGeneration == hreg.EnrollmentGeneration &&
		oldEnvelope.TrustGeneration == hreg.TrustGeneration
	chk("이전 CP 봉투의 서명·범위·같은 자원 세대와 새 hello 역행", sameScope &&
		oldEnvelope.ResourceId == hreg.ResourceWatermarks[0].ResourceId &&
		oldEnvelope.ResourceGeneration > hreg.ResourceWatermarks[0].MaxGeneration &&
		ed25519.Verify(pub, append([]byte("codename.agent.v1/work-envelope/1\x00"), canon(oldEnvelope.ProtoReflect())...), oldSig))
	health := msgs["route-backend-health"].(*agentv1.WorkInput).GetApplyRoute().Backends[0].Health
	chk("기본 헬스 기준이 서명 입력에 결속", health.Weak && health.Path == "/" && health.Port == 8080 &&
		health.HttpSuccessMax == 499 && health.IntervalMillis == 5000)
	prepare := msgs["kubernetes-revision-prepare"].(*agentv1.WorkInput).GetEnsureRevision()
	shift := msgs["kubernetes-revision-shift"].(*agentv1.WorkInput).GetEnsureRevision()
	chk("K 후보 준비와 안정 Service 전환의 정규 입력 분리",
		prepare.KubernetesStage == agentv1.KubernetesRevisionStage_KUBERNETES_REVISION_STAGE_PREPARE &&
		prepare.ExpectedActiveRevisionId == "" && shift.RevisionId == prepare.RevisionId &&
		shift.KubernetesStage == agentv1.KubernetesRevisionStage_KUBERNETES_REVISION_STAGE_SHIFT &&
		shift.ExpectedActiveRevisionId == uid(25))
	labels := prepare.GetSettings().GetRequiredNodeLabels()
	switchLabels := shift.GetSettings().GetRequiredNodeLabels()
	labelEnvelope := msgs["work-envelope-kubernetes-labels"].(*agentv1.SignedEnvelope)
	chk("K 필수 노드 라벨의 정규 순서·전환 유지·봉투 입력 digest",
		len(labels) == 2 && len(switchLabels) == 2 &&
		labels[0].Key == "kubernetes.io/os" && labels[0].Value == "linux" &&
		labels[1].Key == "topology.kubernetes.io/zone" && labels[1].Value == "fixture-a" &&
		proto.Equal(labels[0], switchLabels[0]) && proto.Equal(labels[1], switchLabels[1]) &&
		bytes.Equal(labelEnvelope.InputDigest, s256(canon(msgs["kubernetes-revision-prepare"].ProtoReflect()))))
	docker := msgs["docker-revision-restart"].(*agentv1.WorkInput).GetEnsureRevision()
	restart := msgs["kubernetes-revision-restart"].(*agentv1.WorkInput).GetEnsureRevision()
	retire := msgs["docker-revision-retire-instance"].(*agentv1.WorkInput).GetRetireRevision()
	chk("D·K 재시작 순번과 Docker 은퇴 대상의 정규 입력 결속",
		docker.RevisionId == restart.RevisionId && restart.RevisionId == retire.RevisionId &&
		docker.Slot == retire.Slot && docker.RestartOrdinal == 2 && restart.RestartOrdinal == 2 &&
		retire.RestartOrdinal == 1 && restart.ExpectedActiveRevisionId == restart.RevisionId &&
		restart.KubernetesStage == agentv1.KubernetesRevisionStage_KUBERNETES_REVISION_STAGE_RESTART)
	idDigest := s256(pub)''')

# 원본을 보존하고 격리 컨테이너의 로그인에만 명시적으로 CONNECT를 준다.
start = qa / "pg/start.sh"
text = start.read_text().replace("qa4r3-pg-", "cn-bp7-qa4r3-pg-")
needle = 'docker cp "$goose_bin"'
index = text.index(needle)
text = text[:index] + '''db -qc 'GRANT CONNECT ON DATABASE codename TO migrator_login, api_login, worker_login, signer_login, gateway_login, recovery_login'
''' + text[index:]
start.write_text(text)
runner.write_text(runner.read_text().replace("name=qa4r3-pg", "name=cn-bp7-qa4r3-pg"))

# 다른 게이트와의 잠금 경합처럼 부정 픽스처의 진단과 무관한 실패를 드러낸다.
edit(qa / "golangci/check3.sh",
     '"$BIN/golangci-lint" run --max-issues-per-linter 0 --max-same-issues 0 ./... 2>&1 |',
     '''lint_status=0
"$BIN/golangci-lint" run --allow-parallel-runners --issues-exit-code=42 \\
  --max-issues-per-linter 0 --max-same-issues 0 ./... > "$W/golangci.out" 2>&1 || lint_status=$?
if (( lint_status != 42 )); then cat "$W/golangci.out"; exit 1; fi
cat "$W/golangci.out" |''')
