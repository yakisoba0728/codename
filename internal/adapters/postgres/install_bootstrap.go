package postgres

import (
	"context"
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
)

type InitialInstallation struct {
	ID                        work.ID
	Access, Isolation, Origin string
	WorkKeyID                 string
	WorkPublicKey             ed25519.PublicKey
	WorkKeyExpiresAt          time.Time
}

// InitializeInstallation creates the only installation and its first work key in one transaction.
func (s *Store) InitializeInstallation(ctx context.Context, install InitialInstallation) error {
	return s.initializeInstallation(ctx, install, false)
}

// EnsureInitialInstallation permits a retry between the installation commit
// and publication of the first token, only for the original unfinished setup.
func (s *Store) EnsureInitialInstallation(ctx context.Context, install InitialInstallation) error {
	return s.initializeInstallation(ctx, install, true)
}

func (s *Store) initializeInstallation(ctx context.Context, install InitialInstallation, retry bool) error {
	if s.role != Recovery || install.ID == (work.ID{}) || len(install.WorkPublicKey) != ed25519.PublicKeySize {
		return ErrPoolConfiguration
	}
	return s.inTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if err := bindRecoveryTransaction(ctx, tx, install.ID); err != nil {
			return err
		}
		if retry {
			done, err := matchesInitialInstallation(ctx, tx, install)
			if done || err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO installations (id, access_profile, isolation_profile, management_origin, issuance_locked)
			VALUES ($1, $2, $3, $4, false)`, postgresID(install.ID), install.Access, install.Isolation, install.Origin)
		if err != nil {
			return databaseError("could not create initial installation", err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO trust_keys (installation_id, key_id, purpose, trust_generation, public_key, not_before, expires_at)
			VALUES ($1, $2, 'work-signing', 1, $3, now(), $4)`,
			postgresID(install.ID), install.WorkKeyID, []byte(install.WorkPublicKey), install.WorkKeyExpiresAt)
		return databaseError("could not register initial work signing key", err)
	})
}

func matchesInitialInstallation(ctx context.Context, tx pgx.Tx, install InitialInstallation) (bool, error) {
	var matches bool
	err := tx.QueryRow(ctx, `SELECT i.access_profile=$2 AND i.isolation_profile=$3 AND i.management_origin=$4
		AND i.bootstrapped_at IS NULL AND NOT (i.restore_locked OR i.issuance_locked OR i.upgrade_failed_locked)
		AND i.trust_generation=1 AND EXISTS (
			SELECT FROM trust_keys k WHERE k.installation_id=i.id AND k.key_id=$5 AND k.purpose='work-signing'
				AND k.trust_generation=1 AND k.public_key=$6 AND k.expires_at=$7 AND k.revoked_at IS NULL)
		FROM installations i WHERE i.id=$1`, postgresID(install.ID), install.Access, install.Isolation, install.Origin,
		install.WorkKeyID, []byte(install.WorkPublicKey), install.WorkKeyExpiresAt).Scan(&matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, databaseError("could not check initial installation", err)
	}
	if !matches {
		return false, errInstallDatabase
	}
	return true, nil
}
