package cli

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

// These commands run locally. They never load a saved session or contact a
// control plane or registry. All signing inputs are explicit CI arguments.
func (s *session) addArtifactSigning(root *cobra.Command) {
	keygen := ensureCommand(root, "artifact keygen")
	keygen.Args = noArgs
	keygen.Short = s.message("Create a dedicated Ed25519 key for OCI approvals", "OCI 승인 전용 Ed25519 키 생성")
	keygen.Example = "  codename artifact keygen --ci-key-file ci.pem"
	keygen.Flags().String(ciKeyFlag, "", s.message("New private PKCS#8 PEM file, kept in CI", "CI에 보관할 새 비공개 PKCS#8 PEM 파일"))
	keygen.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := s.artifactOutput(cmd, false); err != nil {
			return err
		}
		if err := createCIKey(cmd); err != nil {
			return err
		}
		return s.writeValue(map[string]any{"algorithm": "Ed25519", "created": true}, nil)
	}
	sign := ensureCommand(root, "artifact sign")
	sign.Args = noArgs
	sign.Short = s.message("Sign an OCI image digest offline for an approved registry", "등록된 레지스트리의 OCI 이미지 다이제스트에 로컬 서명")
	sign.Long = s.message("Supply the organization UUID with --org. Verify the image digest and platforms in CI first. Writes local files for ORAS and optional control plane trust configuration. Nothing is published.",
		"--org에 조직 UUID를 지정하세요. CI에서 이미지 다이제스트와 플랫폼을 먼저 확인하세요. ORAS 주석 파일과 선택한 경우 컨트롤 플레인 신뢰 파일을 만듭니다. 외부에 게시하지 않습니다.")
	sign.Example = "  codename artifact sign --org <org-id> --registry-id <registry-id> --registry-generation 1 --image registry.example.test/team/hello:v1 --digest <sha256:digest> --platform linux/amd64 --ci-key-file ci.pem --annotation-file approval.json --trust-file trust.json"
	f := sign.Flags()
	f.String("registry-id", "", s.message("Registry UUID", "레지스트리 UUID"))
	f.Int64("registry-generation", 0, s.message("Current registry generation", "레지스트리의 현재 세대"))
	f.String("image", "", s.message("Fully qualified image name", "호스트와 저장소를 포함한 이미지 이름"))
	f.String("digest", "", s.message("Reviewed manifest digest (sha256:…)", "검토한 매니페스트 다이제스트 (sha256:…)"))
	f.StringSlice("platform", nil, s.message("Image platform, repeat for both linux/amd64 and linux/arm64", "이미지 플랫폼, linux/amd64와 linux/arm64를 함께 쓰면 반복"))
	f.String(ciKeyFlag, "", s.message("Private Ed25519 PKCS#8 PEM file in CI", "CI 전용 Ed25519 PKCS#8 PEM 파일"))
	f.String("annotation-file", "", s.message("New ORAS manifest annotations JSON file", "새 ORAS 매니페스트 주석 JSON 파일"))
	f.String("trust-file", "", s.message("Optional new JSON file with one public registry trust binding", "새 단일 레지스트리 공개 키 신뢰 JSON 파일 (선택)"))
	sign.RunE = func(cmd *cobra.Command, _ []string) error { return s.signArtifact(cmd) }
}

func (s *session) artifactOutput(cmd *cobra.Command, signing bool) error {
	if err := s.setOutput(""); err != nil {
		return err
	}
	if s.output == "ndjson" {
		return invalidOption("output")
	}
	for _, flag := range []string{"context", "server", "project", "environment", "org"} {
		if cmd.Flags().Changed(flag) && (flag != "org" || !signing) {
			return invalidOption(flag)
		}
	}
	return nil
}

