package validate

import "testing"

func TestVolumeBytes(t *testing.T) {
	for size, want := range map[string]int64{"1Mi": 1 << 20, "120Gi": 120 << 30, "8388607Ti": 8388607 << 40, "8388608Ti": 0, "999999999999999Mi": 0, "-1Gi": 0, "+1Mi": 0, "01Gi": 0, "1GB": 0, "0Gi": 0, "1": 0} {
		if got := VolumeBytes(size); got != want {
			t.Errorf("%s = %d, want %d", size, got, want)
		}
	}
}
