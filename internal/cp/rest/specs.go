package rest

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/domain/plans"
	domainrouting "github.com/codename-dev/codename/internal/domain/routing"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports"
)

type declaration struct {
	APIVersion server.APIVersion    `json:"apiVersion"`
	Kind       string               `json:"kind"`
	Metadata   server.InputMetadata `json:"metadata"`
	Spec       json.RawMessage      `json:"spec"`
}

func readDeclaration(input server.Declaration) (declaration, error) {
	var doc declaration
	raw, err := input.MarshalJSON()
	if err != nil {
		return doc, errcode.REQ006
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, errcode.REQ006
	}
	return doc, nil
}

const specImageField = "/spec/source/image"

// declaredImage is an application document whose image names a registry account.
type declaredImage struct {
	key, path string
	validate.ImageReference
}

// documentsPointer is where the request body of action holds its documents.
func documentsPointer(action string) string {
	if action == "planImportBundle" {
		return "/bundle/documents/"
	}
	return "/documents/"
}

func declaredImages(pointer string, docs []declaration) []declaredImage {
	var images []declaredImage
	for i, doc := range docs {
		var spec struct{ Source struct{ Image string } }
		if doc.Kind != "Application" || json.Unmarshal(doc.Spec, &spec) != nil {
			continue
		}
		if image, err := validate.RegistryImage(spec.Source.Image); err == nil {
			images = append(images, declaredImage{key: doc.key(), path: pointer + strconv.Itoa(i) + specImageField, ImageReference: image})
		}
	}
	return images
}

func rejectedFields(issues []server.FieldIssue) error {
	paths := make([]string, 0, len(issues))
	for _, issue := range issues {
		paths = append(paths, issue.Path)
	}
	return errcode.Invalid(paths...)
}

func (doc declaration) key() string {
	return (plans.SpecificationDocument{Kind: doc.Kind, Name: doc.Metadata.Name, Spec: doc.Spec}).Key()
}

// Validation and diff must report unsupported inputs before a caller relies
// on a clean diff. Live source and registry lookups remain part of Apply.
func reviewSpecInput(pointer string, input []server.Declaration) ([]declaration, []declaredGitBinding, []server.FieldIssue) {
	docs, issues := reviewDeclarations(pointer, input)
	if len(issues) != 0 {
		return docs, nil, issues
	}
	git, issues := declaredGitBindings(pointer, docs)
	return docs, git, issues
}

func reviewDeclarations(pointer string, input []server.Declaration) ([]declaration, []server.FieldIssue) {
	result := make([]declaration, 0, len(input))
	issues := []server.FieldIssue{}
	seen := make(map[string]bool, len(input))
	for i, entry := range input {
		path := pointer + strconv.Itoa(i)
		doc, err := readDeclaration(entry)
		if err != nil {
			issues = append(issues, server.FieldIssue{Path: path, Code: string(errcode.REQ006)})
			continue
		}
		key := doc.key()
		if seen[key] {
			issues = append(issues, server.FieldIssue{Path: path + "/metadata/name", Code: string(errcode.REQ006)})
		} else if field := invalidDeclaration(doc); field != "" {
			issues = append(issues, server.FieldIssue{Path: path + field, Code: string(errcode.REQ006)})
		}
		seen[key] = true
		result = append(result, doc)
	}
	return result, issues
}

func invalidDeclaration(doc declaration) string {
	if doc.Metadata.Labels != nil && len(*doc.Metadata.Labels) != 0 {
		return "/metadata/labels"
	}
	if doc.Metadata.Annotations != nil && len(*doc.Metadata.Annotations) != 0 {
		return "/metadata/annotations"
	}
	switch doc.Kind {
	case "Application":
		var spec server.ApplicationSpec
		if json.Unmarshal(doc.Spec, &spec) != nil {
			return "/spec"
		}
		if field := invalidApplicationSource(spec.Source); field != "" {
			return field
		}
		return invalidApplicationDeclaration(spec)
	case "Route":
		var spec server.RouteSpec
		if json.Unmarshal(doc.Spec, &spec) != nil {
			return "/spec"
		}
		return invalidRouteDeclaration(spec)
	case "PlacementGroup":
		var spec server.PlacementGroupSpec
		if json.Unmarshal(doc.Spec, &spec) != nil || (spec.Runtime != "docker" && spec.Runtime != "kubernetes") {
			return "/spec/runtime"
		}
		return invalidPlacementGroup(spec)
	case "PreviewGroup":
		return invalidPreviewGroup(doc)
	case "VolumeClaim":
		var spec server.VolumeClaimSpec
		if json.Unmarshal(doc.Spec, &spec) != nil || !validVolumeSize(spec.Size) {
			return "/spec/size"
		}
	case "SecretRef":
	default:
		return "/kind"
	}
	return ""
}

