package journal

import (
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/workcodec"
)

const applicationID = "00000000-0000-4000-8000-000000000008"
const serviceID = "00000000-0000-4000-8000-000000000009"

func completeEnsure(t *testing.T, j *Journal, step uint64, application, service string) *workcodec.SignedEnvelope {
	t.Helper()
	ensure := envelope()
	ensure.Step, ensure.Sequence = uint32(step), step
	ensure.ResourceGeneration, ensure.ResourceFence = step, step
	ensure.WorkDigest[0] = byte(step)
	var err error
	ensure.Input, err = workcodec.DecodeEnvelopeInput(append([]byte{0x0a, 0x26, 0x1a, 0x24}, secondID...))
	check(t, err)
	ensure.Input.GetEnsureRevision().ApplicationId = application
	ensure.Input.GetEnsureRevision().ServiceId = service
	r, _, err := j.Accept(t.Context(), ensure, "key")
	check(t, err)
	r.ReceiptPhase = workcodec.Completed
	check(t, j.Finish(t.Context(), ensure, r, "key"))
	return ensure
}

func TestJournalExpansionKeepsLegacyRowsWithoutScope(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "journal.sqlite")
	j, err := Open(ctx, path, agentID)
	check(t, err)
	completeEnsure(t, j, 1, applicationID, serviceID)
	// A legacy journal has no scope table.
	_, err = j.db.ExecContext(ctx, `DROP TABLE docker_log_scope`)
	check(t, err)
	check(t, j.Close())

	for range 2 {
		j, err = Open(ctx, path, agentID)
		check(t, err)
		var version uint32
		check(t, j.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version))
		scopes, err := j.WorkloadScopes(ctx)
		check(t, err)
		if version != SchemaVersion || len(scopes) != 0 {
			t.Fatalf("저널 확장 뒤 버전 %d, 범위 %+v", version, scopes)
		}
		resource, err := work.ParseID(resourceID)
		check(t, err)
		applied, err := j.LastApplied(ctx, resource)
		check(t, err)
		if applied.RevisionID.String() != secondID {
			t.Fatalf("이관이 적용 기록을 바꿈: %+v", applied)
		}
		check(t, j.Close())
	}
	// The hello names the negotiated journal format, not the local migration.
	hello := &workcodec.Hello{}
	workcodec.DockerCompatibility().Apply(hello)
	if _, _, ok := workcodec.DockerCompatibility().Negotiate(hello); !ok || hello.JournalSchemaVersion != 1 {
		t.Fatalf("저널 확장 뒤 hello 저널 스키마 %d, 협상 %v", hello.JournalSchemaVersion, ok)
	}
}

func TestWorkloadScopesFollowSignedEnsureAndRetire(t *testing.T) {
	ctx := t.Context()
	j, err := Open(ctx, filepath.Join(t.TempDir(), "journal.sqlite"), agentID)
	check(t, err)
	t.Cleanup(func() { check(t, j.Close()) })
	completeEnsure(t, j, 1, "not-an-id", serviceID)
	scopes, err := j.WorkloadScopes(ctx)
	check(t, err)
	if len(scopes) != 0 {
		t.Fatalf("형식이 틀린 앱 범위가 원천을 엶: %+v", scopes)
	}
	ensure := completeEnsure(t, j, 2, applicationID, serviceID)
	scopes, err = j.WorkloadScopes(ctx)
	check(t, err)
	if len(scopes) != 1 || scopes[0].Application.String() != applicationID || scopes[0].Service.String() != serviceID ||
		scopes[0].Resource.String() != resourceID || scopes[0].Revision.String() != secondID || scopes[0].RestartOrdinal != 0 {
		t.Fatalf("서명된 EnsureRevision 범위: %+v", scopes)
	}
	retire := workcodec.Clone(ensure)
	retire.Step, retire.Sequence, retire.ResourceGeneration, retire.ResourceFence = 3, 3, 3, 3
	retire.WorkDigest[0] = 3
	retire.Input, err = workcodec.DecodeEnvelopeInput(append([]byte{0x1a, 0x26, 0x1a, 0x24}, secondID...))
	check(t, err)
	r, _, err := j.Accept(ctx, retire, "key")
	check(t, err)
	r.ReceiptPhase = workcodec.Completed
	check(t, j.Finish(ctx, retire, r, "key"))
	scopes, err = j.WorkloadScopes(ctx)
	check(t, err)
	if len(scopes) != 0 {
		t.Fatalf("은퇴한 리비전의 원천이 남음: %+v", scopes)
	}
}
