package cli

import (
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func (s *session) resourcePlanOptions(f *planForm, id string) string {
	f.String("name", "", s.message("Resource name", "리소스 이름"))
	switch id {
	case "planProjectCreate":
		f.read = func(input *request) error {
			name, err := f.name("name")
			if err != nil {
				return err
			}
			return input.encodePlan(client.NamedPlan{Name: name})
		}
		return "--name storefront"
	case "planEnvironmentCreate":
		protected := f.Bool("protected", true, s.message("Require protected environment approvals", "보호 환경 승인 사용"))
		f.read = func(input *request) error {
			name, err := f.name("name")
			if err != nil {
				return err
			}
			plan := client.EnvironmentPlan{Name: name}
			if f.Changed("protected") {
				plan.Protected = protected
			}
			return input.encodePlan(plan)
		}
		return "--name production"
	}
	gen := f.Int("base-generation", 0, s.message("Current generation, zero for creation", "현재 세대 번호, 새로 만들 때는 0"))
	var build func(*request, string, int) error
	var example string
	switch id {
	case "planRegistrySet":
		f.String("image", "", s.message("Image whose registry and repository to register", "등록할 레지스트리와 저장소를 포함한 이미지"))
		f.String("pull-credential-id", "", s.message("Pull secret version ID", "가져오기용 시크릿 버전 ID"))
		f.String("push-credential-id", "", s.message("Push secret version ID", "게시용 시크릿 버전 ID"))
		build = f.readRegistry
		example = "--name hello --image registry.example.test/team/hello"
	case "planPlacementGroupSet":
		s.placementOptions(f)
		build = f.readGroup
		example = "--name primary --server-name node-2 --edge-server-name edge-1"
	case "planRouteSet":
		f.String("app-id", "", s.message("Application ID", "앱 ID"))
		f.String("app-name", "", s.message("Exact application name in the selected environment", "선택한 환경의 앱 이름"))
		f.String("group-id", "", s.message("Placement group ID", "배치 그룹 ID"))
		f.String("group-name", "", s.message("Exact placement group name", "배치 그룹 이름과 정확히 일치"))
		f.String("host", "", s.message("Application hostname without a scheme", "스킴을 제외한 앱 호스트 이름"))
		f.String("service", "web", s.message("Application service name", "앱 서비스 이름"))
		f.String("port-name", "http", s.message("Service port name", "서비스 포트 이름"))
		f.String("dns-provider-id", "", s.message("Managed DNS account ID, defaults to manual DNS", "자동 DNS 계정 ID, 생략하면 수동 DNS"))
		f.String("tunnel-id", "", s.message("Tunnel ID, defaults to direct edge routing", "터널 ID, 생략하면 에지로 직접 연결"))
		build = f.readRoute
		example = "--name public --app-name hello --host hello.example.test --group-name primary"
	}
	f.read = func(input *request) error {
		name, err := f.name("name")
		if err != nil {
			return err
		}
		if *gen < 0 {
			return invalidOption("base-generation")
		}
		return build(input, name, *gen)
	}
	return example
}

func (f *planForm) readRegistry(input *request, name string, g int) error {
	image, _ := f.GetString("image")
	ref, err := validate.RegistryImage(image)
	if err != nil {
		return invalidOption("image")
	}
	pull, err := f.optionalUID("pull-credential-id")
	if err != nil {
		return err
	}
	push, err := f.optionalUID("push-credential-id")
	if err != nil {
		return err
	}
	return input.encodePlan(client.RegistryPlan{Name: name, BaseGeneration: g, Origin: ref.Origin, Repository: ref.Repository,
		PullCredentialRef: pull, PushCredentialRef: push})
}

// Keep the first selection and let pflag parse trailing options such as -o json.
// Reject the entire invocation before the command reads input or contacts the API.
type singleSelector struct {
	value   string
	invalid bool
}

func (v *singleSelector) String() string { return v.value }
func (*singleSelector) Type() string     { return "string" }
func (v *singleSelector) Set(value string) error {
	if v.invalid || v.value != "" || value == "" {
		v.invalid = true
		return nil
	}
	v.value = value
	return nil
}

func validateSelectors(cmd *cobra.Command, _ []string) error {
	var err error
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if v, ok := flag.Value.(*singleSelector); ok && v.invalid && err == nil {
			err = invalidOption(flag.Name)
		}
	})
	return err
}

func (s *session) placementOptions(f *planForm) {
	f.StringArray("server-id", nil, s.message("Docker workload server ID, repeat for multiple servers", "Docker 워크로드 서버 ID, 여러 서버는 반복 지정"))
	f.StringArray("server-name", nil, s.message("Exact Docker workload server name, repeat for multiple servers instead of using --server-id", "Docker 워크로드 서버 이름과 정확히 일치, --server-id 대신 여러 번 지정 가능"))
	f.StringArray("cluster-id", nil, s.message("Kubernetes cluster ID, incompatible with Docker server and edge options", "Kubernetes 클러스터 ID, Docker 서버 및 에지 옵션과 함께 사용할 수 없음"))
	f.Var(new(singleSelector), "edge-server-id", s.message("Docker edge server ID instead of --edge-server-name", "--edge-server-name 대신 사용할 Docker 에지 서버 ID"))
	f.Var(new(singleSelector), "edge-server-name", s.message("Exact edge server name for a Docker group", "Docker 그룹에 연결할 에지 서버 이름과 정확히 일치"))
	f.String("region", "", s.message("Region name", "리전 이름"))
}

