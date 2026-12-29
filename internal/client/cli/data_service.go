package cli

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

const (
	databasePassword = "codename.generate-database-password"
	databaseStatus   = "codename.database-status"
)

func (s *session) addDataCommands(ctx context.Context, root *cobra.Command, groups map[string][]operation) {
	group := ensureCommand(root, "data-service")
	group.Short = s.message("Manage a private PostgreSQL application", "비공개 PostgreSQL 앱 관리")
	catalog := ensureCommand(root, "data-service catalog")
	catalog.Short = s.message("Show supported PostgreSQL images and mount path", "지원하는 PostgreSQL 이미지와 마운트 경로 보기")
	catalog.Args = noArgs
	catalog.RunE = func(*cobra.Command, []string) error {
		if err := s.setOutput(""); err != nil {
			return err
		}
		return s.writeValue(map[string]any{"engine": managedpg.PostgreSQL, "releases": managedpg.Catalog(),
			"mountPath": managedpg.MountPath, "port": managedpg.Port, "accessMode": "ReadWriteOnce"}, nil)
	}
	if op, ok := workloadOperation(groups["spec apply"], "planSpecApply"); ok {
		s.addWorkloadForm(ctx, root, op, "volume-claim create", s.message("Create a pinned single-writer claim", "서버에 고정된 단일 쓰기 볼륨 요청 생성"), s.volumeOptions(false))
		s.addWorkloadForm(ctx, root, op, "volume-claim resize", s.message("Increase a claim's declared size", "볼륨 요청 크기 늘리기"), s.volumeOptions(true))
		s.addWorkloadForm(ctx, root, op, "volume-claim attach", s.message("Add a separate mount to a pinned writer", "서버에 고정된 쓰기 앱에 별도 마운트 추가"), s.attachVolumeOptions)
		s.addWorkloadForm(ctx, root, op, "data-service bind", s.message("Review a dedicated PostgreSQL connection for one application", "앱 하나의 전용 PostgreSQL 연결 검토"), s.databaseLinkOptions(false))
		s.addWorkloadForm(ctx, root, op, "data-service unbind", s.message("Remove an application’s PostgreSQL binding", "앱의 PostgreSQL 연결 해제"), s.databaseLinkOptions(true))
		s.addWorkloadForm(ctx, root, op, "data-service create", s.message("Create a pinned PostgreSQL application", "고정된 PostgreSQL 앱 생성"), s.databaseOptions)
	}
	if op, ok := workloadOperation(groups["secret set"], "planSecretSet"); ok {
		s.addDatabasePassword(ctx, root, op)
	}
	if op, ok := workloadOperation(groups["app status"], "getApp"); ok {
		cmd := ensureCommand(root, "data-service status")
		cmd.Short = s.message("Show the PostgreSQL profile, status and references", "PostgreSQL 프로필, 상태와 참조 보기")
		cmd.Use = "status NAME"
		cmd.Args = cobra.MaximumNArgs(1)
		cmd.Annotations = map[string]string{databaseStatus: "true"}
		s.addOperationFlags(cmd, op)
		cmd.RunE = func(cmd *cobra.Command, args []string) error { return s.execute(ctx, cmd, args, op) }
	}
	s.addImageForms(ctx, root, groups, "data-service", func(*planForm) storedImage {
		return func(app *client.Application) (string, error) {
			instance, err := databaseProfile(app)
			return instance.Release.Image, err
		}
	})
}

func (s *session) volumeOptions(resize bool) workloadOptions {
	return func(cmd *cobra.Command, f *planForm) {
		f.Var(new(singleSelector), "size", s.message("Declared capacity in Mi, Gi or Ti, e.g. 20Gi", "요청 크기 (예 20Gi, 단위 Mi·Gi·Ti)"))
		cmd.Long = s.message("The claim reserves its server and ownership. Docker creates the named volume at deployment. The size is a declaration, not a filesystem quota.",
			"볼륨의 서버와 소유권을 지정합니다. Docker는 배포 시 볼륨을 만듭니다. 요청 크기는 파일 시스템의 강제 할당량이 아닙니다.")
		if resize {
			f.Var(new(singleSelector), "claim-id", s.message("Claim ID from volume-claim list", "volume-claim list에서 확인한 볼륨 요청 ID"))
			f.Int("base-generation", 0, s.message("Reviewed claim generation", "검토한 볼륨 요청 세대 번호"))
		} else {
			s.serverSelectors(f)
			cmd.Example = "  codename volume-claim create main-pg --server-name workload --size 20Gi --dry-run"
		}
		f.read = func(input *request) error {
			name, err := f.name("name")
			if err != nil {
				return err
			}
			size, _ := f.GetString("size")
			if validate.VolumeBytes(size) == 0 {
				return invalidOption("size")
			}
			if resize {
				return s.resizeVolume(f, input, name, size)
			}
			var server client.UID
			if err := f.reference(input, "server", &server); err != nil {
				return err
			}
			input.prepare = func() (any, error) { return volumePlan(name, size, server, 0) }
			return nil
		}
	}
}

