package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

func (s *session) firstRunHelloCommand(ctx context.Context) *cobra.Command {
	var in firstRunOptions
	cmd := &cobra.Command{
		Use: "hello", Short: s.message("Prepare Hello, deploy a signed digest or restore a specific healthy revision", "Hello 준비, 서명한 다이제스트 배포 또는 지정한 정상 리비전으로 복귀"),
		Long: s.message("Use a Ready workload. Create only missing resources for a single Docker replica on port 8080 with GET /ready. Without --digest, stop before submission. Use the rollbackRevision from first-run status to restore a reviewed revision. No public route is added.",
			"Ready 워크로드에서 8080 포트와 GET /ready를 쓰는 Docker 복제본 한 개를 준비합니다. 없는 리소스만 만들고 --digest가 없으면 등록 전에 멈춥니다. 복귀 시 first-run status의 rollbackRevision을 확인하여 지정하세요. 공개 경로는 추가하지 않습니다."),
		Example: "  codename first-run hello --image registry.example.test/team/hello:v1\n  codename first-run hello --digest \"$IMAGE_DIGEST\"\n  codename first-run hello --rollback-to \"$V1_REVISION\"",
	}
	s.helloFlags(cmd, &in, true)
	cmd.Flags().StringVar(&in.digest, "digest", "", s.message("CI-approved linux/amd64 manifest digest, including sha256:", "CI가 승인한 linux/amd64 매니페스트 다이제스트 (sha256: 포함)"))
	cmd.Flags().StringVar(&in.rollback, "rollback-to", "", s.message("Exact previous healthy revision ID", "직전 정상 리비전의 정확한 ID"))
	s.bindFirstRun(ctx, cmd, &in, (*firstRun).hello)
	return cmd
}

func (s *session) helloFlags(cmd *cobra.Command, in *firstRunOptions, allowImage bool) {
	s.firstRunServerFlag(cmd, in)
	s.firstRunRegistryFlags(cmd, in, allowImage)
	cmd.Flags().StringVar(&in.group, "group-name", "primary", s.message("Single-server Docker placement group", "단일 서버 Docker 배치 그룹"))
}

type helloResources struct {
	server   client.Server
	registry client.RegistrySummary
	group    client.PlacementGroup
	app      client.Application
}

func (in firstRunOptions) checkHello(cmd *cobra.Command) error {
	if cmd.Flags().Changed("rollback-to") {
		if cmd.Flags().Changed("digest") || cmd.Flags().Changed("image") {
			return usageIssue(cmd)
		}
		_, err := requiredID(in.rollback, "--rollback-to")
		return err
	}
	if cmd.Flags().Changed("digest") && !validPlanETag(digestETag(in.digest)) {
		return invalidOption("digest")
	}
	return nil
}

func (w *firstRun) hello(ctx context.Context, in firstRunOptions) error {
	h, err := w.readHello(ctx, in)
	if err != nil {
		return err
	}
	if w.summary.ServerPhase != string(client.CommonPhaseReady) {
		return issue(errcode.AGENT001, "first.ready", "--server-name")
	}
	if in.rollback == "" {
		if err := w.prepareHello(ctx, in, &h); err != nil {
			return err
		}
	}
	if !nonzeroID(h.app.Metadata.Uid) {
		return issue(errcode.RES001, "first.hello", "")
	}
	if err := w.observe(ctx, h.app); err != nil {
		return err
	}
	switch {
	case in.rollback != "" && in.rollback != w.summary.ActiveRevision:
		err = w.restoreHello(ctx, in, h)
	case in.digest != "" && in.digest != w.summary.Digest:
		err = w.deployHello(ctx, in, h)
	}
	if err != nil {
		return err
	}
	w.helloNext()
	if (in.digest != "" || in.rollback != "") && w.summary.Next != "ready" {
		return issue(errcode.CLI001, "first.verify", "")
	}
	return nil
}

// Read every relevant name before creating anything. Never repurpose an app,
// silently change a group's membership, or submit to a different repository.
func (w *firstRun) readHello(ctx context.Context, in firstRunOptions) (helloResources, error) {
	var h helloResources
	var err error
	if h.registry, err = w.registry(ctx, in); err != nil {
		return h, err
	}
	if h.server, err = w.workload(ctx, in.server); err != nil {
		return h, err
	}
	if h.group, err = w.helloGroup(ctx, in.group, h.server.Metadata.Uid); err != nil {
		return h, err
	}
	h.app, err = w.helloApp(ctx, h.group.Metadata.Uid)
	return h, err
}

