package bootstrap

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/lifecycle"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

type previewSigner struct {
	cfg     previewaccess.Scope
	key     previewaccess.SigningKey
	review  func(context.Context, previewaccess.Scope, work.ID, postgres.VerifyPreviewBackend) (previewaccess.State, previewaccess.Ticket, error)
	publish func(string) error
	serial  chan struct{}
}

func startPreviewSigner(ctx context.Context, cfg previewAccessConfig, store *postgres.Store) ([]*cpipc.Server, error) {
	key, err := readSigningKey(cfg.SeedFile)
	if err != nil {
		return nil, err
	}
	workKey, err := readSigningKey(os.Getenv("CODENAME_WORK_SIGNING_SEED_FILE"))
	pub := key.PublicKey()
	if err != nil || workKey.PublicKey() == pub || hex.EncodeToString(pub[:]) != cfg.PublicKey {
		return nil, cpipc.ErrConfig
	}
	if err := checkPreviewStatePath(cfg.StateFile); err != nil {
		return nil, err
	}
	service := &previewSigner{cfg: cfg.Scope, key: key, review: store.ReviewPreviewAccess,
		publish: func(encoded string) error { return publishPreviewState(cfg.StateFile, encoded) }, serial: make(chan struct{}, 1)}
	ipc, err := cpipc.StartPreviewSigner(ctx, cfg.endpoint(), service.issue)
	if err != nil {
		return nil, err
	}
	return []*cpipc.Server{ipc, lifecycle.Start(func() error { return service.refresh(ctx) })}, nil
}

func (s *previewSigner) refresh(ctx context.Context) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	failing := false
	for {
		_, err := s.update(ctx, work.ID{})
		if err != nil && !failing && ctx.Err() == nil {
			slog.WarnContext(ctx, "preview state unavailable, access expires at the previous deadline", "organization", s.cfg.Organization.String())
		}
		failing = err != nil
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *previewSigner) issue(ctx context.Context, org, id work.ID) (string, error) {
	if org != s.cfg.Organization || id == (work.ID{}) {
		return "", cpipc.ErrDenied
	}
	signed, err := s.update(ctx, id)
	if err != nil {
		return "", cpipc.ErrDenied
	}
	return signed, nil
}

func (s *previewSigner) update(parent context.Context, id work.ID) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case s.serial <- struct{}{}:
	}
	defer func() { <-s.serial }()
	state, ticket, err := s.review(ctx, s.cfg, id, verifyPreviewBackend)
	if err != nil {
		return "", err
	}
	now := time.Now()
	if state.Scope != s.cfg || state.Issued > now.Add(5*time.Second).UnixMicro() || !state.Deadline(now).After(now) {
		return "", previewaccess.ErrDenied
	}
	encoded, err := previewaccess.SignState(state, s.key)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Publish the new allowlist and any withdrawals before exposing a code.
	if err := s.publish(encoded); err != nil {
		return "", err
	}
	if id == (work.ID{}) {
		return "", nil
	}
	now = time.Now()
	if _, allowed := state.Allows(ticket, now); !allowed || ticket.ID != id || ticket.ExchangeBefore <= now.UnixMicro() ||
		ticket.Issued <= now.Add(-previewaccess.ExchangeTTL).UnixMicro() {
		return "", previewaccess.ErrDenied
	}
	return previewaccess.SignTicket(ticket, s.key)
}

// A plain address from the database is insufficient. Select the port from the
// latest authenticated report, then apply all existing route workload checks.
func verifyPreviewBackend(proof postgres.RouteBackendReview, bind work.RouteBackendBinding, ip netip.Addr, now time.Time) (netip.AddrPort, error) {
	report, seen, _, _ := latestTransitionReport(postgres.TransitionReview{Node: proof.Node, Floor: proof.Floor, Reports: proof.Reports,
		Evidence: ports.TransitionAdoptionEvidence{Agent: proof.Agent, Session: proof.Session, Journal: proof.Journal,
			TransitionAdoptionRequest: ports.TransitionAdoptionRequest{Resource: proof.Service}}}, now)
	if !seen.DockerServing || len(report.GetResources()) != 1 {
		return netip.AddrPort{}, errcode.RUN002
	}
	var address netip.AddrPort
	for _, instance := range report.GetResources()[0].GetDockerServingRevisions() {
		if instance.RevisionId != bind.Revision.String() || instance.PlacementId != bind.Placement.String() || instance.Slot != proof.Slot {
			continue
		}
		next, err := netip.ParseAddrPort(instance.PrivateUplink)
		if err != nil || address.IsValid() || next.Addr() != ip || next.Port() == 0 {
			return netip.AddrPort{}, errcode.RUN002
		}
		address = next
	}
	if !address.IsValid() {
		return netip.AddrPort{}, errcode.RUN002
	}
	endpoint := work.ApprovedEndpoint{Host: ip.String(), Port: address.Port(), Binding: bind, Health: proof.Placed.Readiness.EdgeHealth()}
	if instance, _ := matchRouteWorkload(proof, endpoint, now); instance == nil {
		return netip.AddrPort{}, errcode.RUN002
	}
	return address, nil
}