func invalidPlacementGroup(spec server.PlacementGroupSpec) string {
	seen := make(map[server.UID]bool, len(spec.TargetRefs))
	for _, target := range spec.TargetRefs {
		if seen[target.Uid] || (spec.Runtime == "docker") != (target.Kind == "Server") {
			return "/spec/targetRefs"
		}
		seen[target.Uid] = true
	}
	if spec.EdgeServerRef != nil && (spec.Runtime != "docker" || !seen[*spec.EdgeServerRef]) {
		return "/spec/edgeServerRef"
	}
	return ""
}

func invalidApplicationSource(source *server.AppSource) string {
	switch {
	case source == nil:
		return ""
	case source.Git != nil && !validGitURL(source.Git.Url):
		return "/spec/source/git/url"
	case source.Image != nil:
		if _, err := validate.RegistryImage(*source.Image); err != nil {
			return specImageField
		}
	}
	return ""
}

func invalidApplicationDeclaration(spec server.ApplicationSpec) string {
	if spec.Release != nil {
		return "/spec/release"
	}
	for name, service := range spec.Services {
		canonical, err := validate.DNSName(name)
		if err != nil || canonical != name || strings.Contains(name, ".") {
			return "/spec/services"
		}
		if service.Ports != nil {
			seen := make(map[string]bool, len(*service.Ports))
			for _, port := range *service.Ports {
				if seen[port.Name] {
					return "/spec/services"
				}
				seen[port.Name] = true
			}
		}
	}
	seen := make(map[string]bool, len(spec.Placements))
	for _, placement := range spec.Placements {
		service, exists := spec.Services[placement.Service]
		if seen[placement.Name] || !exists || (service.Availability != "replicated" && placement.Replicas > 1) {
			return "/spec/placements"
		}
		seen[placement.Name] = true
	}
	return ""
}

func validGitURL(value string) bool {
	if strings.HasPrefix(value, "-") {
		return false
	}
	target, err := parseURIReference(value)
	return err == nil && target.Scheme == "https" && target.Hostname() != ""
}

func invalidRouteDeclaration(spec server.RouteSpec) string {
	if !domainrouting.ValidPublicHost(spec.Host) {
		return "/spec/host"
	}
	if (spec.Exposure.Mode == "tunnel") != (spec.Exposure.TunnelRef != nil) {
		return "/spec/exposure"
	}
	if spec.Dns.Mode == "managed" && spec.Dns.ProviderAccountRef == nil {
		return "/spec/dns"
	}
	if spec.Routing.Mode == "single" && len(spec.Routing.GroupRefs) != 1 {
		return "/spec/routing/groupRefs"
	}
	seen := make(map[server.UID]bool, len(spec.Routing.GroupRefs))
	for _, group := range spec.Routing.GroupRefs {
		if seen[group] {
			return "/spec/routing/groupRefs"
		}
		seen[group] = true
	}
	return ""
}

func validVolumeSize(size string) bool {
	return validate.VolumeBytes(size) > 0
}

func (s *strictServer) validateSpec(ctx context.Context, req server.ValidateSpecRequestObject) (server.ValidateSpecResponseObject, error) {
	scope, err := s.edgeScope(ctx, req.OrgId, req.ProjectId, req.EnvironmentId)
	if err != nil {
		return nil, err
	}
	if _, err := s.deps.Edge.Specs.EnvironmentDeclarations(ctx, scope, "validateSpec", nil); err != nil {
		return nil, err
	}
	_, _, issues := reviewSpecInput(documentsPointer("validateSpec"), req.Body.Documents)
	return server.ValidateSpec200JSONResponse{Valid: len(issues) == 0, Errors: issues}, nil
}

func (s *strictServer) diffSpec(ctx context.Context, req server.DiffSpecRequestObject) (server.DiffSpecResponseObject, error) {
	scope, err := s.edgeScope(ctx, req.OrgId, req.ProjectId, req.EnvironmentId)
	if err != nil {
		return nil, err
	}
	docs, _, issues := reviewSpecInput(documentsPointer("diffSpec"), req.Body.Documents)
	keys := make([]string, 0, len(docs))
	for _, doc := range docs {
		keys = append(keys, doc.key())
	}
	current, err := s.deps.Edge.Specs.EnvironmentDeclarations(ctx, scope, "diffSpec", keys)
	if err != nil {
		return nil, err
	}
	if len(issues) != 0 {
		return nil, rejectedFields(issues)
	}
	result, err := specDifference(docs, current)
	return server.DiffSpec200JSONResponse(result), err
}