func (w *firstRun) helloGroup(ctx context.Context, name string, server client.UID) (client.PlacementGroup, error) {
	var group client.PlacementGroup
	ref := namedReference{kind: "group"}
	err := scanNamedPages(w.guard, func(token *string) (reply, error) {
		return ref.list(ctx, w.api, w.ids(), token, w.language)
	}, func(item client.PlacementGroup) error {
		m := item.Metadata
		if item.Kind != "PlacementGroup" || m.Org != w.org || !nonzeroID(m.Uid) || !resourceName.MatchString(m.Name) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if m.Name != name {
			return nil
		}
		if nonzeroID(group.Metadata.Uid) || !nonzeroID(server) || !reflect.DeepEqual(item.Spec, helloGroupSpec(server)) {
			return issue(errcode.RES002, "first.group", "--group-name")
		}
		group = item
		w.summary.Group = m.Uid.String()
		return nil
	})
	return group, err
}

func helloGroupSpec(server client.UID) client.PlacementGroupSpec {
	return client.PlacementGroupSpec{Runtime: "docker", TargetRefs: []client.TargetRef{{Kind: client.TargetRefKindServer, Uid: server}}}
}

func (w *firstRun) scoped(m client.EnvironmentMetadata) bool {
	return m.Org == w.org && m.Project == w.project && m.Environment == w.environment && nonzeroID(m.Uid) && m.Generation > 0
}

func (w *firstRun) helloApp(ctx context.Context, group client.UID) (client.Application, error) {
	var app client.Application
	ref := namedReference{kind: "app"}
	err := scanNamedPages(w.guard, func(token *string) (reply, error) {
		return ref.list(ctx, w.api, w.ids(), token, w.language)
	}, func(item client.Application) error {
		if item.Kind != "Application" || !w.scoped(item.Metadata) || !resourceName.MatchString(item.Metadata.Name) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if item.Metadata.Name != "hello" {
			return nil
		}
		if nonzeroID(app.Metadata.Uid) || !matchesHello(item.Spec, group, w.summary.ImageRepository) {
			return issue(errcode.RES002, "first.hello", "")
		}
		app = item
		w.summary.Application = app.Metadata.Uid.String()
		return nil
	})
	return app, err
}

func matchesHello(spec client.ApplicationSpec, group client.UID, image string) bool {
	if !nonzeroID(group) || spec.Source == nil || spec.Source.Image == nil {
		return false
	}
	ref, err := validate.RegistryImage(*spec.Source.Image)
	want, invalid := validate.RegistryImage(image)
	// The generated source union retains raw JSON after decoding. Compare
	// its wire representation, including any unknown union fields.
	got, encodeErr := json.Marshal(spec)
	template, templateErr := json.Marshal(helloSpec(*spec.Source.Image, group))
	return err == nil && invalid == nil && ref.Digest == "" && ref.Origin == want.Origin && ref.Repository == want.Repository &&
		encodeErr == nil && templateErr == nil && bytes.Equal(got, template)
}

func helloSpec(image string, group client.UID) client.ApplicationSpec {
	return client.ApplicationSpec{
		Source: &client.AppSource{Image: &image},
		Services: map[string]client.ApplicationService{"web": {
			Type: "web", Availability: "replicated", Ports: &[]client.ServicePort{{Name: "http", Port: 8080, Protocol: "http"}},
			Probes: &client.ServiceProbes{Readiness: &client.Probe{HttpGet: &client.ProbeHTTP{Path: "/ready"}, Interval: 10, Timeout: 3}},
		}},
		Placements: []client.Placement{{Name: "default", Service: "web", Replicas: 1, GroupRef: group}},
	}
}

func (w *firstRun) prepareHello(ctx context.Context, in firstRunOptions, h *helloResources) error {
	var err error
	if !nonzeroID(h.registry.Uid) {
		if h.registry, err = w.ensureRegistry(ctx, in); err != nil {
			return err
		}
	}
	if !nonzeroID(h.group.Metadata.Uid) {
		if h.group, err = w.createHelloGroup(ctx, in.group, h.server.Metadata.Uid); err != nil {
			return err
		}
	}
	if !nonzeroID(h.app.Metadata.Uid) {
		h.app, err = w.createHelloApp(ctx, first(in.image, w.summary.ImageRepository), h.group.Metadata.Uid)
	}
	return err
}

func (w *firstRun) createHelloGroup(ctx context.Context, name string, server client.UID) (client.PlacementGroup, error) {
	var doc client.Declaration
	group := client.PlacementGroupDeclaration{ApiVersion: "codename.example/v1alpha1", Kind: "PlacementGroup",
		Metadata: client.InputMetadata{Name: name}, Spec: helloGroupSpec(server)}
	if err := doc.FromPlacementGroupDeclaration(group); err != nil {
		return client.PlacementGroup{}, issue(errcode.CLI001, "arguments", "")
	}
	// The environment-scoped spec grant is necessary for subsequent use by the app.
	if err := w.createDeclaration(ctx, "PlacementGroup/"+name, doc); err != nil {
		return client.PlacementGroup{}, err
	}
	found, err := w.helloGroup(ctx, name, server)
	if err == nil && !nonzeroID(found.Metadata.Uid) {
		err = issue(errcode.RES001, "first.group", "--group-name")
	}
	return found, err
}

