package docker

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestObserveTemplateEngineReadsOnlyVersionAndCapacity(t *testing.T) {
	for _, arch := range []string{"x86_64", "amd64", "aarch64", "arm64"} {
		info := `{"OSType":"linux","Architecture":"` + arch + `","NCPU":2,"MemTotal":2147483648,"Name":"private-host"}`
		executor := fakeExecutor(t, engineVersion(), get("/info", info))
		target, err := observeTemplateEngine(t.Context(), executor.engine)
		want := "amd64"
		if arch == "aarch64" || arch == "arm64" {
			want = "arm64"
		}
		if err != nil || target != (work.TemplateEngine{OS: "linux", Architecture: want, CPUs: 2, MemoryBytes: 2 << 30}) {
			t.Fatalf("unexpected engine observation: %+v, %v", target, err)
		}
	}
}

func TestObserveTemplateEngineRequiresLinuxAndKnownCapacity(t *testing.T) {
	for _, steps := range [][]exchange{
		{get("/version", `{"ApiVersion":"1.56","Os":"linux"}`)},
		{engineVersion(), get("/info", `{"OSType":"windows","Architecture":"amd64","NCPU":1,"MemTotal":1}`)},
		{engineVersion(), get("/info", `{"OSType":"linux","Architecture":"other","NCPU":1,"MemTotal":1}`)},
		{engineVersion(), get("/info", `{"OSType":"linux","Architecture":"amd64","NCPU":1}`)},
		{engineVersion(), get("/info", `{"OSType":"linux","Architecture":"amd64","MemTotal":1}`)},
	} {
		executor := fakeExecutor(t, steps...)
		if _, err := observeTemplateEngine(t.Context(), executor.engine); !errors.Is(err, work.ErrTemplateTarget) {
			t.Fatalf("unusable engine accepted: %v", err)
		}
	}
}
