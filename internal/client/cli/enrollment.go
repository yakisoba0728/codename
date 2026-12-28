package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// Keep the explicit body/proof workflow for reviewed incident handling.
// The shortcut requires independent evidence, never just the server's CSR.
type enrollmentReview struct {
	target      client.TargetRef
	fingerprint string
	csr         [sha256.Size]byte
}

func reviewedEnrollment(cmd *cobra.Command) bool {
	flags := cmd.Flags()
	return flags.Changed("target-id") || flags.Changed("target-kind") || flags.Changed("fingerprint") || flags.Changed("totp-stdin")
}

func enrollmentRequest(cmd *cobra.Command, input request) (request, error) {
	flags := cmd.Flags()
	if !nonzeroID(input.ids[0]) || !nonzeroID(input.ids[1]) {
		return request{}, issue(errcode.CLI001, "invalid", "--org-id / --enrollment-id")
	}
	for _, key := range []string{"from-stdin", "request-file", "step-up-stdin", "step-up-file"} {
		if flags.Changed(key) {
			return request{}, issue(errcode.CLI001, "arguments", "")
		}
	}
	target, _ := flags.GetString("target-id")
	id, err := requiredID(target, "--target-id")
	if err != nil {
		return request{}, err
	}
	kind, _ := flags.GetString("target-kind")
	review := &enrollmentReview{target: client.TargetRef{Kind: client.TargetRefKind(kind), Uid: id}}
	if !review.target.Kind.Valid() || !nonzeroID(id) {
		return request{}, issue(errcode.CLI001, "invalid", "--target-kind / --target-id")
	}
	review.fingerprint, _ = flags.GetString("fingerprint")
	value, ok := strings.CutPrefix(review.fingerprint, "sha256:")
	if !ok || len(value) != hex.EncodedLen(len(review.csr)) || value != strings.ToLower(value) {
		return request{}, issue(errcode.CLI001, "invalid", "--fingerprint")
	}
	if _, err := hex.Decode(review.csr[:], []byte(value)); err != nil || review.csr == [sha256.Size]byte{} {
		return request{}, issue(errcode.CLI001, "invalid", "--fingerprint")
	}
	input.enrollment = review
	input.planKey, err = idempotencyKey(cmd)
	return input, err
}

// Wire format from StepUpIntent.requestDigest. The incident UUID is zero
// because this workflow refuses any identity quarantine.
func (review enrollmentReview) intent(org, enrollment client.UID) client.StepUpIntent {
	message := append([]byte("codename/approveEnrollment/v1\x00"), enrollment[:]...)
	message = append(message, org[:]...)
	message = append(message, review.csr[:]...)
	message = append(message, make([]byte, 16)...)
	digest := sha256.Sum256(message)
	return client.StepUpIntent{Operation: client.ApproveEnrollment, OrgRef: &org, TargetRef: &enrollment,
		RequestDigest: new("sha256:" + hex.EncodeToString(digest[:]))}
}

func (review enrollmentReview) status(response reply, guard protector, id client.UID, phase client.EnrollmentStatusPhase) (client.EnrollmentStatus, error) {
	data, err := readJSON(response, guard)
	defer clear(data)
	var item client.EnrollmentStatus
	if err != nil {
		return item, err
	}
	if json.Unmarshal(data, &item) != nil || item.Generation < 1 || item.ExpiresAt.IsZero() {
		return item, issue(errcode.PLATFORM001, "response", "")
	}
	if item.Uid != id || item.Phase != phase || item.TargetRef != review.target || item.Fingerprint != review.fingerprint || item.IdentityQuarantine != nil {
		return item, issue(errcode.AGENT001, "enrollment.mismatch", "")
	}
	return item, nil
}

func (s *session) approveEnrollment(ctx context.Context, cmd *cobra.Command, api client.ClientInterface, input request, guard protector) error {
	if len(guard) == 0 || !strings.HasPrefix(guard[0], "cdn_session_") {
		return issue(errcode.AUTH001, "credential", "")
	}
	org, id := input.ids[0], input.ids[1]
	review := input.enrollment
	response, err := api.GetEnrollment(ctx, org, id, &client.GetEnrollmentParams{AcceptLanguage: &s.language})
	if err != nil {
		return executionError(err)
	}
	pending, err := review.status(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard, id, client.EnrollmentStatusPhasePending)
	if err != nil {
		return err
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	if !pending.ExpiresAt.After(now()) {
		return issue(errcode.AGENT001, "enrollment.mismatch", "")
	}
	proof, err := s.proveAction(ctx, cmd, api, review.intent(org, id), guard)
	if err != nil {
		return err
	}
	if !pending.ExpiresAt.After(now()) {
		return issue(errcode.AGENT001, "enrollment.mismatch", "")
	}
	response, err = api.ApproveEnrollment(ctx, org, id, &client.ApproveEnrollmentParams{
		AcceptLanguage: &s.language, IdempotencyKey: input.planKey, CodenameStepUp: proof,
	}, client.EnrollmentApprovalInput{BaseGeneration: pending.Generation, Fingerprint: review.fingerprint})
	if err != nil {
		return executionError(err)
	}
	guard = append(guard, proof)
	approved, err := review.status(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard, id, client.EnrollmentStatusPhaseApproved)
	if err != nil {
		return err
	}
	return s.writeValue(approved, guard)
}