func specDifference(docs []declaration, current []ports.DeclarationRecord) (server.SpecDifference, error) {
	byKey := make(map[string]ports.DeclarationRecord, len(current))
	for _, row := range current {
		doc := storedDeclaration(row)
		byKey[doc.key()] = row
	}
	diff := []server.PlanDifference{}
	base := make(map[string]int, len(docs))
	for _, doc := range docs {
		key := doc.key()
		row, exists := byKey[key]
		base[key] = int(row.Generation)
		path := "/" + key
		if !exists {
			diff = append(diff, server.PlanDifference{Path: path, Change: "add"})
			continue
		}
		equal, err := plans.EqualSpecification(row.Spec, doc.Spec)
		if err != nil {
			return server.SpecDifference{}, err
		}
		if !equal {
			diff = append(diff, server.PlanDifference{Path: path, Change: "replace"})
		}
	}
	slices.SortFunc(diff, func(a, b server.PlanDifference) int { return strings.Compare(a.Path, b.Path) })
	return server.SpecDifference{Diff: diff, BaseGenerations: base}, nil
}

func storedDeclaration(row ports.DeclarationRecord) declaration {
	return declaration{
		APIVersion: server.CodenameExamplev1alpha1, Kind: row.Kind, Metadata: server.InputMetadata{Name: row.Name},
		Spec: row.Spec,
	}
}

func (s *strictServer) exportSpec(ctx context.Context, req server.ExportSpecRequestObject) (server.ExportSpecResponseObject, error) {
	scope, err := s.edgeScope(ctx, req.OrgId, req.ProjectId, req.EnvironmentId)
	if err != nil {
		return nil, err
	}
	rows, err := s.deps.Edge.Specs.EnvironmentDeclarations(ctx, scope, "exportSpec", nil)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errcode.RES001
	}
	if len(rows) > 50 {
		return nil, errcode.REQ006
	}
	// Validate persisted JSON against the same contract used for incoming declarations.
	// A previous version may have written incomplete inventory rows.
	op, ok := ctx.Value(operationKey{}).(operation)
	if !ok {
		return nil, errcode.PLATFORM001
	}
	schema := op.route.Spec.Components.Schemas["Declaration"].Value
	bundle := server.Bundle{Documents: make([]server.Declaration, 0, len(rows)), RequiredSecretKeys: []string{}}
	for _, row := range rows {
		doc := storedDeclaration(row)
		raw, err := json.Marshal(doc)
		if err != nil {
			return nil, errcode.PLATFORM001
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil || schema.VisitJSON(value) != nil {
			return nil, errcode.REQ006
		}
		var result server.Declaration
		if err := result.UnmarshalJSON(raw); err != nil {
			return nil, errcode.PLATFORM001
		}
		if err := appendBundleDocument(&bundle, doc, result); err != nil {
			return nil, err
		}
	}
	if len(bundle.Documents) == 0 {
		return nil, errcode.REQ006
	}
	slices.Sort(bundle.RequiredSecretKeys)
	return server.ExportSpec200JSONResponse(bundle), nil
}

func appendBundleDocument(bundle *server.Bundle, doc declaration, result server.Declaration) error {
	switch doc.Kind {
	case "PreviewGroup":
		group, err := result.AsPreviewGroupDeclaration()
		if err != nil {
			return errcode.PLATFORM001
		}
		if bundle.PreviewGroups == nil {
			bundle.PreviewGroups = new([]server.PreviewGroupDeclaration)
		}
		*bundle.PreviewGroups = append(*bundle.PreviewGroups, group)
		return nil
	case "SecretRef":
		bundle.RequiredSecretKeys = append(bundle.RequiredSecretKeys, strings.TrimPrefix(doc.key(), "SecretRef/"))
	}
	bundle.Documents = append(bundle.Documents, result)
	return nil
}

func specOperation(action string) bool {
	switch action {
	case "validateSpec", "diffSpec", "exportSpec":
		return true
	default:
		return false
	}
}

func invalidPreviewGroup(doc declaration) string {
	var spec server.PreviewGroupSpec
	if json.Unmarshal(doc.Spec, &spec) != nil {
		return "/spec"
	}
	if spec.MaxActive < 1 || spec.MaxActive > 100 {
		return "/spec/maxActive"
	}
	if spec.TtlSeconds < 3600 || spec.TtlSeconds > 2592000 {
		return "/spec/ttlSeconds"
	}
	if spec.RuntimeKeys != nil && (!ports.ValidPreviewRuntimeKeys(*spec.RuntimeKeys) ||
		(spec.Enabled && (spec.AutoDeploy == nil || !*spec.AutoDeploy) && len(*spec.RuntimeKeys) > 0)) {
		return "/spec/runtimeKeys"
	}
	return ""
}
