package work

import "testing"

func TestWorkloadLogEpochIsStablePerScope(t *testing.T) {
	agent, _ := ParseID("00000000-0000-4000-8000-000000000001")
	app, _ := ParseID("00000000-0000-4000-8000-000000000002")
	service, _ := ParseID("00000000-0000-4000-8000-000000000003")
	other, _ := ParseID("00000000-0000-4000-8000-000000000004")
	epoch := WorkloadLogEpoch(agent, app, service)
	if epoch != WorkloadLogEpoch(agent, app, service) {
		t.Fatal("같은 범위의 epoch가 다름")
	}
	for _, different := range []ID{WorkloadLogEpoch(other, app, service), WorkloadLogEpoch(agent, other, service), WorkloadLogEpoch(agent, app, other)} {
		if different == epoch {
			t.Fatal("다른 범위가 같은 epoch를 씀")
		}
	}
	if parsed, err := ParseID(epoch.String()); err != nil || parsed != epoch || epoch.String()[14] != '8' {
		t.Fatalf("epoch %s는 버전 8 UUID여야 함: %v", epoch, err)
	}
}
