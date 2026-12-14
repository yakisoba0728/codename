package dataservice

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

const (
	claim = "00000000-0000-4000-8000-000000000001"
	group = "00000000-0000-4000-8000-000000000002"
)

func declaration(extra string) json.RawMessage {
	return json.RawMessage(`{"engine":"postgresql","version":"18","volumeClaimRef":"` + claim +
		`","groupRef":"` + group + `"` + extra + `}`)
}

func TestParseAcceptsCatalogRelease(t *testing.T) {
	spec, field := Parse("main-db", declaration(""))
	if field != "" || spec.Engine != PostgreSQL || spec.Version != "18" ||
		spec.VolumeClaimRef.String() != claim || spec.GroupRef.String() != group {
		t.Fatalf("지원 선언: %+v, %q", spec, field)
	}
}

func TestParseRejectsUnsupportedInput(t *testing.T) {
	cases := []struct {
		name, want string
		raw        json.RawMessage
	}{
		{"Main-DB", "/metadata/name", declaration("")},
		{"main.db", "/metadata/name", declaration("")},
		{strings.Repeat("a", maxName+1), "/metadata/name", declaration("")},
		{"db", "/spec", declaration(`,"image":"postgres:latest"`)},
		{"db", "/spec", append(declaration(""), `{}`...)},
		{"db", "/spec/engine", json.RawMessage(`{"engine":"mysql","version":"18","volumeClaimRef":"` + claim + `","groupRef":"` + group + `"}`)},
		{"db", "/spec/version", json.RawMessage(`{"engine":"postgresql","version":"17","volumeClaimRef":"` + claim + `","groupRef":"` + group + `"}`)},
		{"db", "/spec/volumeClaimRef", json.RawMessage(`{"engine":"postgresql","version":"18","groupRef":"` + group + `"}`)},
		{"db", "/spec/groupRef", json.RawMessage(`{"engine":"postgresql","version":"18","volumeClaimRef":"` + claim + `"}`)},
		{"db", "/spec/backupPolicyRef", declaration(`,"backupPolicyRef":"` + claim + `"`)},
	}
	for _, test := range cases {
		if _, field := Parse(test.name, test.raw); field != test.want {
			t.Errorf("%s %s: %q, 기대 %q", test.name, test.raw, field, test.want)
		}
	}
}

func TestPasswordKeyFitsSecretKeyRule(t *testing.T) {
	longest := strings.Repeat("a", maxName-2) + "-b"
	for _, name := range []string{"db", "main-db", longest} {
		if key := PasswordKey(name); !ports.ValidSecretKey(key) {
			t.Fatalf("%s의 비밀번호 키 %q", name, key)
		}
	}
	if PasswordKey("main-db") != "PG_MAIN_DB_PASSWORD" || PasswordKey("a-b") == PasswordKey("ab") {
		t.Fatal("이름마다 다른 비밀번호 키")
	}
}

func TestRenderPinsSingleWriterWithFileOnlyPassword(t *testing.T) {
	spec, _ := Parse("main-db", declaration(""))
	server, password := work.ID{7}, work.ID{9}
	doc, err := Render("main-db", spec, Volume{AccessMode: "ReadWriteOnce", ServerRef: server}, password)
	if err != nil || doc.Kind != "Application" || doc.Name != "main-db" {
		t.Fatalf("펼침: %+v, %v", doc, err)
	}
	var app struct {
		Services map[string]struct {
			Availability   string
			Image          string
			Env            map[string]json.RawMessage
			SecretDelivery map[string]string
			Volumes        []struct {
				ClaimRef  work.ID
				MountPath string
			}
		}
		Placements []struct {
			Service    string
			Replicas   int
			Scheduling struct{ ServerRef work.ID }
		}
	}
	if err := json.Unmarshal(doc.Spec, &app); err != nil || len(app.Services) != 1 || len(app.Placements) != 1 {
		t.Fatalf("Application 형태: %s, %v", doc.Spec, err)
	}
	db := app.Services[PostgreSQL]
	if _, err := validate.RegistryImage(db.Image); err != nil || db.Availability != "stateful" ||
		db.Image != catalog[0].Image || !strings.Contains(db.Image, "@sha256:") {
		t.Fatalf("고정 이미지와 단일 writer: %+v", db)
	}
	if string(db.Env[PasswordEnv]) != `{"secretRef":"`+password.String()+`"}` || db.SecretDelivery[PasswordEnv] != "file" {
		t.Fatalf("비밀번호는 파일 전용 참조: %s, %v", db.Env[PasswordEnv], db.SecretDelivery)
	}
	if _, conflict := db.Env[PasswordEnv+"_FILE"]; conflict {
		t.Fatal("실행기가 정하는 _FILE 변수를 스펙에 두지 않는다")
	}
	if len(db.Volumes) != 1 || db.Volumes[0].ClaimRef != spec.VolumeClaimRef || db.Volumes[0].MountPath != MountPath {
		t.Fatalf("볼륨 마운트: %+v", db.Volumes)
	}
	placement := app.Placements[0]
	if placement.Service != PostgreSQL || placement.Replicas != 1 || placement.Scheduling.ServerRef != server {
		t.Fatalf("볼륨 서버 고정: %+v", placement)
	}
}

func TestRenderRejectsUnpinnedVolumeAndMissingPassword(t *testing.T) {
	spec, _ := Parse("db", declaration(""))
	pinned := Volume{AccessMode: "ReadWriteOnce", ServerRef: work.ID{7}}
	cases := []struct {
		spec     Spec
		volume   Volume
		password work.ID
		want     error
	}{
		{Spec{Engine: PostgreSQL, Version: "17"}, pinned, work.ID{9}, ErrRelease},
		{spec, Volume{AccessMode: "ReadWriteMany", ServerRef: work.ID{7}}, work.ID{9}, ErrVolume},
		{spec, Volume{AccessMode: "ReadWriteOnce"}, work.ID{9}, ErrVolume},
		{spec, pinned, work.ID{}, ErrPassword},
	}
	for i, test := range cases {
		if _, err := Render("db", test.spec, test.volume, test.password); !errors.Is(err, test.want) {
			t.Errorf("%d: %v, 기대 %v", i, err, test.want)
		}
	}
}

func TestConnectionCarriesNoPassword(t *testing.T) {
	connection := NewConnection("main-db", work.ID{9})
	if connection.URL() != "postgresql://app@main-db:5432/app" || connection.PasswordSecretRef != (work.ID{9}) {
		t.Fatalf("연결 참조: %+v %s", connection, connection.URL())
	}
}
