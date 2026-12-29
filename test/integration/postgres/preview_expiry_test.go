//go:build integration

package postgres_test

import "testing"

func TestPreviewExpiryPostgres(t *testing.T) {
	f, _ := newPreviewFixture(t)
	group := f.seedGroup(t)
	f.exec(t, `INSERT INTO codename.dispatch_organizations(org_id,installation_id,next_check_at)
VALUES ($1,$2,clock_timestamp()) ON CONFLICT DO NOTHING`, f.org, f.installation)
	for _, number := range []int{11, 12} {
		if !f.observe(t, sameRepository(number, "a")).Admitted {
			t.Fatal("initial candidate was not admitted")
		}
	}
	f.exec(t, `UPDATE codename.preview_pulls SET expires_at=clock_timestamp()-interval '1 second'
WHERE org_id=$1 AND group_id=$2 AND number=11`, f.org, group)
	// A locked control plane and another installation cannot change the row.
	require(t, f.store.ExpirePreviewCandidates(f.ctx, f.installation))
	f.expectState(t, 11, "active:1:a:-")
	f.exec(t, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", f.installation)
	require(t, f.store.ExpirePreviewCandidates(f.ctx, newFixtureID(t)))
	f.expectState(t, 11, "active:1:a:-")

	inFlight := f.begin(t, 11)
	require(t, f.store.ExpirePreviewCandidates(f.ctx, f.installation))
	require(t, f.store.ExpirePreviewCandidates(f.ctx, f.installation))
	f.expectState(t, 11, "retired:1:a:expired")
	f.expectState(t, 12, "active:1:a:-")
	f.expectWork(t, "11:deploy:1,12:deploy:1,11:retire:1")
	if seen := f.record(t, inFlight, sameRepository(11, "a")); !seen.Accepted || seen.Admitted {
		t.Fatal("expiry lost the live lookup fence or reactivated an expired head")
	}
	if !f.observe(t, sameRepository(11, "b")).Admitted {
		t.Fatal("new commit did not obtain a fresh candidate")
	}
	require(t, f.store.ExpirePreviewCandidates(f.ctx, f.installation))
	f.expectWork(t, "11:deploy:1,12:deploy:1,11:retire:1,11:deploy:2")
	f.expectState(t, 11, "active:2:b:-")
}
