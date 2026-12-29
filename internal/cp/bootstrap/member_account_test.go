package bootstrap

import (
	"strings"
	"testing"
)

func TestLocalAccountOnlyUsesInstalledIdentity(t *testing.T) {
	const peers = "CODENAME_API_UID=1212\n"
	const installation = "16161616-1234-4123-8345-123456789abc"
	api := "CODENAME_INSTALLATION_ID=" + installation + "\nCODENAME_DATABASE_DSN_FILE=" + memberAccountDSN + "\nCODENAME_IDENTITY_KEY_FILE=" + memberAccountKey + "\n"
	id, err := memberInstallation([]byte(peers), []byte(api), 1212)
	if err != nil || id.String() != installation {
		t.Fatal("valid installed identity rejected")
	}
	for _, invalid := range []string{"", api + api, api + peers, strings.ReplaceAll(api, memberAccountDSN, "/tmp/foreign.dsn"),
		strings.ReplaceAll(api, memberAccountKey, "/tmp/injected"), strings.ReplaceAll(api, installation, "invalid")} {
		if _, err := memberInstallation([]byte(peers), []byte(invalid), 1212); err == nil {
			t.Fatal("malformed or injected API configuration accepted")
		}
	}
	if _, err := memberInstallation([]byte(peers), []byte(api), 2222); err == nil {
		t.Fatal("foreign role accepted")
	}
}

func TestLocalAccountDeclinesCredentialAndRoleFlags(t *testing.T) {
	base := []string{"--administrator", "owner", "--account", "reader"}
	if _, err := parseAccountNames(base); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"--role", "--password", "--password-file", "--totp", "--login", "--config", "--dsn", "--api-uid", "--identity-key-file", "--user-id"} {
		if _, err := parseAccountNames(append(base, name, "injected")); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}
