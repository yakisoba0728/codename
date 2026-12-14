package compose

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const (
	// reservedLabelPrefix is the platform's own label namespace on Docker objects.
	reservedLabelPrefix = "codename.example/"
	composeLabelPrefix  = "com.docker.compose."
	maxLabelKeyBytes    = 255
)

// deniedServiceKeys are refused with a rule that tells the operator why
// (D-025 3항, 07 §3.2). Every other key outside the allowlist is unknown.
var deniedServiceKeys = map[string]Rule{
	"build":               RuleBuild,
	"privileged":          RulePrivilege,
	"cap_add":             RulePrivilege,
	"devices":             RulePrivilege,
	"device_cgroup_rules": RulePrivilege,
	"gpus":                RulePrivilege,
	"runtime":             RulePrivilege,
	"security_opt":        RulePrivilege,
	"sysctls":             RulePrivilege,
	"userns_mode":         RulePrivilege,
	"network_mode":        RuleHostNamespace,
	"pid":                 RuleHostNamespace,
	"ipc":                 RuleHostNamespace,
	"uts":                 RuleHostNamespace,
	"cgroup":              RuleHostNamespace,
	"cgroup_parent":       RuleHostNamespace,
	"volumes_from":        RuleHostMount,
	"ports":               RuleHostPort,
}

