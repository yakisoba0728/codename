package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/codename-dev/codename/db/migrations"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

// OnEmptyBackupTarget locks a deliberately provisioned rehearsal database until
// the dump is applied and the optional verification callback has completed.
func OnEmptyBackupTarget(ctx context.Context, dsn, passfile, readerDSN string, restore, verify func(context.Context) error) error {
	var reader string
	if readerDSN != "" {
		config, err := pgx.ParseConfig(readerDSN)
		if err != nil || config.User == "" || !SameRestoreDatabase(dsn, readerDSN) {
			return errcode.REQ006
		}
		reader = config.User
	}
	return onEmptyBackupTarget(ctx, dsn, passfile, reader, restore, verify, nil, false)
}

type RestoreLoginPlan struct {
	AdminDSN string
	Logins   []LoginReplacement
	Evidence *ports.BackupDatabaseEvidence
}

// OnImportedBackupTarget verifies the restored schema before committing the local restore lock.
func OnImportedBackupTarget(ctx context.Context, dsn, passfile string,
	restore, lock func(context.Context) error, loginPlan RestoreLoginPlan, dbaPrepared bool,
) error {
	if lock == nil || !SameRestoreDatabase(dsn, loginPlan.AdminDSN) {
		return errcode.REQ006
	}
	return onEmptyBackupTarget(ctx, dsn, passfile, "", restore, lock, &loginPlan, !dbaPrepared)
}

func onEmptyBackupTarget(ctx context.Context, dsn, passfile, reader string,
	restore, complete func(context.Context) error, loginPlan *RestoreLoginPlan, prepare bool,
) error {
	connection, err := backupTargetConnection(dsn, passfile)
	if err != nil || restore == nil {
		return errcode.REQ006
	}
	config, err := pgx.ParseConfig(connection)
	if err != nil {
		return errcode.REQ006
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return BackupDatabaseFailure(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = conn.Close(cleanup)
	}()
	if err := preflightBackupTarget(ctx, conn, prepare); err != nil {
		return backupTargetFailure(backupPreflightError{err})
	}
	var checkLogins func(context.Context) error
	if loginPlan == nil {
		checkLogins, err = rehearsalLoginCheck(ctx, conn, reader)
		if err != nil {
			return backupTargetFailure(backupPreflightError{err})
		}
	} else {
		checkLogins = func(ctx context.Context) error {
			return checkRestoreLoginIsolation(ctx, loginPlan.AdminDSN, loginPlan.Logins, conn.Config().User, conn.PgConn().PID())
		}
	}
	if err := checkLogins(ctx); err != nil {
		return backupTargetFailure(backupPreflightError{err})
	}
	if loginPlan != nil && loginPlan.Evidence == nil {
		return restoreEvidenceMismatch("backup manifest has no database evidence")
	}
	if err := restore(ctx); err != nil {
		return err
	}
	if err := checkPreparedRestore(ctx, conn); err != nil {
		return backupTargetFailure(backupPreflightError{err})
	}
	if err := checkBackupACLPolicy(ctx, conn); err != nil {
		return backupTargetFailure(backupPreflightError{err})
	}
	if err := checkLogins(ctx); err != nil {
		return backupTargetFailure(backupPreflightError{err})
	}
	if loginPlan != nil {
		if err := checkRestoredDatabaseEvidence(ctx, loginPlan.AdminDSN, *loginPlan.Evidence); err != nil {
			return backupTargetFailure(err)
		}
	}
	if complete != nil {
		return complete(ctx)
	}
	return nil
}

func backupTargetConnection(dsn, passfile string) (string, error) {
	target, err := url.Parse(dsn)
	if err != nil || target.User == nil {
		return "", errcode.REQ006
	}
	if _, embedded := target.User.Password(); embedded {
		return "", errcode.REQ006
	}
	query := target.Query()
	if query.Get("sslmode") == "" {
		query.Set("sslmode", "verify-full")
	}
	if passfile != "" {
		query.Set("passfile", passfile)
	}
	target.RawQuery = query.Encode()
	return target.String(), nil
}

func preflightBackupTarget(ctx context.Context, conn *pgx.Conn, prepare bool) error {
	if err := checkWritableDatabase(ctx, conn); err != nil {
		return err
	}
	if prepare {
		if err := checkRestorePreparation(ctx, conn); err != nil {
			return err
		}
	}
	if err := checkPreparedRestore(ctx, conn); err != nil {
		return err
	}
	var locked, empty bool
	err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('codename.backup-rehearsal', 0)),
        NOT EXISTS (SELECT FROM pg_namespace WHERE nspname NOT IN ('pg_catalog','information_schema','public')
            AND left(nspname, 3) <> 'pg_')
        AND NOT EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')`).Scan(&locked, &empty)
	if err != nil {
		return databaseError("could not inspect the isolated restore target", err)
	}
	if !locked || !empty {
		return errcode.BACKUP001
	}
	return nil
}

