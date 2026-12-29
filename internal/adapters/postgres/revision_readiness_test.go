package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestRevisionReadinessFromDeclaredAndStoredService(t *testing.T) {
	const input = `{"ports":[{"name":"http","port":8080,"protocol":"http"}],"probes":{"readiness":{"httpGet":{"path":"/status/ready"},"timeout":3,"interval":10}}}`
	var declared specService
	if err := json.Unmarshal([]byte(input), &declared); err != nil {
		t.Fatal(err)
	}
	want := work.HTTPReadiness{Path: "/status/ready", IntervalSeconds: 10, TimeoutSeconds: 3}
	if got, err := declared.readiness(); err != nil || got != want {
		t.Fatalf("declaration check = %+v, %v", got, err)
	}
	if got, err := revisionHTTPReadiness([]byte(input)); err != nil || got != want {
		t.Fatalf("immutable check = %+v, %v", got, err)
	}
	if got, err := revisionHTTPReadiness(nil); err != nil || got != (work.HTTPReadiness{}) {
		t.Fatal("changed a service without an explicit probe")
	}
	for _, pair := range [][2]string{
		{`"httpGet"`, `"tcp"`}, {`"readiness"`, `"startup"`}, {`"readiness"`, `"liveness":{},"readiness"`},
		{`"protocol":"http"`, `"protocol":"tcp"`}, {`"port":8080`, `"port":0`}, {`"port":8080`, `"port":65536`},
		{`"ports":[`, `"ports":[{"name":"other","port":8081,"protocol":"http"},`},
		{`"timeout":3`, `"timeout":0`}, {`"timeout":3`, `"timeout":61`}, {`"interval":10`, `"interval":301`},
		{`"interval":10`, `"interval":-1`}, {`"/status/ready"`, `"/status/../ready"`}, {`"/status/ready"`, `"/ready?debug"`},
	} {
		bad := strings.Replace(input, pair[0], pair[1], 1)
		if _, err := revisionHTTPReadiness([]byte(bad)); !errors.Is(err, errcode.WORK001) {
			t.Fatalf("unsupported readiness %q: %v", bad, err)
		}
	}
}