func (f *planForm) readGroup(input *request, name string, g int) error {
	var spec client.PlacementGroupSpec
	if err := f.groupSpec(input, &spec); err != nil {
		return err
	}
	input.prepare = func() (any, error) {
		return client.PlacementGroupPlan{Name: name, BaseGeneration: g, Spec: spec}, nil
	}
	return nil
}

func (f *planForm) groupSpec(input *request, spec *client.PlacementGroupSpec) error {
	if !nonzeroID(input.ids[0]) {
		return invalidOption("org-id")
	}
	edge := f.Changed("edge-server-id") || f.Changed("edge-server-name")
	spec.Runtime = "docker"
	field, kind := "server-id", client.TargetRefKindServer
	switch {
	case f.Changed("cluster-id"):
		if f.Changed("server-id") || f.Changed("server-name") || edge {
			return issue(errcode.CLI001, "arguments", "--cluster-id")
		}
		field, kind = "cluster-id", client.TargetRefKindCluster
		spec.Runtime = "kubernetes"
	case f.Changed("server-id") == f.Changed("server-name"):
		return issue(errcode.CLI001, "ref.choice", "--server-id / --server-name")
	case f.Changed("server-name"):
		field = "server-name"
	}
	targets, err := f.groupTargets(input, field, kind)
	if err != nil {
		return err
	}
	spec.TargetRefs = targets
	if f.Changed("region") {
		region, err := f.name("region")
		if err != nil {
			return err
		}
		spec.Region = &region
	}
	if edge {
		spec.EdgeServerRef = new(client.UID)
		if err := f.reference(input, "edge-server", spec.EdgeServerRef); err != nil {
			return err
		}
		if f.Changed("edge-server-id") && !nonzeroID(*spec.EdgeServerRef) {
			return invalidOption("edge-server-id")
		}
	}
	return nil
}

func (f *planForm) groupTargets(input *request, field string, kind client.TargetRefKind) ([]client.TargetRef, error) {
	// StringSlice drops a blank flag when another occurrence has a value.
	// Preserve every occurrence, including empty entries in comma-separated lists.
	raw, _ := f.GetStringArray(field)
	values := strings.Split(strings.Join(raw, ","), ",")
	if len(values) > 100 {
		return nil, invalidOption(field)
	}
	// Allocate once so the lookup destinations stay in the final plan, in flag order.
	targets := make([]client.TargetRef, len(values))
	seen := make(map[string]bool, len(values))
	for i, value := range values {
		if seen[value] {
			return nil, invalidOption(field)
		}
		seen[value] = true
		targets[i].Kind = kind
		if field == "server-name" {
			if !resourceName.MatchString(value) {
				return nil, invalidOption(field)
			}
			input.names = append(input.names, namedReference{"server", value, &targets[i].Uid})
			continue
		}
		id, err := requiredID(value, "--"+field)
		if err != nil || !nonzeroID(id) {
			return nil, invalidOption(field)
		}
		targets[i].Uid = id
	}
	return targets, nil
}

func (f *planForm) readRoute(input *request, name string, g int) error {
	host, _ := f.GetString("host")
	if !validate.ApplicationHostname(host) {
		return invalidOption("host")
	}
	service, err := f.name("service")
	if err != nil {
		return err
	}
	port, err := f.name("port-name")
	if err != nil {
		return err
	}
	account, err := f.optionalUID("dns-provider-id")
	if err != nil {
		return err
	}
	tunnel, err := f.optionalUID("tunnel-id")
	if err != nil {
		return err
	}
	spec := client.RouteSpec{Host: host, Service: service, Port: port,
		Dns: client.RouteDNS{Mode: "manual"}, Exposure: client.RouteExposure{Mode: "edge"},
		Routing: client.RouteRouting{Mode: "single", GroupRefs: make([]client.UID, 1)},
	}
	if account != nil {
		spec.Dns = client.RouteDNS{Mode: "managed", ProviderAccountRef: account}
	}
	if tunnel != nil {
		spec.Exposure = client.RouteExposure{Mode: "tunnel", TunnelRef: tunnel}
	}
	if err := f.reference(input, "app", &spec.ApplicationRef); err != nil {
		return err
	}
	if err := f.reference(input, "group", &spec.Routing.GroupRefs[0]); err != nil {
		return err
	}
	input.prepare = func() (any, error) { return client.RoutePlan{Name: name, BaseGeneration: g, Spec: spec}, nil }
	return nil
}