var (
	envName      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,255}$`)
	memoryAmount = regexp.MustCompile(`^([0-9]{1,15})(b|k|kb|m|mb|g|gb)?$`)
	restartRule  = regexp.MustCompile(`^(?:no|always|unless-stopped|on-failure(?::[1-9][0-9]{0,3})?)$`)
	dependsRules = []string{"service_started", "service_healthy", "service_completed_successfully"}
)

func (p *parser) service(e entry) Service {
	service := Service{Name: e.key}
	if !serviceName.MatchString(e.key) {
		p.problems.reject(e.path, RuleInvalidValue)
	}
	hasImage := false
	for _, field := range p.mapping(e.value, e.path) {
		node, at := field.value, field.path
		switch field.key {
		case "image":
			hasImage = true
			service.Image = p.image(node, at)
		case "command":
			service.Command = p.argv(node, at)
		case "entrypoint":
			service.Entrypoint = p.argv(node, at)
		case "environment":
			service.Environment = p.environment(node, at)
		case "env_file":
			service.EnvFiles = p.envFiles(node, at)
		case "expose":
			service.Expose = p.expose(node, at)
		case "volumes":
			service.Mounts = p.mounts(node, at)
		case "networks":
			service.Networks = p.serviceNetworks(node, at)
		case "healthcheck":
			service.Healthcheck = p.healthcheck(node, at)
		case "restart":
			if value, ok := p.str(node, at); ok && !restartRule.MatchString(value) {
				p.problems.reject(at, RuleInvalidValue)
			} else {
				service.Restart = value
			}
		case "depends_on":
			service.DependsOn = p.dependsOn(e.key, node, at)
		case "labels":
			service.Labels = p.labels(node, at)
		case "deploy":
			service.Limits = p.deploy(node, at)
		default:
			if rule, denied := deniedServiceKeys[field.key]; denied {
				p.problems.reject(at, rule)
			} else if !strings.HasPrefix(field.key, "x-") {
				p.problems.reject(at, RuleUnknownKey)
			}
		}
	}
	if !hasImage {
		p.problems.reject(child(e.path, "image"), RuleImage)
	}
	return service
}

// image requires a registry-qualified reference with a tag or a digest, the
// same spelling the native application spec accepts.
func (p *parser) image(node *yaml.Node, path string) Image {
	value, ok := p.str(node, path)
	if !ok {
		return Image{}
	}
	reference, err := validate.RegistryImage(value)
	name, _, _ := strings.Cut(value, "@")
	slash := strings.IndexByte(name, '/')
	repository, tag, _ := strings.Cut(name[slash+1:], ":")
	if err != nil || tag == "" && reference.Digest == "" {
		p.problems.reject(path, RuleImage)
		return Image{}
	}
	return Image{Name: name[:slash+1] + repository, Tag: tag, Digest: reference.Digest}
}

// argv accepts only the exec form. The string form would need shell-word
// splitting whose result the operator never reviewed.
func (p *parser) argv(node *yaml.Node, path string) []string {
	if isNull(node) {
		return nil
	}
	values, _ := p.strings(node, path)
	return values
}

func (p *parser) environment(node *yaml.Node, path string) []EnvVar {
	var vars []EnvVar
	seen := map[string]bool{}
	add := func(name string, value *yaml.Node, at string) {
		switch {
		case !envName.MatchString(name):
			p.problems.reject(at, RuleInvalidValue)
		case seen[name]:
			p.problems.reject(at, RuleDuplicateKey)
		case value == nil || isNull(value):
			p.problems.reject(at, RuleHostEnv)
		default:
			seen[name] = true
			vars = append(vars, p.envValue(name, value, at))
		}
	}
	if node.Kind == yaml.MappingNode {
		for _, e := range p.mapping(node, path) {
			add(e.key, e.value, e.path)
		}
		return vars
	}
	for _, item := range p.sequence(node, path) {
		text, ok := p.literal(item.value, item.path)
		if !ok {
			continue
		}
		name, value, assigned := strings.Cut(text, "=")
		var valueNode *yaml.Node
		if assigned {
			valueNode = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
		}
		add(name, valueNode, item.path)
	}
	return vars
}

// envValue keeps a secret only as a whole value such as ${DB_PASSWORD}, so the
// rendered spec can carry the reference instead of the value.
func (p *parser) envValue(name string, node *yaml.Node, path string) EnvVar {
	secret := wholeReference(node.Value)
	if variable, ok := p.vars[secret]; ok && secret != "" && variable.Source == SourceSecret && node.Kind == yaml.ScalarNode {
		reference := Reference{Name: secret, Source: SourceSecret, Shadowed: variable.Shadowed}
		p.subs = append(p.subs, Substitution{Path: path, Original: node.Value, Redacted: true, Variables: []Reference{reference}})
		return EnvVar{Name: name, SecretRef: variable.SecretRef, Source: SourceSecret}
	}
	value, _ := p.str(node, path)
	return EnvVar{Name: name, Value: value, Source: SourceInline}
}

// wholeReference returns NAME when value is exactly $NAME or ${NAME}.
func wholeReference(value string) string {
	name, ok := strings.CutPrefix(value, "$")
	if braced, isBraced := strings.CutPrefix(name, "{"); ok && isBraced {
		name, ok = strings.CutSuffix(braced, "}")
	}
	if !ok || name == "" || !nameStart(name[0]) || strings.ContainsFunc(name, func(r rune) bool { return r > 127 || !nameChar(byte(r)) }) {
		return ""
	}
	return name
}

// literal reads a scalar before interpolation, for list syntaxes whose
// key part must not be expanded.
func (p *parser) literal(node *yaml.Node, path string) (string, bool) {
	if node.Kind != yaml.ScalarNode || isNull(node) {
		p.problems.reject(path, RuleInvalidValue)
		return "", false
	}
	return node.Value, true
}

func (p *parser) envFiles(node *yaml.Node, path string) []FileRef {
	var files []FileRef
	for _, item := range p.stringOrList(node, path) {
		value, ok := p.str(item.value, item.path)
		if !ok {
			continue
		}
		name, safe := safeRelative(value)
		if !safe {
			p.problems.reject(item.path, RuleFilePath)
			continue
		}
		files = append(files, FileRef{Path: name, Pointer: item.path})
	}
	return files
}

// safeRelative accepts a slash-separated path inside the source root. It is a
// lexical check made before any file is opened (SEC-REQ-007, F-CMP-010).
func safeRelative(name string) (string, bool) {
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	if strings.HasPrefix(name, "~") || validate.RelativePath(name) != nil {
		return "", false
	}
	return name, true
}

// expose lists container ports that routes may target. Publishing host ports is refused.
func (p *parser) expose(node *yaml.Node, path string) []uint16 {
	var ports []uint16
	for _, item := range p.sequence(node, path) {
		value, ok := p.str(item.value, item.path)
		if !ok {
			continue
		}
		port, err := validate.Port(strings.TrimSuffix(value, "/tcp"))
		if err != nil {
			p.problems.reject(item.path, RuleInvalidValue)
			continue
		}
		ports = append(ports, port)
	}
	return ports
}

func (p *parser) mounts(node *yaml.Node, path string) []Mount {
	var mounts []Mount
	for _, item := range p.sequence(node, path) {
		var mount Mount
		var ok bool
		if item.value.Kind == yaml.MappingNode {
			mount, ok = p.longMount(item.value, item.path)
		} else {
			mount, ok = p.shortMount(item.value, item.path)
		}
		if !ok {
			continue
		}
		if !runtime.ValidMountPath(mount.Target) {
			p.problems.reject(item.path, RuleMountPath)
			continue
		}
		overlaps := false
		for _, prior := range mounts {
			overlaps = overlaps || runtime.MountPathsOverlap(prior.Target, mount.Target)
		}
		if overlaps {
			p.problems.reject(item.path, RuleMountPath)
			continue
		}
		p.refs = append(p.refs, pendingRef{kind: "volume", name: mount.Volume, path: item.path})
		mounts = append(mounts, mount)
	}
	return mounts
}

// shortMount reads volume:target[:ro|rw]. A source that looks like a path is a
// host bind; a lone target is an anonymous volume the stack does not own.
func (p *parser) shortMount(node *yaml.Node, path string) (Mount, bool) {
	value, ok := p.str(node, path)
	if !ok {
		return Mount{}, false
	}
	parts := strings.Split(value, ":")
	switch {
	case len(parts) > 3:
		p.problems.reject(path, RuleInvalidValue)
	case len(parts) == 1:
		p.problems.reject(path, RuleReference)
	case strings.ContainsAny(parts[0], `/\~`) || strings.HasPrefix(parts[0], "."):
		p.problems.reject(path, RuleHostMount)
	case len(parts) == 3 && parts[2] != "ro" && parts[2] != "rw":
		p.problems.reject(path, RuleInvalidValue)
	default:
		return Mount{Volume: parts[0], Target: parts[1], ReadOnly: len(parts) == 3 && parts[2] == "ro"}, true
	}
	return Mount{}, false
}

func (p *parser) longMount(node *yaml.Node, path string) (Mount, bool) {
	var mount Mount
	ok := true
	for _, e := range p.mapping(node, path) {
		switch e.key {
		case "type":
			value, valid := p.str(e.value, e.path)
			switch {
			case !valid:
				ok = false
			case value == "bind":
				p.problems.reject(e.path, RuleHostMount)
				ok = false
			case value != "volume":
				p.problems.reject(e.path, RuleInvalidValue)
				ok = false
			}
		case "source":
			value, valid := p.str(e.value, e.path)
			mount.Volume = value
			ok = ok && valid
		case "target":
			value, valid := p.str(e.value, e.path)
			mount.Target = value
			ok = ok && valid
		case "read_only":
			mount.ReadOnly = p.boolean(e.value, e.path)
		default:
			p.problems.reject(e.path, RuleUnknownKey)
			ok = false
		}
	}
	if ok && mount.Volume == "" {
		p.problems.reject(path, RuleReference)
		ok = false
	}
	return mount, ok
}

func (p *parser) serviceNetworks(node *yaml.Node, path string) []string {
	var names []string
	add := func(name, at string) {
		p.refs = append(p.refs, pendingRef{kind: "network", name: name, path: at})
		names = append(names, name)
	}
	if node.Kind == yaml.MappingNode {
		for _, e := range p.mapping(node, path) {
			add(e.key, e.path)
			for _, option := range p.mapping(e.value, e.path) {
				p.problems.reject(option.path, RuleUnknownKey)
			}
		}
		return names
	}
	for _, item := range p.sequence(node, path) {
		if name, ok := p.str(item.value, item.path); ok {
			add(name, item.path)
		}
	}
	return names
}

func (p *parser) healthcheck(node *yaml.Node, path string) *Healthcheck {
	check := &Healthcheck{}
	durations := map[string]*time.Duration{
		"interval": &check.Interval, "timeout": &check.Timeout,
		"start_period": &check.StartPeriod, "start_interval": &check.StartInterval,
	}
	for _, e := range p.mapping(node, path) {
		switch target, isDuration := durations[e.key]; {
		case isDuration:
			value, ok := p.str(e.value, e.path)
			parsed, err := time.ParseDuration(value)
			if ok && (err != nil || parsed <= 0) {
				p.problems.reject(e.path, RuleInvalidValue)
			}
			*target = parsed
		case e.key == "test":
			check.Test = p.healthTest(e.value, e.path)
		case e.key == "retries":
			value, ok := p.str(e.value, e.path)
			retries, err := strconv.Atoi(value)
			if ok && (err != nil || retries < 1 || retries > 100) {
				p.problems.reject(e.path, RuleInvalidValue)
			}
			check.Retries = retries
		case e.key == "disable":
			check.Disable = p.boolean(e.value, e.path)
		default:
			p.problems.reject(e.path, RuleUnknownKey)
		}
	}
	if len(check.Test) == 1 && check.Test[0] == "NONE" {
		check.Disable, check.Test = true, nil
	}
	return check
}

// healthTest normalizes the string form to CMD-SHELL, which is how Compose runs it.
func (p *parser) healthTest(node *yaml.Node, path string) []string {
	if node.Kind == yaml.ScalarNode {
		value, ok := p.str(node, path)
		if !ok || strings.TrimSpace(value) == "" {
			p.problems.reject(path, RuleInvalidValue)
			return nil
		}
		return []string{"CMD-SHELL", value}
	}
	test, ok := p.strings(node, path)
	if !ok {
		return nil
	}
	if len(test) == 1 && test[0] == "NONE" || len(test) > 1 && (test[0] == "CMD" || test[0] == "CMD-SHELL") {
		return test
	}
	p.problems.reject(path, RuleInvalidValue)
	return nil
}

func (p *parser) dependsOn(self string, node *yaml.Node, path string) []Dependency {
	var dependencies []Dependency
	add := func(name, condition, at string) {
		if name == self {
			p.problems.reject(at, RuleReference)
			return
		}
		p.refs = append(p.refs, pendingRef{kind: "service", name: name, path: at})
		dependencies = append(dependencies, Dependency{Service: name, Condition: condition})
	}
	if node.Kind != yaml.MappingNode {
		for _, item := range p.sequence(node, path) {
			if name, ok := p.str(item.value, item.path); ok {
				add(name, dependsRules[0], item.path)
			}
		}
		return dependencies
	}
	for _, e := range p.mapping(node, path) {
		condition := dependsRules[0]
		for _, option := range p.mapping(e.value, e.path) {
			if option.key != "condition" {
				p.problems.reject(option.path, RuleUnknownKey)
				continue
			}
			if value, ok := p.str(option.value, option.path); ok && !slices.Contains(dependsRules, value) {
				p.problems.reject(option.path, RuleInvalidValue)
			} else {
				condition = value
			}
		}
		add(e.key, condition, e.path)
	}
	return dependencies
}

// labels keeps plain metadata. Platform and Compose namespaces are refused,
// and proxy routing labels are dropped with a warning: routes come only from
// the Route contract (F-CMP-002, SEC-REQ-016).
func (p *parser) labels(node *yaml.Node, path string) map[string]string {
	labels := map[string]string{}
	add := func(key, value, at string) {
		switch {
		case key == "" || strings.ContainsFunc(key, unicode.IsSpace) || validate.Text(key, maxLabelKeyBytes) != nil:
			p.problems.reject(at, RuleInvalidValue)
		case strings.HasPrefix(key, reservedLabelPrefix) || strings.HasPrefix(key, composeLabelPrefix):
			p.problems.reject(at, RuleReservedLabel)
		case routingLabel(key):
			p.problems.warn(at, RuleRoutingLabel)
		default:
			if _, duplicate := labels[key]; duplicate {
				p.problems.reject(at, RuleDuplicateKey)
			}
			labels[key] = value
		}
	}
	if node.Kind == yaml.MappingNode {
		for _, e := range p.mapping(node, path) {
			value, _ := p.str(e.value, e.path)
			add(e.key, value, e.path)
		}
	} else {
		for _, item := range p.sequence(node, path) {
			text, ok := p.literal(item.value, item.path)
			key, value, _ := strings.Cut(text, "=")
			if ok {
				value, _ = p.str(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}, item.path)
				add(key, value, item.path)
			}
		}
	}
	if len(labels) == 0 {
		return nil
	}
	return labels
}

func routingLabel(key string) bool {
	head := strings.ToLower(key)
	if cut := strings.IndexAny(head, "._"); cut >= 0 {
		head = head[:cut]
	}
	return head == "traefik" || head == "caddy"
}

// deploy accepts only deploy.resources.limits.{cpus,memory}.
func (p *parser) deploy(node *yaml.Node, path string) Limits {
	var limits Limits
	for _, e := range p.mapping(node, path) {
		if e.key != "resources" {
			p.problems.reject(e.path, RuleUnknownKey)
			continue
		}
		for _, resource := range p.mapping(e.value, e.path) {
			if resource.key != "limits" {
				p.problems.reject(resource.path, RuleUnknownKey)
				continue
			}
			limits = p.limits(resource.value, resource.path)
		}
	}
	return limits
}

func (p *parser) limits(node *yaml.Node, path string) Limits {
	var limits Limits
	for _, limit := range p.mapping(node, path) {
		value, ok := p.str(limit.value, limit.path)
		if !ok {
			continue
		}
		var valid bool
		switch limit.key {
		case "cpus":
			limits.NanoCPUs, valid = nanoCPUs(value)
		case "memory":
			limits.MemoryBytes, valid = memoryBytes(value)
		default:
			p.problems.reject(limit.path, RuleUnknownKey)
			continue
		}
		if !valid {
			p.problems.reject(limit.path, RuleInvalidValue)
		}
	}
	return limits
}

func nanoCPUs(value string) (int64, bool) {
	cpus, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(cpus) || cpus < 0.01 || cpus > 1024 {
		return 0, false
	}
	return int64(math.Round(cpus * 1e9)), true
}

func memoryBytes(value string) (int64, bool) {
	match := memoryAmount.FindStringSubmatch(strings.ToLower(value))
	if match == nil {
		return 0, false
	}
	amount, _ := strconv.ParseInt(match[1], 10, 64)
	shift := map[string]uint{"": 0, "b": 0, "k": 10, "kb": 10, "m": 20, "mb": 20, "g": 30, "gb": 30}[match[2]]
	if amount == 0 || amount > math.MaxInt64>>shift {
		return 0, false
	}
	return amount << shift, true
}