func (w *firstRun) createHelloApp(ctx context.Context, image string, group client.UID) (client.Application, error) {
	var doc client.Declaration
	app := client.ApplicationDeclaration{ApiVersion: "codename.example/v1alpha1", Kind: "Application",
		Metadata: client.InputMetadata{Name: "hello"}, Spec: helloSpec(image, group)}
	if err := doc.FromApplicationDeclaration(app); err != nil {
		return client.Application{}, issue(errcode.CLI001, "arguments", "")
	}
	if err := w.createDeclaration(ctx, "Application/hello", doc); err != nil {
		return client.Application{}, err
	}
	return w.helloApp(ctx, group)
}

func (w *firstRun) createDeclaration(ctx context.Context, key string, doc client.Declaration) error {
	return w.plan(ctx, "planSpecApply", w.ids(), client.SpecPlan{Documents: []client.Declaration{doc}, BaseGenerations: map[string]int{key: 0}})
}

func (w *firstRun) submitted(ctx context.Context, app client.UID, digest string) (bool, error) {
	found := false
	err := scanNamedPages(w.guard, func(token *string) (reply, error) {
		return w.read(ctx, "listArtifact", w.ids(), client.ListArtifactParams{
			PageSize: new(100), PageToken: token, ApplicationRef: &app, AcceptLanguage: &w.language})
	}, func(item client.Artifact) error {
		if !w.validArtifact(item) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if item.Spec.Digest == digest {
			if found || !readyArtifact(item) {
				return issue(errcode.RES002, "first.artifact", "")
			}
			found = true
		}
		return nil
	})
	return found, err
}

func (w *firstRun) validArtifact(item client.Artifact) bool {
	return item.Kind == "Artifact" && w.scoped(item.Metadata) && item.Metadata.Name == "hello" && validPlanETag(digestETag(item.Spec.Digest))
}

func readyArtifact(item client.Artifact) bool {
	return item.Status != nil && item.Status.Phase == client.CommonPhaseReady && slices.Contains(item.Spec.Platforms, "linux/amd64")
}

func (w *firstRun) deployHello(ctx context.Context, in firstRunOptions, h helloResources) error {
	if w.rolling() {
		return issue(errcode.CLI001, "first.verify", "")
	}
	app := h.app.Metadata
	ids := append(w.ids(), app.Uid)
	submitted, err := w.submitted(ctx, app.Uid, in.digest)
	if err != nil {
		return err
	}
	if !submitted {
		body := client.ArtifactPlan{BaseGeneration: app.Generation, RegistryRef: h.registry.Uid, Digest: in.digest}
		if err := w.plan(ctx, "planArtifactSubmit", ids, body); err != nil {
			return err
		}
		if submitted, err = w.submitted(ctx, app.Uid, in.digest); err != nil {
			return err
		}
		if !submitted {
			return issue(errcode.RES001, "first.artifact", "")
		}
	}
	active := w.summary.ActiveRevision
	current, err := w.refreshHello(ctx, in, h)
	if err != nil {
		return err
	}
	if w.rolling() || active != w.summary.ActiveRevision {
		return issue(errcode.CLI001, "first.verify", "")
	}
	deploy := client.DeployPlan{BaseGeneration: current.Metadata.Generation, Oci: &client.ArtifactDeployInput{Digest: in.digest, RegistryRef: &h.registry.Uid}}
	if err := w.plan(ctx, "planAppDeploy", ids, deploy); err != nil {
		return err
	}
	return w.verifyHello(ctx, in, h)
}

func (w *firstRun) restoreHello(ctx context.Context, in firstRunOptions, h helloResources) error {
	if w.rolling() || in.rollback != w.summary.RollbackRevision {
		return issue(errcode.CLI001, "first.rollback", "--rollback-to")
	}
	placement, err := resolvePlacement(nil, &h.app)
	if err != nil {
		return err
	}
	revision, err := requiredID(in.rollback, "--rollback-to")
	if err != nil {
		return err
	}
	body := client.RollbackPlan{BaseGeneration: h.app.Metadata.Generation, PlacementRef: placement, RevisionRef: &revision}
	if err := w.plan(ctx, "planReleaseRollback", append(w.ids(), h.app.Metadata.Uid), body); err != nil {
		return err
	}
	return w.verifyHello(ctx, in, h)
}