func (s *session) resizeVolume(f *planForm, input *request, name, size string) error {
	id, err := f.uid("claim-id")
	if err != nil {
		return err
	}
	gen, _ := f.GetInt("base-generation")
	if gen < 1 {
		return invalidOption("base-generation")
	}
	input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
		claim, err := (workloadLookup{api, ids, s.language, guard}).volume(ctx, id)
		if err != nil {
			return nil, err
		}
		if claim.Metadata.Name != name || claim.Metadata.Generation != int64(gen) {
			return nil, issue(errcode.PLAN003, "", "--base-generation")
		}
		if validate.VolumeBytes(size) <= validate.VolumeBytes(claim.Spec.Size) {
			return nil, invalidOption("size")
		}
		return volumePlan(name, size, claim.Spec.ServerRef, gen)
	}
	return nil
}

func volumePlan(name, size string, server client.UID, gen int) (client.SpecPlan, error) {
	var document client.Declaration
	err := document.FromVolumeClaimDeclaration(client.VolumeClaimDeclaration{ApiVersion: "codename.example/v1alpha1", Kind: "VolumeClaim",
		Metadata: client.InputMetadata{Name: name}, Spec: client.VolumeClaimSpec{AccessMode: "ReadWriteOnce", ServerRef: server, Size: size}})
	if err != nil {
		return client.SpecPlan{}, issue(errcode.CLI001, "body", "")
	}
	return client.SpecPlan{Documents: []client.Declaration{document}, BaseGenerations: map[string]int{"VolumeClaim/" + name: gen}}, nil
}

func (s *session) addDatabasePassword(ctx context.Context, root *cobra.Command, op operation) {
	cmd := ensureCommand(root, "data-service password")
	cmd.Use = "password NAME"
	cmd.Short = s.message("Generate and stage an environment password", "환경 전용 비밀번호 생성 및 계획 검토")
	cmd.Long = s.message("Generate a new runtime secret for a database. Keep the reviewed plan to apply it. Existing credentials cannot be overwritten.",
		"새 런타임 비밀번호를 생성합니다. 검토한 계획을 보관해 적용하세요. 기존 자격 증명은 덮어쓸 수 없습니다.")
	cmd.Args = cobra.ExactArgs(1)
	cmd.Annotations = map[string]string{databasePassword: "true"}
	cmd.Flags().String("org-id", "", s.t("ui.organization-id"))
	cmd.Flags().Bool("dry-run", false, s.t("ui.generate-a-plan"))
	s.addConfirmationFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error { return s.execute(ctx, cmd, args, op) }
}

func databasePasswordRequest(cmd *cobra.Command, args []string, scopes map[string]string) (request, error) {
	if len(args) != 1 || !managedpg.ValidName(args[0]) {
		return request{}, usageIssue(cmd)
	}
	input, err := pathInputs(cmd, nil, []string{"org-id", "project-id", "environment-id"}, scopes)
	if err != nil {
		return request{}, err
	}
	body := client.ScopedSecretValuePlan{Key: managedpg.PasswordKey(args[0]), Purpose: "runtime", BaseGeneration: 0,
		ProjectRef: &input.ids[1], EnvironmentRef: &input.ids[2]}
	input.params, err = json.Marshal(body)
	if err != nil {
		return request{}, err
	}
	var random [32]byte
	_, _ = rand.Read(random[:])
	input.body = base64.RawURLEncoding.AppendEncode(nil, random[:])
	clear(random[:])
	return input, nil
}

