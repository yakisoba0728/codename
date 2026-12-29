package dataservice

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/managedpg"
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
		{strings.Repeat("a", managedpg.MaxName+1), "/metadata/name", declaration("")},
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
	longest := strings.Repeat("a", managedpg.MaxName-2) + "-b"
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
		Source   struct{ Image string }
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
		db.Image != Catalog()[0].Image || db.Image != app.Source.Image || !strings.Contains(db.Image, "@sha256:") {
		t.Fatalf("고정 이미지와 단일 writer: %+v", db)
	}
	if string(db.Env[PasswordEnv]) != `{"secretRef":"`+password.String()+`"}` || db.SecretDelivery[PasswordEnv] != "file" {
		t.Fatalf("비밀번호는 파일 전용 참조: %s, %v", db.Env[PasswordEnv], db.SecretDelivery)
	}
	if len(db.Env) != 1 {
		t.Fatalf("서명 Docker 작업은 일반 환경 변수와 _FILE 변수를 싣지 않는다: %v", db.Env)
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
	if connection.URL() != "postgresql://postgres@main-db:5432/postgres" || connection.PasswordSecretRef != (work.ID{9}) {
		t.Fatalf("연결 참조: %+v %s", connection, connection.URL())
	}
}

func TestReviewKeepsNamesAndVolumesExclusive(t *testing.T) {
	mounting := plans.SpecificationDocument{Kind: "Application", Name: "web",
		Spec: json.RawMessage(`{"services":{"web":{"volumes":[{"claimRef":"` + claim + `","mountPath":"/data"}]}}}`)}
	other := strings.Replace(string(declaration("")), claim, "00000000-0000-4000-8000-000000000003", 1)
	cases := []struct {
		name string
		docs []plans.SpecificationDocument
		want []Issue
	}{
		{"단독", []plans.SpecificationDocument{{Kind: Kind, Name: "db", Spec: declaration("")}}, nil},
		{"서로 다른 볼륨", []plans.SpecificationDocument{
			{Kind: Kind, Name: "db", Spec: declaration("")}, {Kind: Kind, Name: "db2", Spec: json.RawMessage(other)}}, nil},
		{"앱 이름 충돌", []plans.SpecificationDocument{
			{Kind: "Application", Name: "db", Spec: json.RawMessage(`{}`)}, {Kind: Kind, Name: "db", Spec: declaration("")}},
			[]Issue{{"DataService/db", "/metadata/name"}}},
		{"앱이 같은 볼륨에 씀", []plans.SpecificationDocument{mounting, {Kind: Kind, Name: "db", Spec: declaration("")}},
			[]Issue{{"DataService/db", "/spec/volumeClaimRef"}}},
		{"두 DB가 같은 볼륨", []plans.SpecificationDocument{
			{Kind: Kind, Name: "db", Spec: declaration("")}, {Kind: Kind, Name: "db2", Spec: declaration("")}},
			[]Issue{{"DataService/db2", "/spec/volumeClaimRef"}}},
		{"선언 오류", []plans.SpecificationDocument{{Kind: Kind, Name: "db", Spec: declaration(`,"backupPolicyRef":"` + claim + `"`)}},
			[]Issue{{"DataService/db", "/spec/backupPolicyRef"}}},
	}
	for _, test := range cases {
		if got := Review(test.docs); !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, 기대 %v", test.name, got, test.want)
		}
	}
}
