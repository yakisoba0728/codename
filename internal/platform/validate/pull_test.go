package validate

import "testing"

func TestPullHeadNumber(t *testing.T) {
	for ref, want := range map[string]int{"refs/pull/42/head": 42, "refs/pull/2147483647/head": 2147483647,
		"refs/pull/0/head": 0, "refs/pull/2147483648/head": 0, "refs/pull/02/head": 0, "refs/pull/+3/head": 0,
		"refs/pull/-3/head": 0, "refs/heads/refs/pull/9/head": 0, "refs/pull/1/merge": 0, "refs/pull/1/head/": 0, "refs/pull/1a/head": 0} {
		if n, ok := PullHeadNumber(ref); n != want || ok != (want != 0) {
			t.Errorf("%q: %d %v", ref, n, ok)
		}
	}
}
