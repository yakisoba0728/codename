package cli

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) firstRunStatusCommand(ctx context.Context) *cobra.Command {
	var in firstRunOptions
	cmd := &cobra.Command{
		Use: "status", Short: s.message("Read the current first deployment and identify the next step", "첫 배포 상태와 다음 단계 조회"),
		Example: "  codename first-run status --context team -o json",
	}
	s.helloFlags(cmd, &in, false)
	s.bindFirstRun(ctx, cmd, &in, (*firstRun).status)
	return cmd
}

func (w *firstRun) status(ctx context.Context, in firstRunOptions) error {
	if !nonzeroID(w.environment) {
		w.next("profile", "Run codename first-run to select a project and environment.", "codename first-run으로 프로젝트와 환경을 선택하세요.")
		return nil
	}
	h, err := w.readHello(ctx, in)
	if err != nil {
		return err
	}
	if nonzeroID(h.app.Metadata.Uid) {
		if err := w.observe(ctx, h.app); err != nil {
			return err
		}
	}
	switch {
	case !nonzeroID(h.server.Metadata.Uid):
		w.next("join", "Start a new workload with codename first-run join --help.", "codename first-run join --help에서 새 워크로드 등록 방법을 확인하세요.")
	case h.server.Status.Phase != client.CommonPhaseReady:
		w.next("connect", "Check codename-agent status on the node. If awaiting approval, verify its fingerprint with codename first-run approve. Then start the agent.",
			"노드에서 codename-agent status를 확인하세요. 승인 대기 중이면 codename first-run approve로 지문을 대조한 후 에이전트를 시작하세요.")
	case !nonzeroID(h.app.Metadata.Uid):
		w.next("prepare", "Run codename first-run hello. Supply --image for a new registry.", "codename first-run hello를 실행하세요. 새 레지스트리에는 --image를 지정하세요.")
	default:
		w.helloNext()
	}
	return nil
}

func (w *firstRun) helloNext() {
	switch {
	case w.summary.ReleasePhase == "":
		w.next("sign", "Register the CI public key separately. Publish the approval for the manifest, then run codename first-run hello --digest \"$IMAGE_DIGEST\".",
			"CI 공개 키를 별도로 등록하세요. 매니페스트의 승인 산출물을 게시한 뒤 codename first-run hello --digest \"$IMAGE_DIGEST\"를 실행하세요.")
	case w.helloReady():
		w.next("ready", "Hello is serving one replica. Review activeRevision, digest and rollbackRevision before the next change.",
			"Hello 복제본 1개가 준비됐습니다. 다음 변경 전에 activeRevision, digest와 rollbackRevision을 확인하세요.")
	default:
		w.next("verify", "Check codename app status hello and codename release list hello before any new change.",
			"새 변경을 하기 전에 codename app status hello와 codename release list hello를 확인하세요.")
	}
}

func (w *firstRun) rolling() bool {
	s := w.summary
	return s.Phase == "Progressing" || s.ReleasePhase == "Progressing" || s.ReleasePhase == "Pending"
}

func (w *firstRun) helloReady() bool {
	s := w.summary
	return s.ServerPhase == "Ready" && s.Phase == "Ready" && s.ReleasePhase == "Ready" &&
		s.ReadyReplicas != nil && *s.ReadyReplicas == 1 && s.ActiveRevision != "" && s.Digest != ""
}

// A revision and its immutable artifact identify the live image. Tags in the
// application declaration and the newest requested release do not.
func (w *firstRun) observe(ctx context.Context, app client.Application) error {
	w.summary.ReadyReplicas = nil
	w.summary.ReleasePhase, w.summary.ActiveRevision, w.summary.RollbackRevision, w.summary.Digest = "", "", "", ""
	if app.Status == nil || !app.Status.Phase.Valid() {
		return issue(errcode.PLATFORM001, "response", "")
	}
	w.summary.Phase = string(app.Status.Phase)
	if services := app.Status.Services; services != nil && len(*services) > 0 {
		if len(*services) != 1 || (*services)[0].Name != "web" || (*services)[0].ReadyReplicas < 0 {
			return issue(errcode.PLATFORM001, "response", "")
		}
		w.summary.ReadyReplicas = &(*services)[0].ReadyReplicas
	}
	page, err := getFirst[client.ReleasePage](ctx, w, "listRelease", append(w.ids(), app.Metadata.Uid), client.ListReleaseParams{
		PageSize: new(1), AcceptLanguage: &w.language})
	if err != nil {
		return err
	}
	if page.Items == nil || len(page.Items) > 1 || len(page.Items) == 0 && page.NextPageToken != nil {
		return issue(errcode.PLATFORM001, "response", "")
	}
	if len(page.Items) == 0 {
		return nil
	}
	return w.observeRelease(ctx, app, page.Items[0])
}

