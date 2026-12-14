package supply

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
)

func TestVerifiedWebhookUsesLiveHeadAndSkipsDuplicates(t *testing.T) {
	hinted, actual := strings.Repeat("1", 40), strings.Repeat("2", 40)
	payload := []byte(`{"ref":"refs/heads/main","after":"` + hinted + `","repository":{"id":7},"installation":{"id":11}}`)
	key := []byte("fixture-hook-key")
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	org, source, secret := ports.ID{1}, ports.ID{2}, ports.ID{3}
	input := ports.QueuedGitHubDelivery{
		Organization: org, Source: source, Secret: secret, Branch: "main", Repository: 7, Installation: 11,
		Delivery: ports.GitHubDelivery{DeliveryID: ports.ID{4}, Event: "push", Body: payload,
			Signature: "sha256=" + hex.EncodeToString(mac.Sum(nil))},
	}
	var calls, reads int
	worker := Webhooks{
		Secret: func(_ context.Context, gotOrg, gotSecret ports.ID) (secretvalue.Value, error) {
			if gotOrg != org || gotSecret != secret {
				t.Fatal("웹훅의 저장된 조직·키 참조가 바뀜")
			}
			return secretvalue.New(key), nil
		},
		Lookup: GitHubLookup{
			Poll: func(_ context.Context, branch GitHubBranch, _ string) (PolledHead, error) {
				reads++
				if branch.Organization != org || branch.Hook.RepositoryID != 7 || branch.Hook.Ref != "refs/heads/main" {
					t.Fatal("검증된 출처의 승인 참조가 바뀜")
				}
				return PolledHead{Commit: actual}, nil
			},
			Intake: lookupIntake{
				begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
					return ports.GitHubLookupFence{Number: 3, ExpiresAt: time.Now().Add(30 * time.Second)}, nil
				},
				complete: func(_ context.Context, got ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
					calls++
					if got.Revision.Commit != actual || got.Organization != org || got.Revision.Source != ports.SourceConnectionRef(source) ||
						got.Fence != 3 || got.Delivery != input.Delivery.DeliveryID {
						t.Fatal("웹훅 힌트를 승인하거나 범위를 바꿈")
					}
					return ports.GitHubLookupResult{Accepted: true}, nil
				},
			},
		},
	}
	for _, repeat := range []bool{false, true} {
		valid, err := worker.Verify(t.Context(), input, func(context.Context) (bool, error) { return repeat, nil })
		if err != nil || valid == repeat {
			t.Fatalf("검증 상태 %v/%v", valid, err)
		}
	}
	input.Delivery.Signature = "sha256=" + strings.Repeat("0", 64)
	valid, err := worker.Verify(t.Context(), input, func(context.Context) (bool, error) {
		t.Fatal("서명 검증 전에 중복 판정")
		return false, nil
	})
	if valid || err != nil || calls != 1 || reads != 1 {
		t.Fatalf("접수 횟수 %d, head 조회 %d, 오류 %v", calls, reads, err)
	}
}