// BackupDatabaseFailure classifies errors from archive recovery database operations.
func BackupDatabaseFailure(err error) error {
	if errors.Is(err, ErrPoolConfiguration) {
		return errcode.REQ006
	}
	return backupTargetFailure(backupPreflightError{err})
}

func backupConnectionFailure(err error) error {
	var connect *pgconn.ConnectError
	if errors.As(err, &connect) {
		var pgErr *pgconn.PgError
		if errors.As(connect, &pgErr) {
			switch pgErr.Code {
			case "42501":
				return backupTargetFailure(backupPreflightError{restoreWriterConnect})
			case "28000", "28P01":
				return backupTargetFailure(backupPreflightError{restoreWriterAuth})
			case "3D000":
				return errcode.REQ006
			}
		}
	}
	return errcode.New(errcode.WORK002, err)
}

func backupTargetFailure(err error) error {
	code := errcode.Of(err)
	var connect *pgconn.ConnectError
	switch {
	case code != errcode.PLATFORM002 && errors.Is(err, code):
		return err
	case errors.As(err, &connect):
		return backupConnectionFailure(err)
	case errors.Is(err, restoreWriterAuth):
		return errcode.New(errcode.REQ006, err)
	case errors.Is(err, ErrRestoreACL), errors.Is(err, ErrRestoreRole), errors.Is(err, ErrRestorePreparation),
		errors.Is(err, ErrExternalPrimary), errors.Is(err, errLoginMembership), errors.Is(err, errLoginIsolation), errors.Is(err, errLoginAuthority):
		return errcode.New(errcode.BACKUP001, err)
	default:
		return errcode.New(errcode.WORK002, err)
	}
}

type backupPreflightError struct{ error }

func (err backupPreflightError) Unwrap() error { return err.error }

type restoreMigrationsError struct {
	error
	actual, required int64
}

func (err restoreMigrationsError) Unwrap() error { return err.error }

// CheckBackupMigrations checks both the authenticated dump before import and
// the restored history after the original catalog and row-count evidence.
func CheckBackupMigrations(applied map[int64]int) error {
	versions, err := migrations.Versions()
	if err != nil {
		return errcode.New(errcode.PLATFORM001, err)
	}
	if err := migrations.Check(versions, applied, true); err != nil {
		var last int64
		for version := range applied {
			last = max(last, version)
		}
		return restoreMigrationsError{err, last, slices.Max(versions)}
	}
	return nil
}

