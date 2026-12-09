//go:build integration

package store

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/db"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/pgtest"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/platform/store/dbgen"
)

// tablesWithoutRLS lists the public tables that are allowed to skip row-level security.
// Adding to this list needs a reason in review.
var tablesWithoutRLS = map[string]bool{
	"goose_db_version": true, // goose's own bookkeeping, holds no organization data
}

// newStore starts a throwaway PostgreSQL, applies the migrations as the owner, and returns a
// Store that connects as the app role, exactly like production.
func newStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	urls := pgtest.Start(t)
	require.NoError(t, Migrate(ctx, urls.Owner, log))

	s, err := Open(ctx, urls.App, log)
	require.NoError(t, err)
	t.Cleanup(s.Close)
	return s
}

func TestOrganizationIsolation(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	orgA, orgB := uuid.New(), uuid.New()
	create := func(id uuid.UUID, name string) {
		t.Helper()
		err := s.WithOrgTx(ctx, id, func(tx pgx.Tx) error {
			_, err := dbgen.New(tx).CreateOrganization(ctx, dbgen.CreateOrganizationParams{
				ID: id, Name: name, DisplayName: name,
			})
			return err
		})
		require.NoError(t, err)
	}
	create(orgA, "Kos Melati")
	create(orgB, "Kontrakan Mawar")

	t.Run("the app role cannot bypass row-level security", func(t *testing.T) {
		var super, bypass bool
		err := s.WithOrgTx(ctx, orgA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				"SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user",
			).Scan(&super, &bypass)
		})
		require.NoError(t, err)
		require.False(t, super, "app role must not be a superuser")
		require.False(t, bypass, "app role must not have BYPASSRLS")
	})

	t.Run("each organization sees only itself", func(t *testing.T) {
		err := s.WithOrgTx(ctx, orgA, func(tx pgx.Tx) error {
			var n int
			require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM organization").Scan(&n))
			require.Equal(t, 1, n)

			got, err := dbgen.New(tx).GetOrganization(ctx, orgA)
			require.NoError(t, err)
			require.Equal(t, "Kos Melati", got.Name)

			_, err = dbgen.New(tx).GetOrganization(ctx, orgB)
			require.ErrorIs(t, err, pgx.ErrNoRows)
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("an organization cannot write another organization's row", func(t *testing.T) {
		err := s.WithOrgTx(ctx, orgA, func(tx pgx.Tx) error {
			_, err := dbgen.New(tx).CreateOrganization(ctx, dbgen.CreateOrganizationParams{
				ID: uuid.New(), Name: "Intruder", DisplayName: "Intruder",
			})
			return err
		})
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
		require.Equal(t, "42501", pgErr.Code, "expected a row-level security violation")
	})

	t.Run("a missing organization id fails before any query", func(t *testing.T) {
		called := false
		err := s.WithOrgTx(ctx, uuid.Nil, func(pgx.Tx) error {
			called = true
			return nil
		})
		require.ErrorIs(t, err, ErrNoOrganization)
		require.False(t, called)
	})

	t.Run("a query without an organization sees nothing", func(t *testing.T) {
		var n int
		require.NoError(t, s.pool.QueryRow(ctx, "SELECT count(*) FROM organization").Scan(&n))
		require.Zero(t, n)
	})

	t.Run("the auth scope without a user sees no organization", func(t *testing.T) {
		err := s.WithAuthTx(ctx, uuid.Nil, func(tx pgx.Tx) error {
			var n int
			require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM organization").Scan(&n))
			require.Zero(t, n)
			return nil
		})
		require.NoError(t, err)
	})
}

// TestOrgSnapshot: every statement in WithOrgSnapshot sees the snapshot of its first query, so
// a row committed in between (an invoice the worker makes) never shows in one read and not in
// the next, and the transaction refuses writes.
func TestOrgSnapshot(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	org := uuid.New()
	createOrg := func(tx pgx.Tx, id uuid.UUID) error {
		_, err := dbgen.New(tx).CreateOrganization(ctx, dbgen.CreateOrganizationParams{ID: id, Name: "Kos Melati", DisplayName: "Kos Melati"})
		return err
	}
	count := func(tx pgx.Tx) int {
		t.Helper()
		var n int
		require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM organization").Scan(&n))
		return n
	}

	t.Run("a row committed after the first read stays out of the later ones", func(t *testing.T) {
		err := s.WithOrgSnapshot(ctx, org, func(tx pgx.Tx) error {
			require.Zero(t, count(tx))
			require.NoError(t, s.WithOrgTx(ctx, org, func(other pgx.Tx) error { return createOrg(other, org) }))
			require.Zero(t, count(tx), "the snapshot must not see the row committed meanwhile")
			return nil
		})
		require.NoError(t, err)
		require.NoError(t, s.WithOrgSnapshot(ctx, org, func(tx pgx.Tx) error {
			require.Equal(t, 1, count(tx), "a new snapshot sees it")
			return nil
		}))
	})

	t.Run("it refuses writes", func(t *testing.T) {
		other := uuid.New()
		err := s.WithOrgSnapshot(ctx, other, func(tx pgx.Tx) error { return createOrg(tx, other) })
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
		require.Equal(t, "25006", pgErr.Code, "expected read_only_sql_transaction")
	})

	t.Run("a missing organization id fails before any query", func(t *testing.T) {
		called := false
		err := s.WithOrgSnapshot(ctx, uuid.Nil, func(pgx.Tx) error {
			called = true
			return nil
		})
		require.ErrorIs(t, err, ErrNoOrganization)
		require.False(t, called)
	})
}

// TestEveryTableHasForcedRLS fails when a migration adds a table without enabling and forcing
// row-level security, so a forgotten policy cannot reach production unnoticed.
func TestEveryTableHasForcedRLS(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	var offenders []string
	err := s.WithOrgTx(ctx, uuid.New(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT c.relname
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public'
			  AND c.relkind = 'r'
			  AND NOT (c.relrowsecurity AND c.relforcerowsecurity)
			ORDER BY c.relname`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			if !tablesWithoutRLS[name] {
				offenders = append(offenders, name)
			}
		}
		return rows.Err()
	})
	require.NoError(t, err)
	require.Empty(t, offenders, "tables without enabled and forced row-level security")
}

// TestLeaseCollectorBackfill applies the migrations up to the one before the collector history,
// adds leases the way an existing database has them, then applies the rest: every lease gets one
// history row with its current collector, effective when the lease was created. Rolling the
// migration back and forth works.
func TestLeaseCollectorBackfill(t *testing.T) {
	ctx := context.Background()
	urls := pgtest.Start(t)
	conn, err := sql.Open("pgx", urls.Owner)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	migrations, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations)
	require.NoError(t, err)
	const collectorHistory = 38
	_, err = provider.UpTo(ctx, collectorHistory-1)
	require.NoError(t, err)

	org, user, prop, unit1, unit2, tenant := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	withCollector, withoutCollector := uuid.New(), uuid.New()
	created := time.Date(2026, 10, 1, 3, 0, 0, 0, time.UTC)
	// The owner is the container's superuser, so row-level security does not stop these.
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO organization (id, name, display_name) VALUES ($1, 'Kos Melati', 'Kos Melati')", []any{org}},
		{"INSERT INTO staff_user (id, phone, name) VALUES ($1, '+6281271300001', 'Mas Dimas')", []any{user}},
		{"INSERT INTO membership (id, organization_id, staff_user_id) VALUES ($1, $2, $3)", []any{uuid.New(), org, user}},
		{"INSERT INTO property (id, organization_id, name, kind) VALUES ($1, $2, 'Melati', 'kos')", []any{prop, org}},
		{"INSERT INTO unit (id, organization_id, property_id, label, terms) VALUES ($1, $2, $3, 'Kamar 1', '{1}')", []any{unit1, org, prop}},
		{"INSERT INTO unit (id, organization_id, property_id, label, terms) VALUES ($1, $2, $3, 'Kamar 2', '{1}')", []any{unit2, org, prop}},
		{"INSERT INTO tenant (id, organization_id, name, phone) VALUES ($1, $2, 'Rina', '+6281271300002')", []any{tenant, org}},
		{`INSERT INTO lease (id, organization_id, unit_id, tenant_id, start_date, term_months, collector_staff_user_id, entered_on, billed_from, created_at)
		  VALUES ($1, $2, $3, $4, '2026-10-01', 1, $5, '2026-10-01', '2026-10-01', $6)`, []any{withCollector, org, unit1, tenant, user, created}},
		{`INSERT INTO lease (id, organization_id, unit_id, tenant_id, start_date, term_months, entered_on, billed_from, created_at)
		  VALUES ($1, $2, $3, $4, '2026-10-01', 1, '2026-10-01', '2026-10-01', $5)`, []any{withoutCollector, org, unit2, tenant, created.Add(time.Hour)}},
	} {
		_, err := conn.ExecContext(ctx, stmt.sql, stmt.args...)
		require.NoError(t, err, stmt.sql)
	}

	type row struct {
		lease       uuid.UUID
		collector   uuid.NullUUID
		effectiveAt time.Time
	}
	history := func(t *testing.T) []row {
		t.Helper()
		rows, err := conn.QueryContext(ctx, `SELECT lease_id, collector_staff_user_id, effective_at
			FROM lease_collector_change WHERE organization_id = $1 ORDER BY seq`, org)
		require.NoError(t, err)
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			require.NoError(t, rows.Scan(&r.lease, &r.collector, &r.effectiveAt))
			r.effectiveAt = r.effectiveAt.UTC()
			out = append(out, r)
		}
		require.NoError(t, rows.Err())
		return out
	}
	want := []row{
		{withCollector, uuid.NullUUID{UUID: user, Valid: true}, created},
		{withoutCollector, uuid.NullUUID{}, created.Add(time.Hour)},
	}

	_, err = provider.UpTo(ctx, collectorHistory)
	require.NoError(t, err)
	require.Equal(t, want, history(t))

	_, err = provider.DownTo(ctx, collectorHistory-1)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, collectorHistory)
	require.NoError(t, err)
	require.Equal(t, want, history(t), "applied again, the backfill is the same")
}
