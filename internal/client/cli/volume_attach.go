package cli

import (
	"context"
	"slices"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

type volumeAttachment struct {
	app, claim client.UID
	name, path string
	generation int
}

func (s *session) attachVolumeOptions(cmd *cobra.Command, f *planForm) {
	cmd.Long = s.message("NAME is the existing application. Add a writable mount without replacing any claim. For recovery, complete and verify the node restore before applying this change. Submit a new revision and deploy it after review.",
		"NAME은 기존 앱입니다. 기존 마운트를 유지하며 쓰기 마운트 하나를 추가합니다. 복구 시 노드 복원과 검증을 먼저 완료하세요. 검토 후 새 리비전을 제출하고 배포합니다.")
	f.Var(new(singleSelector), "app-id", s.message("Application ID, otherwise resolve NAME", "앱 ID, 생략하면 이름으로 조회"))
	f.Var(new(singleSelector), "claim-id", s.message("Unused claim ID on the same server", "같은 서버의 미사용 볼륨 요청 ID"))
	f.Var(new(singleSelector), "mount-path", s.message("New absolute mount path inside the container", "컨테이너 내 새 절대 마운트 경로"))
	gen := f.Int("base-generation", 0, s.message("Reviewed application generation", "검토한 앱의 세대 번호"))
	f.read = func(input *request) error {
		name, err := f.name("name")
		if err != nil {
			return err
		}
		claim, err := f.uid("claim-id")
		if err != nil {
			return err
		}
		path, _ := f.GetString("mount-path")
		if !validate.ValidMountPath(path) {
			return invalidOption("mount-path")
		}
		if *gen < 1 {
			return invalidOption("base-generation")
		}
		attachment := volumeAttachment{name: name, claim: claim, path: path, generation: *gen}
		if f.Changed("app-id") {
			attachment.app, err = f.uid("app-id")
			if err != nil {
				return err
			}
		} else {
			input.names = append(input.names, namedReference{"app", name, &attachment.app})
		}
		input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
			return attachment.plan(ctx, workloadLookup{api, ids, s.language, guard})
		}
		return nil
	}
}

func (a volumeAttachment) plan(ctx context.Context, l workloadLookup) (client.SpecPlan, error) {
	var plan client.SpecPlan
	app, err := l.linkApp(ctx, a.app)
	if err != nil {
		return plan, err
	}
	if app.Metadata.Name != a.name || app.Metadata.Generation != int64(a.generation) {
		return plan, issue(errcode.PLAN003, "", "--base-generation")
	}
	if len(app.Spec.Services) != 1 || len(app.Spec.Placements) != 1 {
		return plan, invalidOption("app-id")
	}
	p := app.Spec.Placements[0]
	svc, ok := app.Spec.Services[p.Service]
	if !ok || !attachableWriter(p, svc) {
		return plan, invalidOption("app-id")
	}
	mounts := slices.Clone(*svc.Volumes)
	for _, m := range mounts {
		if m.ClaimRef == a.claim {
			return plan, invalidOption("claim-id")
		}
		if validate.MountPathsOverlap(m.MountPath, a.path) {
			return plan, invalidOption("mount-path")
		}
	}
	claim, err := l.volume(ctx, a.claim)
	if err != nil {
		return plan, err
	}
	if *p.Scheduling.ServerRef != claim.Spec.ServerRef {
		return plan, invalidOption("claim-id")
	}
	if err = l.dockerServer(ctx, p.GroupRef, claim.Spec.ServerRef); err != nil {
		return plan, err
	}
	mounts = append(mounts, client.VolumeMount{ClaimRef: a.claim, MountPath: a.path})
	svc.Volumes = &mounts
	app.Spec.Services[p.Service] = svc
	err = addApplicationDocument(&plan, a.name, a.generation, app.Spec)
	return plan, err
}

// Attach only to an existing single writer. Adding a first mount to a
// replicated application would silently change its rollout and availability.
func attachableWriter(p client.Placement, svc client.ApplicationService) bool {
	if p.Replicas != 1 || p.Scheduling == nil || p.Scheduling.ServerRef == nil || p.Scheduling.Require != nil ||
		svc.Availability != "stateful" && svc.Availability != "singleton" || svc.Volumes == nil ||
		len(*svc.Volumes) == 0 || len(*svc.Volumes) >= 16 || svc.SecretDelivery != nil {
		return false
	}
	if svc.Env != nil {
		for _, value := range *svc.Env {
			if _, err := value.AsEnvValue0(); err != nil {
				return false
			}
		}
	}
	return true
}
