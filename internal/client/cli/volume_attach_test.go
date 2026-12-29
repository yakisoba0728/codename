package cli_test

import (
	"strings"
	"testing"
)

const attachClaim = "volume-claim attach api --base-generation 7 --claim-id " + dataClaim + " --mount-path /recovered"
const writerSpec = `{"source":{"image":"registry.example.test/team/api:1"},"services":{"web":{"type":"worker","availability":"stateful","ports":[{"name":"web","port":8080,"protocol":"tcp"}],"env":{"MODE":"production"},"volumes":[{"claimRef":"` + formApp + `","mountPath":"/data"}]}},"placements":[{"name":"primary","service":"web","replicas":1,"groupRef":"` + formGroup + `","scheduling":{"serverRef":"` + formTarget + `"}}]}`

func TestVolumeAttachmentPreservesOriginalWriterAndRejectsReplacement(t *testing.T) {
	api := databaseClientAPI(t, "", writerSpec)
	spec := clientLinkPlan(t, api, attachClaim)
	service := spec.Services["web"]
	if len(*service.Volumes) != 2 || (*service.Volumes)[0].ClaimRef.String() != formApp || (*service.Volumes)[0].MountPath != "/data" ||
		(*service.Volumes)[1].ClaimRef.String() != dataClaim || (*service.Volumes)[1].MountPath != "/recovered" || !strings.Contains(string(api.body), `"MODE":"production"`) {
		t.Fatal("changed source mount or writer settings")
	}
	for _, tc := range []struct{ spec, line string }{
		{writerSpec, strings.Replace(attachClaim, "/recovered", "/data", 1)},
		{writerSpec, strings.Replace(attachClaim, "/recovered", "/data/old", 1)},
		{writerSpec, strings.Replace(attachClaim, "/recovered", "/run/secrets", 1)},
		{writerSpec, strings.Replace(attachClaim, dataClaim, formApp, 1)},
		{writerSpec, strings.Replace(attachClaim, "generation 7", "generation 8", 1)},
		{strings.Replace(writerSpec, formTarget, formOrg, 1), attachClaim},
		{strings.Replace(writerSpec, "stateful", "replicated", 1), attachClaim},
		{strings.Replace(writerSpec, `"MODE":"production"`, `"PASSWORD":{"secretRef":"`+dataPassword+`"}`, 1), attachClaim},
		{databaseClientSpec(), attachClaim},
	} {
		rejected := databaseClientAPI(t, "", tc.spec)
		if exit, _ := rejected.run(tc.line); exit == 0 || rejected.body != nil {
			t.Fatalf("unsafe attachment planned: %s", tc.line)
		}
	}
}
