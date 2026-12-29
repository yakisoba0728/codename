package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

const exampleID = "00000000-0000-4000-8000-000000000001"

func (s *session) commandHelp(cmd *cobra.Command, group []operation) {
	var description, examples []string
	for _, op := range group {
		if !op.exposed {
			continue
		}
		description = append(description, s.t("help.operation")+" "+op.ID)
		if op.ID == "startLogin" {
			examples = append(examples, "  "+cmd.CommandPath()+" --local --context team --account owner")
			examples = append(examples, "  "+cmd.CommandPath()+" --local --context team --account owner --password-file /private/password --totp-file /private/login-code --non-interactive")
			examples = append(examples, "  "+cmd.CommandPath()+" --context team --ssh ops@server.example --from-stdin < login.json")
		}
		if op.ID == "approveEnrollment" {
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --enrollment-id <id> --target-id <server> --fingerprint <sha256:...>")
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --enrollment-id <id> --target-id <server> --return-request-file return-request.json --trust-generation <current>")
		}
		switch op.ID {
		case "verifyBackupDestination":
			examples = append(examples, "  "+cmd.CommandPath()+" <destination-id>")
		case "createToken":
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --kind enrollment --target-id <server> --credential-file token --node-config-file node.json --installation-id <installation> --trust-generation <current> --signing-public-key-file work.pub")
		case "planServerAdd":
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --name node-2 --private-address 10.0.0.12 --dry-run")
		case "planAgentRevoke":
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --agent-id <agent> --server-id <server> --dry-run")
		case "planServerRemove":
			examples = append(examples, "  "+cmd.CommandPath()+" --org-id <org> --server-id <server> --name node-2 --dry-run")
		}
		var follow []string
		for _, id := range op.Then {
			if slices.ContainsFunc(operations, func(candidate operation) bool { return candidate.ID == id && candidate.exposed }) {
				follow = append(follow, id)
			}
		}
		if len(follow) > 0 {
			description = append(description, s.t("help.follows")+" "+strings.Join(follow, ", "))
		}
		examples = append(examples, "  "+exampleCommand(cmd.CommandPath(), op)+"  # "+op.ID)
	}
	cmd.Long = strings.Join(description, "\n")
	cmd.Example = strings.Join(examples, "\n")
}

func exampleCommand(path string, op operation) string {
	_, variant, _ := strings.Cut(op.Command, " --")
	if variant != "" {
		path += " --" + variant + " --yes --join-key-file join.key --from-stdin < request.json"
	}
	for _, flag := range op.paths {
		path += " --" + flag + " " + exampleID
	}
	switch op.ID {
	case "openPreview", "sharePreview", "revokePreview":
		path += " --number 17 --generation 1 --head-sha " + strings.Repeat("a", 40)
		if op.ID == "revokePreview" {
			return path + " --link-id " + exampleID
		}
		if op.ID == "sharePreview" {
			path += " --ttl-seconds 3600"
		}
		return path + " --link-file preview.url"
	case "createMemberInvitation":
		return path + " --user-id " + exampleID + " --project-id " + exampleID + " --base-generation 1 --invite-file invitation.code"
	case "acceptMemberInvitation":
		return path + " --project-id " + exampleID + " --invite-file invitation.code"
	case "revokeMember", "revokeMemberInvitation":
		return path + " --base-generation 1"
	}
	if slices.Contains(op.headers, "If-Match") {
		return path + " --plan-digest sha256:" + strings.Repeat("a", 64)
	}
	if slices.Contains(op.headers, "Codename-Step-Up") {
		path += " --step-up-file proof.txt"
	}
	switch op.ID {
	case "applyChangePlan":
		return path + " --plan-id " + exampleID + " --plan-digest sha256:" + strings.Repeat("a", 64)
	case "createToken":
		return path + " --kind ai --credential-file token.txt --from-stdin < request.json"
	case "startStepUp", "finishStepUp":
		return path + " --proof-file proof.txt --from-stdin < approval-proof.json"
	case "startLogin", "finishLogin", "reauthenticate":
		return path + " --context team --from-stdin < login.json"
	case "planSecretSet":
		return path + " MY_KEY --org-id " + exampleID + " --purpose runtime --base-generation 0 --from-stdin --dry-run < secret.txt"
	}
	if op.Flow == "plan-apply" {
		path += " --dry-run"
	}
	if op.body {
		path += " --from-stdin < request.json"
	}
	return path
}
