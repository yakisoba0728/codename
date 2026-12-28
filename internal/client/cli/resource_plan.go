package cli

import (
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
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
	var build func(string, int) (any, error)
	var example string
	switch id {
	case "planRegistrySet":
		f.String("image", "", s.message("Image whose registry and repository to register", "등록할 레지스트리와 저장소를 포함한 이미지"))
		f.String("pull-credential-id", "", s.message("Pull secret version ID", "가져오기용 시크릿 버전 ID"))
		f.String("push-credential-id", "", s.message("Push secret version ID", "게시용 시크릿 버전 ID"))
		build = f.registryBody
		example = "--name hello --image registry.example.test/team/hello"
	case "planPlacementGroupSet":
		f.StringSlice("server-id", nil, s.message("Docker server ID, repeat to include multiple servers", "Docker 서버 ID, 여러 서버는 반복 지정"))
		f.StringSlice("cluster-id", nil, s.message("Kubernetes cluster ID", "Kubernetes 클러스터 ID"))
		f.String("edge-server-id", "", s.message("Edge server ID", "에지 서버 ID"))
		f.String("region", "", s.message("Region name", "리전 이름"))
		build = f.groupBody
		example = "--name primary --server-id <server-id>"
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
		build = f.routeBody
		example = "--name public --app-id <app-id> --host hello.example.test --group-id <group-id>"
	}
	f.read = func(input *request) error {
		return f.readResource(input, *gen, build)
	}
	return example
}

func (f *planForm) readResource(input *request, gen int, build func(string, int) (any, error)) error {
	name, err := f.name("name")
	if err != nil {
		return err
	}
	if gen < 0 {
		return invalidOption("base-generation")
	}
	body, err := build(name, gen)
	if err != nil {
		return err
	}
	if route, ok := body.(client.RoutePlan); ok {
		if err := f.reference(input, "app", &route.Spec.ApplicationRef); err != nil {
			return err
		}
		if err := f.reference(input, "group", &route.Spec.Routing.GroupRefs[0]); err != nil {
			return err
		}
		input.prepare = func() (any, error) { return route, nil }
		return nil
	}
	return input.encodePlan(body)
}

func (f *planForm) registryBody(name string, g int) (any, error) {
	image, _ := f.GetString("image")
	ref, err := validate.RegistryImage(image)
	if err != nil {
		return nil, invalidOption("image")
	}
	pull, err := f.optionalUID("pull-credential-id")
	if err != nil {
		return nil, err
	}
	push, err := f.optionalUID("push-credential-id")
	if err != nil {
		return nil, err
	}
	return client.RegistryPlan{Name: name, BaseGeneration: g, Origin: ref.Origin, Repository: ref.Repository,
		PullCredentialRef: pull, PushCredentialRef: push}, nil
}

func (f *planForm) groupBody(name string, g int) (any, error) {
	if f.Changed("server-id") == f.Changed("cluster-id") {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	spec := client.PlacementGroupSpec{Runtime: "docker"}
	field, kind := "server-id", client.TargetRefKindServer
	if f.Changed("cluster-id") {
		field, kind = "cluster-id", client.TargetRefKindCluster
		spec.Runtime = "kubernetes"
	}
	targets, _ := f.GetStringSlice(field)
	if len(targets) == 0 || len(targets) > 100 {
		return nil, invalidOption(field)
	}
	seen := map[client.UID]bool{}
	for _, raw := range targets {
		id, err := requiredID(raw, "--"+field)
		if err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, invalidOption(field)
		}
		seen[id] = true
		spec.TargetRefs = append(spec.TargetRefs, client.TargetRef{Kind: kind, Uid: id})
	}
	if f.Changed("region") {
		region, err := f.name("region")
		if err != nil {
			return nil, err
		}
		spec.Region = &region
	}
	edge, err := f.optionalUID("edge-server-id")
	if err != nil {
		return nil, err
	}
	spec.EdgeServerRef = edge
	return client.PlacementGroupPlan{Name: name, BaseGeneration: g, Spec: spec}, nil
}

func (f *planForm) routeBody(name string, g int) (any, error) {
	host, _ := f.GetString("host")
	if !validate.ApplicationHostname(host) {
		return nil, invalidOption("host")
	}
	service, err := f.name("service")
	if err != nil {
		return nil, err
	}
	port, err := f.name("port-name")
	if err != nil {
		return nil, err
	}
	account, err := f.optionalUID("dns-provider-id")
	if err != nil {
		return nil, err
	}
	tunnel, err := f.optionalUID("tunnel-id")
	if err != nil {
		return nil, err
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
	return client.RoutePlan{Name: name, BaseGeneration: g, Spec: spec}, nil
}