func artifactSubject(cmd *cobra.Command) (work.OCIApprovalSubject, error) {
	f := cmd.Flags()
	var subject work.OCIApprovalSubject
	org, _ := f.GetString("org")
	registry, _ := f.GetString("registry-id")
	generation, _ := f.GetInt64("registry-generation")
	var err error
	if subject.Organization, err = work.ParseID(org); err != nil || subject.Organization == (work.ID{}) {
		return subject, invalidOption("org")
	}
	if subject.Registry, err = work.ParseID(registry); err != nil || subject.Registry == (work.ID{}) {
		return subject, invalidOption("registry-id")
	}
	if generation < 1 {
		return subject, invalidOption("registry-generation")
	}
	subject.Generation = work.Generation(generation)
	value, _ := f.GetString("image")
	image, err := validate.RegistryImage(value)
	if err != nil {
		return subject, invalidOption("image")
	}
	subject.Repository = image.Origin + "/" + image.Repository
	pin, _ := f.GetString("digest")
	digest, prefixed := strings.CutPrefix(pin, "sha256:")
	raw, valid := nodeDigest(digest)
	if !valid || !prefixed || image.Digest != "" && image.Digest != digest {
		return subject, invalidOption("digest")
	}
	subject.Digest = work.Digest(raw)
	platforms, _ := f.GetStringSlice("platform")
	if !validOCIPlatforms(platforms) {
		return subject, invalidOption("platform")
	}
	subject.Platforms = slices.Clone(platforms)
	slices.Sort(subject.Platforms)
	return subject, nil
}

func validOCIPlatforms(values []string) bool {
	if len(values) == 0 || len(values) > 2 || len(values) == 2 && values[0] == values[1] {
		return false
	}
	for _, value := range values {
		if value != "linux/amd64" && value != "linux/arm64" {
			return false
		}
	}
	return true
}

func (s *session) signArtifact(cmd *cobra.Command) error {
	if err := s.artifactOutput(cmd, true); err != nil {
		return err
	}
	subject, err := artifactSubject(cmd)
	if err != nil {
		return err
	}
	input, err := subject.SigningInput()
	if err != nil {
		return invalidOption("image")
	}
	path, _ := cmd.Flags().GetString(ciKeyFlag)
	key, err := readCIKey(path)
	if err != nil {
		return err
	}
	defer clear(key)
	approval := work.OCIApproval{Platforms: subject.Platforms, Signature: ed25519.Sign(key, input)}
	public := key.Public().(ed25519.PublicKey)
	trustDigest, err := writeApprovalFiles(cmd, subject, approval, public)
	if err != nil {
		return err
	}
	result := map[string]any{
		"artifactType": work.OCIApprovalArtifactType,
		"subject":      strings.TrimPrefix(subject.Repository, "https://") + "@sha256:" + subject.Digest.String(),
		"platforms":    subject.Platforms, "registry": subject.Registry.String(), "organization": subject.Organization.String(),
		"registryGeneration": subject.Generation, "trustFileCreated": trustDigest != "",
		"publicKeySha256": work.Digest(sha256.Sum256(public)).String(),
	}
	if trustDigest != "" {
		result["trustFileSha256"] = trustDigest
	}
	return s.writeValue(result, nil)
}

func writeApprovalFiles(cmd *cobra.Command, subject work.OCIApprovalSubject, approval work.OCIApproval, public ed25519.PublicKey) (string, error) {
	annotation, err := newSecretOutput(cmd, "annotation-file")
	if err != nil {
		return "", err
	}
	defer annotation.close()
	proof, err := json.Marshal(approval)
	if err != nil {
		return "", issue(errcode.PLATFORM001, "credential-output", "")
	}
	body, err := json.Marshal(map[string]map[string]string{"$manifest": {work.OCIApprovalAnnotation: string(proof)}})
	if err != nil {
		return "", issue(errcode.PLATFORM001, "credential-output", "")
	}
	if err := annotation.stage(string(body)); err != nil {
		return "", err
	}
	var trustDigest string
	if cmd.Flags().Changed("trust-file") {
		trust, err := newSecretOutput(cmd, "trust-file")
		if err != nil {
			return "", err
		}
		defer trust.close()
		config, err := json.Marshal([]struct {
			Organization, Registry work.ID
			Generation             work.Generation
			PublicKey              []byte
		}{{subject.Organization, subject.Registry, subject.Generation, public}})
		if err != nil {
			return "", issue(errcode.PLATFORM001, "credential-output", "")
		}
		if err := trust.write(string(config)); err != nil {
			return "", err
		}
		// secretOutput writes one trailing LF on every platform. The installer
		// compares the SHA-256 of the exact bytes transferred from CI.
		trustDigest = work.Digest(sha256.Sum256(append(config, '\n'))).String()
	}
	annotation.written = true
	return trustDigest, nil
}
