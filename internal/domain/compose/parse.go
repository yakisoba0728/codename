package compose

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// MaxSourceBytes bounds one Compose file.
	MaxSourceBytes = 256 << 10
	maxServices    = 64
)

// Options are the interpolation inputs. DotEnv is the explicitly submitted
// .env file (see ReadEnvFile), Provided are plain values Codename supplies,
// and Secrets maps a variable name to its SecretRef.
type Options struct {
	DotEnv   []EnvVar
	Provided map[string]string
	Secrets  map[string]string
}

var (
	serviceName  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	resourceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	projectName  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	allowedTags  = []string{"!!str", "!!int", "!!float", "!!bool", "!!null", "!!map", "!!seq"}
)

type entry struct {
	key   string
	value *yaml.Node
	path  string
}

// pendingRef is a name that must resolve once the whole document is read.
type pendingRef struct {
	kind, name, path string
}

type parser struct {
	vars     Variables
	problems Problems
	subs     []Substitution
	refs     []pendingRef
}

// Parse reads one Compose file, interpolates it, and normalizes the supported
// subset. It reads no files: referenced paths are only checked lexically here
// and opened later by CheckFiles. The project is nil when any problem is an error.
func Parse(src []byte, opts Options) (*Project, Problems) {
	var p parser
	if len(src) > MaxSourceBytes {
		p.problems.reject("", RuleSize)
		return nil, p.problems
	}
	root, rule := decodeSingle(src)
	if rule != "" {
		p.problems.reject("", rule)
		return nil, p.problems
	}
	if checkYAML(root, "", &p.problems); p.problems.HasErrors() {
		return nil, p.problems
	}
	p.vars = NewVariables(opts.DotEnv, opts.Provided, opts.Secrets)
	project := p.project(root)
	if p.problems.HasErrors() {
		return nil, p.problems
	}
	project.Substitutions = p.subs
	return project, p.problems
}

func decodeSingle(src []byte) (*yaml.Node, Rule) {
	decoder := yaml.NewDecoder(bytes.NewReader(src))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 {
		return nil, RuleSyntax
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, RuleYAMLFeature
	}
	return doc.Content[0], ""
}

// checkYAML rejects duplicate keys and YAML features that make one document
// mean more than it shows: anchors, aliases, merge keys and custom tags.
func checkYAML(node *yaml.Node, path string, problems *Problems) {
	if node.Anchor != "" || node.Kind == yaml.AliasNode || !slices.Contains(allowedTags, node.ShortTag()) {
		problems.reject(path, RuleYAMLFeature)
		return
	}
	switch node.Kind {
	case yaml.MappingNode:
		seen := make(map[string]bool, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			at := child(path, key.Value)
			if key.Kind != yaml.ScalarNode || key.Anchor != "" || key.ShortTag() != "!!str" && key.ShortTag() != "!!int" {
				problems.reject(at, RuleYAMLFeature)
				continue
			}
			if seen[key.Value] {
				problems.reject(at, RuleDuplicateKey)
				continue
			}
			seen[key.Value] = true
			checkYAML(node.Content[i+1], at, problems)
		}
	case yaml.SequenceNode:
		for i, item := range node.Content {
			checkYAML(item, child(path, strconv.Itoa(i)), problems)
		}
	case yaml.DocumentNode, yaml.ScalarNode, yaml.AliasNode:
	}
}

func (p *parser) project(root *yaml.Node) *Project {
	project := &Project{}
	var services *yaml.Node
	for _, e := range p.mapping(root, "") {
		switch {
		case e.key == "services":
			services = e.value
		case e.key == "volumes":
			project.Volumes = p.declarations(e.value, e.path)
		case e.key == "networks":
			project.Networks = p.declarations(e.value, e.path)
		case e.key == "name":
			if name, ok := p.str(e.value, e.path); ok && !projectName.MatchString(name) {
				p.problems.reject(e.path, RuleInvalidValue)
			} else {
				project.Name = name
			}
		case e.key == "version", strings.HasPrefix(e.key, "x-"):
			// version is obsolete in Compose; extensions are inert metadata.
		default:
			p.problems.reject(e.path, RuleUnknownKey)
		}
	}
	entries := p.mapping(services, "/services")
	if len(entries) == 0 || len(entries) > maxServices {
		p.problems.reject("/services", RuleInvalidValue)
	}
	for _, e := range entries {
		project.Services = append(project.Services, p.service(e))
	}
	slices.SortFunc(project.Services, func(a, b Service) int { return strings.Compare(a.Name, b.Name) })
	p.resolve(project)
	return project
}