func TestWebhookDuplicateCheckMustFinishBeforeObservation(t *testing.T) {
	key := []byte("fixture-hook-key")
	payload := []byte(`{"ref":"refs/heads/main","after":"` + strings.Repeat("1", 40) + `","repository":{"id":7},"installation":{"id":11}}`)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	input := ports.QueuedGitHubDelivery{
		Organization: ports.ID{1}, Source: ports.ID{2}, Secret: ports.ID{3}, Branch: "refs/heads/main", Repository: 7, Installation: 11,
		Delivery: ports.GitHubDelivery{DeliveryID: ports.ID{4}, Body: payload, Signature: "sha256=" + hex.EncodeToString(mac.Sum(nil))},
	}
	worker := Webhooks{
		Secret: func(context.Context, ports.ID, ports.ID) (secretvalue.Value, error) {
			return secretvalue.New(key), nil
		},
		Lookup: GitHubLookup{
			Intake: lookupIntake{begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
				t.Fatal("중복 판정 실패 후 조회 시작")
				return ports.GitHubLookupFence{}, nil
			}},
			Poll: func(context.Context, GitHubBranch, string) (PolledHead, error) {
				t.Fatal("중복 판정 실패 후 head 조회")
				return PolledHead{}, nil
			},
		},
	}
	for _, event := range []string{"ping", "push"} {
		input.Delivery.Event = event
		failed := errors.New("duplicate check failed")
		valid, err := worker.Verify(t.Context(), input, func(context.Context) (bool, error) { return false, failed })
		if valid || !errors.Is(err, failed) {
			t.Fatalf("%s 중복 판정 오류 누락: %v, %v", event, valid, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		valid, err = worker.Verify(ctx, input, func(context.Context) (bool, error) {
			cancel()
			return false, nil
		})
		cancel()
		if valid || !errors.Is(err, context.Canceled) {
			t.Fatalf("%s 중복 판정 도중 취소: %v, %v", event, valid, err)
		}
	}
}

func TestCanceledWebhookSkipsSecretAndDuplicateReads(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	worker := Webhooks{Secret: func(context.Context, ports.ID, ports.ID) (secretvalue.Value, error) {
		t.Fatal("취소된 웹훅의 비밀 조회")
		return secretvalue.Value{}, nil
	}}
	request := ports.GitHubVerification{Organization: ports.ID{1}, Secret: ports.ID{2}, Delivery: ports.GitHubDelivery{Body: []byte("fixture")}}
	if ok, err := worker.VerifyIngress(ctx, request); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("취소된 수신 검증: %v, %v", ok, err)
	}
	ok, err := worker.Verify(ctx, ports.QueuedGitHubDelivery{}, func(context.Context) (bool, error) {
		t.Fatal("취소된 웹훅의 중복 판정")
		return false, nil
	})
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("취소된 웹훅 처리: %v, %v", ok, err)
	}
}

func pullRequestBody(action string, base, head, installation int64) string {
	headRepo := "null"
	if head != 0 {
		headRepo = `{"id":` + strconv.FormatInt(head, 10) + `}`
	}
	return `{"action":"` + action + `","number":42,"pull_request":{"head":{"repo":` + headRepo + `},"base":{"repo":{"id":` +
		strconv.FormatInt(base, 10) + `}}},"repository":{"id":7},"installation":{"id":` + strconv.FormatInt(installation, 10) + `}}`
}

func TestPullRequestDeliveryIsVerifiedWithoutPreviewWork(t *testing.T) {
	key := []byte("fixture-hook-key")
	org, source := ports.ID{1}, ports.ID{2}
	for _, row := range []struct {
		name, body string
		hook       bool
		verified   bool
		calls      int
	}{
		{"same-repository", pullRequestBody("synchronize", 7, 7, 11), true, true, 1},
		{"irrelevant-action", pullRequestBody("labeled", 7, 7, 11), true, true, 0},
		{"fork", pullRequestBody("opened", 7, 8, 11), true, false, 0},
		{"deleted-head-repository", pullRequestBody("opened", 7, 0, 11), true, false, 0},
		{"other-base-repository", pullRequestBody("opened", 8, 7, 11), true, false, 0},
		{"other-installation", pullRequestBody("opened", 7, 7, 12), true, false, 0},
		{"no-consumer", pullRequestBody("opened", 7, 7, 11), false, true, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			mac := hmac.New(sha256.New, key)
			_, _ = mac.Write([]byte(row.body))
			input := ports.QueuedGitHubDelivery{
				Organization: org, Source: source, Secret: ports.ID{3}, Branch: "main", Repository: 7, Installation: 11,
				Delivery: ports.GitHubDelivery{DeliveryID: ports.ID{4}, Event: "pull_request", Body: []byte(row.body),
					Signature: "sha256=" + hex.EncodeToString(mac.Sum(nil))},
			}
			var calls int
			worker := Webhooks{Secret: func(context.Context, ports.ID, ports.ID) (secretvalue.Value, error) {
				return secretvalue.New(key), nil
			}}
			if row.hook {
				worker.PullRequests = func(_ context.Context, gotOrg ports.ID, hook domain.GitHubHook, signal domain.PullRequestSignal) error {
					calls++
					if gotOrg != org || hook.Source != ports.SourceConnectionRef(source) || signal.Number != 42 {
						t.Fatal("검증된 PR 신호의 조직·출처·번호가 바뀜")
					}
					return nil
				}
			}
			for _, repeat := range []bool{false, true} {
				valid, err := worker.Verify(t.Context(), input, func(context.Context) (bool, error) { return repeat, nil })
				if err != nil || valid != (row.verified && !repeat) || calls != row.calls {
					t.Fatalf("재전송 %v: 검증 %v/%v, 소비자 호출 %d", repeat, valid, err, calls)
				}
			}
		})
	}
}
