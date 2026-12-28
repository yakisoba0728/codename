package work

import (
	"testing"
)

// Pin the externally published v1 contract independently of the CLI and verifier.
func TestOCIApprovalV1SigningInput(t *testing.T) {
	subject := OCIApprovalSubject{
		Organization: ID{1}, Registry: ID{2}, Generation: 7, Digest: Digest{3, 4, 5},
		Repository: "https://registry.example.test/team/app",
		Platforms:  []string{"linux/arm64", "linux/amd64"},
	}
	want := "codename/registry-image/v1\x00" +
		`{"Organization":"01000000-0000-0000-0000-000000000000","Registry":"02000000-0000-0000-0000-000000000000","Generation":7,` +
		`"Repository":"https://registry.example.test/team/app","Digest":[3,4,5,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0],` +
		`"Platforms":["linux/amd64","linux/arm64"]}`
	got, err := subject.SigningInput()
	if err != nil || string(got) != want || subject.Platforms[0] != "linux/arm64" {
		t.Fatalf("unexpected registry approval encoding: %q (%v)", got, err)
	}
}
