package bootstrap

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStartOperatorMetricsEmptyAddressStartsNothing(t *testing.T) {
	metrics, err := startOperatorMetrics(t.Context(), "worker", "")
	if metrics != nil || err != nil {
		t.Fatalf("empty address = %v, %v", metrics, err)
	}
	metrics.Close()
}

func TestStartOperatorMetricsAcceptsLoopbackOnly(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		metrics, err := startOperatorMetrics(t.Context(), "gateway", address)
		if err != nil {
			t.Skipf("%s unavailable: %v", address, err)
		}
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+metrics.Address+"/metrics", nil)
		response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `codename_build_info{go_version="`) ||
			!strings.Contains(string(body), `role="gateway"`) {
			t.Fatalf("%s: %d %s", address, response.StatusCode, body)
		}
		metrics.Close()
	}
	for _, address := range []string{"0.0.0.0:9464", "10.0.0.5:9464", "localhost:9464", "[::]:9464", "127.0.0.1"} {
		if metrics, err := startOperatorMetrics(t.Context(), "api", address); metrics != nil || !errors.Is(err, errProductConfig) {
			t.Fatalf("%q = %v, %v", address, metrics, err)
		}
	}
}

func TestProductConfigMetricsAddressIsOptional(t *testing.T) {
	for raw, want := range map[string]string{
		`{"Installation":"00000000-0000-4000-8000-000000000001"}`:                               "",
		`{"Installation":"00000000-0000-4000-8000-000000000001","MetricsAddress":"[::1]:9464"}`: "[::1]:9464",
	} {
		var config productConfig
		if err := json.Unmarshal([]byte(raw), &config, json.RejectUnknownMembers(true)); err != nil || config.MetricsAddress != want {
			t.Fatalf("%s: %q, %v", raw, config.MetricsAddress, err)
		}
	}
}
