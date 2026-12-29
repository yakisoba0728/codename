package cli

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// This is the public operator receipt written by the agent. Never accept the
// adjacent pending.json or current.json files, which contain private material.
type returnEvidence struct {
	AgentID, TargetID                     client.UID
	EnrollmentGeneration                  client.Generation
	TrustGeneration                       uint64
	PreviousCertificate, CSRDigest, KeyID string
}

func readReturnEvidence(cmd *cobra.Command, enrollment client.UID) (*returnEvidence, error) {
	flags := cmd.Flags()
	if flags.Changed("fingerprint") {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	trust, _ := flags.GetUint64("trust-generation")
	if trust == 0 {
		return nil, issue(errcode.CLI001, "invalid", "--trust-generation")
	}
	value, err := privateInput(cmd, "return-request-file", 4096)
	if err != nil {
		return nil, err
	}
	var receipt returnEvidence
	invalid := issue(errcode.CLI001, "invalid", "--return-request-file")
	if json.Unmarshal([]byte(value), &receipt, json.RejectUnknownMembers(true)) != nil ||
		!nonzeroID(receipt.AgentID) || !nonzeroID(receipt.TargetID) || receipt.EnrollmentGeneration < 1 {
		return nil, invalid
	}
	for _, digest := range []string{receipt.PreviousCertificate, receipt.CSRDigest, receipt.KeyID} {
		if _, ok := nodeDigest(digest); !ok {
			return nil, invalid
		}
	}
	if receipt.TrustGeneration != trust || receipt.AgentID == enrollment {
		return nil, issue(errcode.AGENT001, "enrollment.return-mismatch", "")
	}
	return &receipt, nil
}

// The agent view names a server or cluster. The receipt names its placement
// target. Check both mappings before collecting a one-use code. The control
// plane validates the old certificate, key proofs and live trust generation.
func (s *session) checkReturn(ctx context.Context, api client.ClientInterface, org client.UID, review *enrollmentReview, guard protector, now time.Time) error {
	receipt := review.returning
	refused := issue(errcode.AGENT001, "enrollment.return-mismatch", "")
	response, err := api.GetAgent(ctx, org, receipt.AgentID, &client.GetAgentParams{AcceptLanguage: &s.language})
	if err != nil {
		return executionError(err)
	}
	agent, err := reviewedResource[client.Agent](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return err
	}
	if agent.Metadata.Uid != receipt.AgentID || agent.Metadata.Org != org || agent.Metadata.Generation != receipt.EnrollmentGeneration ||
		agent.Spec.TargetRef != review.target || agent.Status == nil || agent.Status.IdentityQuarantine != nil ||
		agent.Status.Phase != client.CommonPhaseUnknown || agent.Status.CertificateExpiresAt == nil ||
		agent.Status.CertificateExpiresAt.IsZero() || agent.Status.CertificateExpiresAt.After(now) {
		return refused
	}
	response, err = api.GetTarget(ctx, org, receipt.TargetID, &client.GetTargetParams{AcceptLanguage: &s.language})
	if err != nil {
		return executionError(err)
	}
	target, err := reviewedResource[client.Target](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return err
	}
	if target.Metadata.Uid != receipt.TargetID || target.Metadata.Org != org || target.Status == nil ||
		target.Status.Phase == client.CommonPhaseDecommissioned || !target.Status.Phase.Valid() || !review.matchesPlacement(target.Spec) {
		return refused
	}
	return nil
}

func (review enrollmentReview) matchesPlacement(spec client.TargetSpec) bool {
	switch review.target.Kind {
	case client.TargetRefKindServer:
		return spec.Runtime == client.RuntimeDocker && spec.ClusterRef == nil && spec.ServerRef != nil && *spec.ServerRef == review.target.Uid
	case client.TargetRefKindCluster:
		return spec.Runtime == client.RuntimeKubernetes && spec.ServerRef == nil && spec.ClusterRef != nil && *spec.ClusterRef == review.target.Uid
	}
	return false
}
