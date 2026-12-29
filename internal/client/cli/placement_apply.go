package cli

import (
	"context"
	"slices"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The fleet endpoint manages organization inventory. Only a declaration in
// the selected environment also establishes its placement grant.
func (s *session) addPlacementApply(ctx context.Context, root *cobra.Command, group []operation) {
	for _, op := range group {
		if op.ID != "planSpecApply" || !op.exposed || op.call == nil {
			continue
		}
		cmd := ensureCommand(root, "placement-group apply")
		cmd.Args = cobra.NoArgs
		cmd.Short = s.message("Plan a placement group for the current environment", "현재 환경에서 사용할 배치 그룹 계획 만들기")
		cmd.Long = s.message(
			"Review a PlacementGroup declaration with spec apply. A new group is granted to this environment. To update, supply its current generation and all members.",
			"spec apply로 배치 그룹 선언을 검토합니다. 새 그룹은 현재 환경에서 사용할 수 있습니다. 변경할 때는 현재 세대 번호와 모든 멤버를 지정하세요.")
		cmd.Example = "  codename placement-group apply --name primary --server-name node-2 --edge-server-name edge-1 --dry-run"
		noFile := op
		noFile.body = false
		s.addOperationFlags(cmd, noFile)
		f := &planForm{FlagSet: pflag.NewFlagSet("apply", pflag.ContinueOnError)}
		f.String("name", "", s.message("Placement group name", "배치 그룹 이름"))
		f.Int("base-generation", 0, s.message("Current generation, zero for creation", "현재 세대 번호, 새로 만들 때는 0"))
		s.placementOptions(f)
		f.read = f.readPlacementDeclaration
		cmd.Flags().AddFlagSet(f.FlagSet)
		op.form = f
		cmd.RunE = func(cmd *cobra.Command, _ []string) error { return s.execute(ctx, cmd, nil, op) }
		return
	}
}

func (f *planForm) readPlacementDeclaration(input *request) error {
	name, err := f.name("name")
	if err != nil {
		return err
	}
	generation, _ := f.GetInt("base-generation")
	if generation < 0 {
		return invalidOption("base-generation")
	}
	group := client.PlacementGroupDeclaration{ApiVersion: "codename.example/v1alpha1", Kind: "PlacementGroup",
		Metadata: client.InputMetadata{Name: name}}
	if err := f.groupSpec(input, &group.Spec); err != nil {
		return err
	}
	input.prepare = func() (any, error) {
		// Resolve server names first. A dual-role node must still appear once.
		if edge := group.Spec.EdgeServerRef; edge != nil {
			target := client.TargetRef{Kind: client.TargetRefKindServer, Uid: *edge}
			if !slices.Contains(group.Spec.TargetRefs, target) {
				if len(group.Spec.TargetRefs) >= 100 {
					return nil, invalidOption("edge-server-id")
				}
				group.Spec.TargetRefs = append(group.Spec.TargetRefs, target)
			}
		}
		var document client.Declaration
		if err := document.FromPlacementGroupDeclaration(group); err != nil {
			return nil, err
		}
		return client.SpecPlan{Documents: []client.Declaration{document},
			BaseGenerations: map[string]int{"PlacementGroup/" + name: generation}}, nil
	}
	return nil
}