func (w *firstRun) observeRelease(ctx context.Context, app client.Application, release client.Release) error {
	id, err := resolvePlacement(nil, &app)
	if err != nil {
		return err
	}
	status := release.Status
	if release.Kind != "Release" || !w.scoped(release.Metadata) || status == nil || !status.Phase.Valid() ||
		status.Placements == nil || len(*status.Placements) != 1 || (*status.Placements)[0].PlacementRef != id {
		return issue(errcode.PLATFORM001, "response", "")
	}
	w.summary.ReleasePhase = string(status.Phase)
	state := (*status.Placements)[0]
	if state.RollbackRevision != nil {
		if !nonzeroID(*state.RollbackRevision) || state.ActiveRevision == nil || *state.RollbackRevision == *state.ActiveRevision {
			return issue(errcode.PLATFORM001, "response", "")
		}
		w.summary.RollbackRevision = state.RollbackRevision.String()
	}
	if state.ActiveRevision == nil {
		return nil
	}
	if !nonzeroID(*state.ActiveRevision) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	w.summary.ActiveRevision = state.ActiveRevision.String()
	return w.liveImage(ctx, app.Metadata.Uid, *state.ActiveRevision)
}

func (w *firstRun) liveImage(ctx context.Context, app, revision client.UID) error {
	item, err := getFirst[client.Revision](ctx, w, "getRevision", append(w.ids(), app, revision), client.GetRevisionParams{AcceptLanguage: &w.language})
	if err != nil {
		return err
	}
	if item.Kind != "Revision" || !w.scoped(item.Metadata) || item.Metadata.Uid != revision || item.Spec.ApplicationRef != app ||
		len(item.Spec.ArtifactRefs) != 1 || !nonzeroID(item.Spec.ArtifactRefs[0]) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	artifact := item.Spec.ArtifactRefs[0]
	image, err := getFirst[client.Artifact](ctx, w, "getArtifact", append(w.ids(), artifact), client.GetArtifactParams{AcceptLanguage: &w.language})
	if err != nil {
		return err
	}
	if image.Metadata.Uid != artifact || !w.validArtifact(image) || !readyArtifact(image) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	w.summary.Digest = image.Spec.Digest
	return nil
}

func (w *firstRun) refreshHello(ctx context.Context, in firstRunOptions, prev helloResources) (client.Application, error) {
	h, err := w.readHello(ctx, in)
	if err != nil {
		return h.app, err
	}
	if h.app.Metadata.Uid != prev.app.Metadata.Uid || h.group.Metadata.Uid != prev.group.Metadata.Uid ||
		h.server.Metadata.Uid != prev.server.Metadata.Uid || h.server.Status.Phase != client.CommonPhaseReady ||
		h.registry.Uid != prev.registry.Uid || *h.registry.Generation != *prev.registry.Generation {
		return h.app, issue(errcode.CLI001, "first.verify", "")
	}
	return h.app, w.observe(ctx, h.app)
}

// Successful apply and a serving, healthy replica are separate observations.
// Allow a short observation lag, then direct the operator to read-only status.
func (w *firstRun) verifyHello(ctx context.Context, in firstRunOptions, prev helloResources) error {
	for attempt := range 4 {
		if attempt > 0 && !delay(ctx, time.Second) {
			return executionError(ctx.Err())
		}
		if _, err := w.refreshHello(ctx, in, prev); err != nil {
			return err
		}
		match := in.digest != "" && w.summary.Digest == in.digest || in.rollback != "" && w.summary.ActiveRevision == in.rollback
		if match && w.helloReady() {
			return nil
		}
	}
	return issue(errcode.CLI001, "first.verify", "")
}