// declarations reads top-level volumes or networks. Only stack-owned entries
// with the default driver are allowed.
func (p *parser) declarations(node *yaml.Node, path string) []string {
	var names []string
	for _, e := range p.mapping(node, path) {
		if !resourceName.MatchString(e.key) {
			p.problems.reject(e.path, RuleInvalidValue)
			continue
		}
		names = append(names, e.key)
		if isNull(e.value) {
			continue
		}
		for _, option := range p.mapping(e.value, e.path) {
			switch option.key {
			case "external", "driver", "driver_opts", "name":
				p.problems.reject(option.path, RuleExternal)
			default:
				p.problems.reject(option.path, RuleUnknownKey)
			}
		}
	}
	slices.Sort(names)
	return names
}

// resolve checks every name a service used against the whole document.
func (p *parser) resolve(project *Project) {
	services := make(map[string]*Service, len(project.Services))
	for i := range project.Services {
		services[project.Services[i].Name] = &project.Services[i]
	}
	for _, ref := range p.refs {
		var ok bool
		switch ref.kind {
		case "volume":
			ok = slices.Contains(project.Volumes, ref.name)
		case "network":
			ok = slices.Contains(project.Networks, ref.name) || ref.name == "default" && project.Networks == nil
		case "service":
			ok = services[ref.name] != nil
		}
		if !ok {
			p.problems.reject(ref.path, RuleReference)
		}
	}
	if p.problems.HasErrors() {
		return
	}
	for _, service := range project.Services {
		if dependsOnItself(services, service.Name, service.Name, map[string]bool{}) {
			p.problems.reject(child(child("/services", service.Name), "depends_on"), RuleReference)
		}
	}
}

func dependsOnItself(services map[string]*Service, start, current string, seen map[string]bool) bool {
	if seen[current] {
		return false
	}
	seen[current] = true
	for _, dependency := range services[current].DependsOn {
		if dependency.Service == start || dependsOnItself(services, start, dependency.Service, seen) {
			return true
		}
	}
	return false
}

// mapping returns the entries of a mapping node; null reads as empty.
func (p *parser) mapping(node *yaml.Node, path string) []entry {
	if node == nil || isNull(node) {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		p.problems.reject(path, RuleInvalidValue)
		return nil
	}
	entries := make([]entry, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		entries = append(entries, entry{key: key, value: node.Content[i+1], path: child(path, key)})
	}
	return entries
}

// sequence returns the items of a sequence node with their pointers.
func (p *parser) sequence(node *yaml.Node, path string) []entry {
	if node.Kind != yaml.SequenceNode {
		p.problems.reject(path, RuleInvalidValue)
		return nil
	}
	items := make([]entry, 0, len(node.Content))
	for i, item := range node.Content {
		items = append(items, entry{value: item, path: child(path, strconv.Itoa(i))})
	}
	return items
}

// str reads a scalar and interpolates it. Secrets are refused here: the only
// place a secret may appear is a whole environment value (see envValue).
func (p *parser) str(node *yaml.Node, path string) (string, bool) {
	if node.Kind != yaml.ScalarNode || isNull(node) {
		p.problems.reject(path, RuleInvalidValue)
		return "", false
	}
	if !strings.Contains(node.Value, "$") {
		return node.Value, true
	}
	value, refs, err := Interpolate(node.Value, p.vars)
	if err != nil {
		p.problems.reject(path, RuleVariable)
		return "", false
	}
	if slices.ContainsFunc(refs, func(ref Reference) bool { return ref.Source == SourceSecret }) {
		p.problems.reject(path, RuleSecretPlacement)
		return "", false
	}
	p.subs = append(p.subs, Substitution{Path: path, Original: node.Value, Rendered: value, Variables: refs})
	return value, true
}

// strings reads a sequence of scalars as a non-nil slice.
func (p *parser) strings(node *yaml.Node, path string) ([]string, bool) {
	items := p.sequence(node, path)
	values := make([]string, 0, len(items))
	ok := node.Kind == yaml.SequenceNode
	for _, item := range items {
		value, valid := p.str(item.value, item.path)
		values = append(values, value)
		ok = ok && valid
	}
	return values, ok
}

// stringOrList accepts one scalar or a sequence of scalars.
func (p *parser) stringOrList(node *yaml.Node, path string) []entry {
	if node.Kind == yaml.ScalarNode {
		return []entry{{value: node, path: path}}
	}
	return p.sequence(node, path)
}

func (p *parser) boolean(node *yaml.Node, path string) bool {
	value, ok := p.str(node, path)
	if !ok {
		return false
	}
	if value != "true" && value != "false" {
		p.problems.reject(path, RuleInvalidValue)
	}
	return value == "true"
}

func isNull(node *yaml.Node) bool { return node.Kind == yaml.ScalarNode && node.ShortTag() == "!!null" }