func (s *session) databaseOptions(cmd *cobra.Command, f *planForm) {
	cmd.Long = s.message("Review the single-writer application using a claim and a runtime secret in the selected environment. Submit and deploy the catalog image after applying this plan.",
		"현재 환경의 볼륨과 런타임 시크릿으로 단일 쓰기 앱을 검토합니다. 계획을 적용한 뒤 카탈로그 이미지를 제출하고 배포하세요.")
	cmd.Example = "  codename data-service create main --group-name primary --volume-claim-id <claim-id> --password-secret-id <secret-id> --dry-run"
	s.groupSelectors(f)
	f.Var(new(singleSelector), "volume-claim-id", s.message("Unused ReadWriteOnce claim ID", "미사용 ReadWriteOnce 볼륨 요청 ID"))
	f.Var(new(singleSelector), "password-secret-id", s.message("Environment runtime SecretRef ID", "환경 런타임 SecretRef ID"))
	f.String("version", "18", s.message("PostgreSQL major version", "PostgreSQL 주 버전"))
	f.Var(new(singleSelector), "image", s.message("Registry mirror, host/repository@sha256:<catalog digest>", "미러 이미지 주소, 호스트/저장소@sha256:<카탈로그 다이제스트>"))
	f.read = func(input *request) error {
		name, _ := f.GetString("name")
		if !managedpg.ValidName(name) {
			return invalidOption("name")
		}
		version, _ := f.GetString("version")
		release, ok := managedpg.Lookup(version)
		if !ok {
			return invalidOption("version")
		}
		image, _ := f.GetString("image")
		if f.Changed("image") && !release.AcceptsImage(image) {
			return invalidOption("image")
		}
		claim, err := f.uid("volume-claim-id")
		if err != nil {
			return err
		}
		secret, err := f.uid("password-secret-id")
		if err != nil {
			return err
		}
		var group client.UID
		if err := f.reference(input, "group", &group); err != nil {
			return err
		}
		input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
			spec := managedpg.Spec{Engine: managedpg.PostgreSQL, Version: version, VolumeClaimRef: work.ID(claim), GroupRef: work.ID(group)}
			return (workloadLookup{api, ids, s.language, guard}).databasePlan(ctx, name, spec, secret, image)
		}
		return nil
	}
}

func (l workloadLookup) databasePlan(ctx context.Context, name string, spec managedpg.Spec, secret client.UID, image string) (client.SpecPlan, error) {
	var plan client.SpecPlan
	claim, err := l.volume(ctx, client.UID(spec.VolumeClaimRef))
	if err != nil {
		return plan, err
	}
	if err = l.dockerServer(ctx, client.UID(spec.GroupRef), claim.Spec.ServerRef); err != nil {
		return plan, err
	}
	if err = l.runtimeSecret(ctx, secret, "password-secret-id"); err != nil {
		return plan, err
	}
	volume := managedpg.Volume{AccessMode: string(claim.Spec.AccessMode), ServerRef: work.ID(claim.Spec.ServerRef)}
	raw, err := managedpg.RenderImage(name, spec, volume, work.ID(secret), image)
	var app client.ApplicationSpec
	if err != nil || json.Unmarshal(raw, &app) != nil {
		return plan, issue(errcode.PLATFORM001, "response", "")
	}
	if err := addApplicationDocument(&plan, name, 0, app); err != nil {
		return plan, err
	}
	return plan, nil
}

func databaseProfile(app *client.Application) (managedpg.Instance, error) {
	raw, err := applicationSpecJSON(app)
	if err != nil {
		return managedpg.Instance{}, err
	}
	instance, ok := managedpg.Inspect(app.Metadata.Name, raw)
	if !ok {
		return managedpg.Instance{}, issue(errcode.REQ006, "invalid", "data-service")
	}
	return instance, nil
}

func (s *session) showDatabase(data []byte, ids []client.UID, guard protector) error {
	var app client.Application
	if len(ids) != 4 || json.Unmarshal(data, &app) != nil || app.Kind != "Application" || app.Metadata.Uid != ids[3] ||
		app.Metadata.Org != ids[0] || app.Metadata.Project != ids[1] || app.Metadata.Environment != ids[2] || app.Metadata.Generation < 1 {
		return issue(errcode.PLATFORM001, "response", "")
	}
	instance, err := databaseProfile(&app)
	if err != nil {
		return err
	}
	return s.writeValue(map[string]any{"applicationRef": app.Metadata.Uid, "name": app.Metadata.Name, "generation": app.Metadata.Generation,
		"engine": instance.Engine, "version": instance.Version, "image": instance.Release.Image, "volumeClaimRef": instance.VolumeClaimRef,
		"serverRef": instance.Server, "groupRef": instance.GroupRef, "passwordSecretRef": instance.Password, "status": app.Status,
		"connectionAfterBinding": managedpg.NewConnection(work.DatabaseHost(app.Metadata.Uid.String()), instance.Password)}, guard)
}
