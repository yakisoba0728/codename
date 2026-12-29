package docker

import (
	"encoding/json"
	"strconv"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/client"
)

const (
	ownerLabel          = "codename.example/installation"
	orgLabel            = "codename.example/organization"
	targetLabel         = "codename.example/target"
	appLabel            = "codename.example/application"
	envLabel            = "codename.example/environment"
	resourceLabel       = "codename.example/resource"
	revisionLabel       = "codename.example/revision"
	claimLabel          = "codename.example/claim"
	databaseVolumeLabel = "codename.example/postgresql"
	genLabel            = "codename.example/generation"
	fenceLabel          = "codename.example/fence"
	digestLabel         = "codename.example/digest"
	readinessLabel      = "codename.example/readiness"
	portLabel           = "codename.example/port"
	specLabel           = "codename.example/spec"
	instanceLabel       = "codename.example/instance"
	placementLabel      = "codename.example/placement"
	slotLabel           = "codename.example/slot"
	stackLabel          = "codename.example/compose-project"
	aliasLabel          = "codename.example/compose-service"
)

func scope(input runtime.ResolvedPlacement) map[string]string {
	return map[string]string{
		ownerLabel:  input.Docker.InstallationID.String(),
		orgLabel:    input.Docker.OrganizationID.String(),
		targetLabel: input.Target.TargetID.String(),
		appLabel:    input.ApplicationID.String(),
		envLabel:    input.Docker.EnvironmentID.String(),
	}
}

func resourceLabels(input runtime.ResolvedPlacement) map[string]string {
	labels := scope(input)
	labels[resourceLabel] = input.Resource.ID.String()
	return labels
}

func volumeLabels(input runtime.ResolvedPlacement, claim work.ID) map[string]string {
	labels := resourceLabels(input)
	labels[claimLabel] = claim.String()
	if runtime.ManagedPostgreSQL(input) {
		labels[databaseVolumeLabel] = "18"
	}
	return labels
}

func containerLabels(input runtime.ResolvedPlacement) map[string]string {
	labels := resourceLabels(input)
	addDatabaseLabels(input, labels)
	if stack := input.Docker.Stack; stack.Networked() {
		labels[stackLabel], labels[aliasLabel] = stack.Project, stack.Service
	}
	labels[revisionLabel] = input.RevisionID.String()
	labels[instanceLabel] = strconv.FormatUint(input.RestartOrdinal, 10)
	labels[genLabel] = strconv.FormatUint(uint64(input.Resource.Generation), 10)
	labels[fenceLabel] = strconv.FormatUint(uint64(input.Resource.Fence), 10)
	labels[digestLabel] = input.ImageDigest.String()
	labels[portLabel] = strconv.Itoa(int(input.Docker.Port))
	labels[specLabel] = specDigest(input)
	if input.Docker.PlacementID != (work.ID{}) && input.Docker.Slot != 0 {
		labels[placementLabel] = input.Docker.PlacementID.String()
		labels[slotLabel] = strconv.FormatUint(uint64(input.Docker.Slot), 10)
	}
	if readiness := readinessValue(input.Docker.Readiness); readiness != "" {
		labels[readinessLabel] = readiness
	}
	if len(input.Docker.Secrets) != 0 {
		labels[secretWrapperLabel] = "true"
		labels[secretBindingLabel] = secretBindingDigest(input.Docker.Secrets)
	}
	return labels
}

func readinessValue(health runtime.BackendHealth) string {
	if health == (runtime.BackendHealth{}) {
		return ""
	}
	value, _ := json.Marshal(health)
	return string(value)
}

func specDigest(input runtime.ResolvedPlacement) string {
	base := runtime.DockerSpecDigestWithTmpfs(input.Docker.Repository, input.ImageDigest, input.Docker.Port,
		input.RestartOrdinal, input.Docker.FixedPort, input.Docker.Volumes, input.Docker.Tmpfs)
	return runtime.DockerStackDigest(base, input.Docker.Stack).String()
}

func labelsMatch(actual, expected map[string]string) bool {
	for key, value := range expected {
		if actual[key] != value {
			return false
		}
	}
	return true
}

func labelFilters(labels map[string]string) client.Filters {
	filters := client.Filters{}
	for key, value := range labels {
		filters = filters.Add("label", key+"="+value)
	}
	return filters
}

func networkName(input runtime.ResolvedPlacement) string {
	if db := databaseApplication(input); db != "" {
		return "cn-pg-" + input.Docker.EnvironmentID.String() + "-" + db
	}
	if project := input.Docker.Stack.Project; project != "" {
		return "cn-stack-" + input.Docker.EnvironmentID.String() + "-" + project
	}
	return "cn-net-" + input.Docker.EnvironmentID.String() + "-" + input.ApplicationID.String()
}

// Sharing is scoped to a reviewed project on this installation, organization,
// environment and target. Containers and volumes retain application ownership.
func networkScope(input runtime.ResolvedPlacement) map[string]string {
	labels := scope(input)
	if db := databaseApplication(input); db != "" {
		labels[appLabel] = db
		labels[dbApplicationLabel] = db
		return labels
	}
	if project := input.Docker.Stack.Project; project != "" {
		delete(labels, appLabel)
		labels[stackLabel] = project
	}
	return labels
}

func volumeName(claim work.ID) string { return "cn-vol-" + claim.String() }

func containerName(input runtime.ResolvedPlacement) string {
	return workloadContainerName(input.Resource.ID, input.RevisionID, input.RestartOrdinal)
}

func workloadContainerName(resource, revision work.ID, ordinal uint64) string {
	name := "cn-app-" + resource.String() + "-" + revision.String()
	if ordinal != 0 {
		name += "-" + strconv.FormatUint(ordinal, 10)
	}
	return name
}

func instanceOrdinal(labels map[string]string) (uint64, bool) {
	value := labels[instanceLabel]
	if value == "" {
		return 0, true
	}
	ordinal, err := strconv.ParseUint(value, 10, 64)
	return ordinal, err == nil && strconv.FormatUint(ordinal, 10) == value
}

func imageReference(input runtime.ResolvedPlacement) string {
	return input.Docker.Repository + "@sha256:" + input.ImageDigest.String()
}