// RestorePreflightAdvice returns fixed operator guidance for known preflight failures.
func RestorePreflightAdvice(err error) string {
	if errors.Is(err, errRecoverySchema) {
		return "복구에 필요한 DB 객체가 없습니다. 이관 0151 적용 여부를 확인하고 백업을 만든 릴리스의 codename-server로 복구를 진행하세요."
	}
	var mismatch restoreMigrationsError
	if errors.As(err, &mismatch) {
		latest := "확인 불가"
		if mismatch.actual > 0 {
			latest = fmt.Sprintf("%04d", mismatch.actual)
		}
		if mismatch.actual == mismatch.required {
			return fmt.Sprintf("마지막 DB 이관은 %04d이지만 누락·중복 또는 알 수 없는 이관이 있습니다. "+
				"백업을 만든 릴리스의 이관 이력을 확인하고 온전한 백업을 사용하세요.", mismatch.required)
		}
		return fmt.Sprintf("백업의 DB 이관 집합이 이 바이너리와 다릅니다(마지막 이관 %s, 필요 %04d). "+
			"백업을 만든 릴리스의 codename-server로 빈 격리 DB에 복원하고 복구를 완료한 뒤 지원되는 업그레이드 절차를 따르세요.", latest, mismatch.required)
	}
	var preflight backupPreflightError
	if !errors.As(err, &preflight) {
		return ""
	}
	switch {
	case errors.Is(preflight, ErrExternalPrimary):
		return "대상 DB가 쓰기 가능한 PostgreSQL 18 기본 서버가 아닙니다. DBA가 복원 연결을 확인하세요."
	case errors.Is(preflight, ErrRestorePreparation):
		return "현재 로그인에 대상 DB 권한을 준비할 자격이 없습니다. DB 소유자 또는 DBA가 권한을 준비하세요."
	case errors.Is(preflight, ErrRestoreRole):
		return "복원 로그인에 codename_migrator SET 멤버십이 없습니다. DBA가 멤버십을 부여하세요."
	case errors.Is(preflight, restoreMigratorCreate):
		return "codename_migrator에 대상 DB의 CREATE 권한이 없습니다. DB 소유자 또는 DBA가 권한을 부여하세요."
	case errors.Is(preflight, restorePublicTemporary):
		return "PUBLIC에 대상 DB의 TEMP 권한이 남아 있습니다. DB 소유자 또는 DBA가 권한을 회수하세요."
	case errors.Is(preflight, restorePublicConnect):
		return "PUBLIC에 대상 DB의 CONNECT 권한이 남아 있습니다. DB 소유자 또는 DBA가 권한을 회수하세요."
	case errors.Is(preflight, restorePublicCreate):
		return "public 스키마에 허용 범위 밖의 CREATE 권한이 있습니다. DB 소유자 또는 DBA가 권한을 회수하세요."
	case errors.Is(preflight, restoreRuntimeDDL):
		return "실행 역할 또는 로그인에 대상 DB의 CREATE 또는 TEMP 권한이 있습니다. DB 소유자 또는 DBA가 권한을 회수하세요."
	case errors.Is(preflight, restoreWriterConnect):
		return "복원 로그인에 대상 DB의 CONNECT 권한이 없습니다. DB 소유자 또는 DBA가 권한을 부여하세요."
	case errors.Is(preflight, restoreWriterAuth):
		return "대상 DB가 복원 로그인의 인증을 거부했습니다. DBA가 로그인과 인증 설정을 확인하세요."
	case errors.Is(preflight, restoreBackupRole):
		return "백업 역할의 속성·멤버십 또는 소유권이 규칙과 다릅니다. DBA가 역할을 점검하세요."
	case errors.Is(preflight, restoreBackupSchema):
		return "백업 대상 스키마 또는 스키마 권한이 규칙과 다릅니다. DB 소유자 또는 DBA가 스키마와 권한을 확인하세요."
	case errors.Is(preflight, restoreBackupObjects):
		return "백업 역할의 표·시퀀스·열·함수 권한이 규칙과 다릅니다. DB 소유자 또는 DBA가 객체 권한을 확인하세요."
	case errors.Is(preflight, restoreBackupDefaults):
		return "백업 역할의 기본 권한이 규칙과 다릅니다. DB 소유자 또는 DBA가 기본 권한을 확인하세요."
	case errors.Is(preflight, restoreBackupScope):
		return "codename_backup에 백업 스키마 밖의 권한이 있습니다. DB 소유자 또는 DBA가 권한을 회수하세요."
	case errors.Is(preflight, errLoginMembership):
		return "기대 로그인 또는 SET 멤버십 옵션이 다릅니다. DBA가 역할과 멤버십을 확인하세요."
	case errors.Is(preflight, errLoginIsolation):
		return "대상 DB의 CONNECT 허용 목록 또는 기존 로그인 세션이 맞지 않습니다. DB 소유자 또는 DBA가 권한과 세션을 확인하세요."
	case errors.Is(preflight, errLoginAuthority):
		return "기존 로그인 격리 확인에 DBA 자격이 필요합니다. DBA가 관리 연결을 준비하세요."
	default:
		return ""
	}
}

func rehearsalLoginCheck(ctx context.Context, conn *pgx.Conn, reader string) (func(context.Context) error, error) {
	expected, err := databaseMemberships(ctx, conn, false)
	if err != nil {
		return nil, err
	}
	writer := conn.Config().User
	if err := checkRestoreWriter(ctx, conn, writer, expected[migratorRole]); err != nil {
		return nil, err
	}
	if reader != "" && reader != expected["codename_backup"] {
		return nil, errLoginMembership
	}
	// The other cluster-wide memberships may exist, but must remain unchanged
	// and have no access to the isolated database.
	return func(ctx context.Context) error {
		if err := checkBackupTargetLoginInventory(ctx, conn, expected, writer, reader); err != nil {
			return err
		}
		if reader == "" {
			return nil
		}
		var canConnect bool
		err := conn.QueryRow(ctx, `SELECT has_database_privilege($1::name,current_database(),'CONNECT')`, reader).Scan(&canConnect)
		if err != nil {
			return databaseError("could not verify rehearsal backup reader CONNECT", err)
		}
		if !canConnect {
			return errLoginIsolation
		}
		return nil
	}, nil
}

// SameRestoreDatabase requires the archive writer and recovery role to address the same isolated database.
func SameRestoreDatabase(restore, recovery string) bool {
	target, err := pgx.ParseConfig(restore)
	if err != nil {
		return false
	}
	lock, err := pgx.ParseConfig(recovery)
	if err != nil || len(target.Fallbacks) != len(lock.Fallbacks) ||
		target.Host != lock.Host || target.Port != lock.Port || target.Database == "" || target.Database != lock.Database {
		return false
	}
	for index, fallback := range target.Fallbacks {
		if fallback.Host != lock.Fallbacks[index].Host || fallback.Port != lock.Fallbacks[index].Port {
			return false
		}
	}
	return true
}
