//go:build integration

package org_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/auth"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/org"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

func TestCreateValidatesTheFirstMembers(t *testing.T) {
	ctx := context.Background()
	env := testenv.New(t)
	tests := map[string]org.New{
		"no name":      {DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Name: "A", Roles: []string{"admin"}}}},
		"no members":   {Name: "X", DisplayName: "X"},
		"no admin":     {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Name: "A", Roles: []string{"supervisor"}}}},
		"unknown role": {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Name: "A", Roles: []string{"owner"}}}},
		"bad phone":    {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "12", Name: "A", Roles: []string{"admin"}}}},
		"phone twice":  {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Name: "A", Roles: []string{"admin"}}, {Phone: "+6281200000001", Name: "B", Roles: []string{"karyawan"}}}},
		"missing name": {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Roles: []string{"admin"}}}},
		"no roles":     {Name: "X", DisplayName: "X", Members: []org.NewMember{{Phone: "081200000001", Name: "A"}}},
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := env.Orgs.Create(ctx, in)
			require.Error(t, err)
		})
	}
}

// TestScopesSeeOnlyWhatTheyShould checks the row-level security policies added for login and
// roles, from every scope the store offers.
func TestScopesSeeOnlyWhatTheyShould(t *testing.T) {
	ctx := context.Background()
	env := testenv.New(t)
	a := env.CreateOrg(t, "Kos Melati", "0812101")
	b := env.CreateOrg(t, "Kontrakan Mawar", "0812202")
	require.NoError(t, env.Auth.RequestCode(ctx, a.Admin.Phone, auth.CodeOptions{})) // creates an OTP challenge

	count := func(t *testing.T, tx pgx.Tx, table string) int {
		t.Helper()
		var n int
		require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n))
		return n
	}

	t.Run("an organization scope sees its own members and nothing from login", func(t *testing.T) {
		err := env.Store.WithOrgTx(ctx, a.ID, func(tx pgx.Tx) error {
			require.Equal(t, 3, count(t, tx, "membership"))
			require.Equal(t, 3, count(t, tx, "staff_user"), "only A's people, not B's")
			require.Equal(t, 3, count(t, tx, "role_assignment"))
			require.Zero(t, count(t, tx, "otp_challenge"))
			require.Zero(t, count(t, tx, "staff_session"))
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("the auth scope sees people and login data but no organization data", func(t *testing.T) {
		err := env.Store.WithAuthTx(ctx, uuid.Nil, func(tx pgx.Tx) error {
			require.Equal(t, 6, count(t, tx, "staff_user"))
			require.Equal(t, 1, count(t, tx, "otp_challenge"))
			require.Zero(t, count(t, tx, "membership"))
			require.Zero(t, count(t, tx, "organization"))
			require.Zero(t, count(t, tx, "role_assignment"))
			require.Zero(t, count(t, tx, "audit_log"))
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("a signed-in user sees only their own memberships and organizations", func(t *testing.T) {
		err := env.Store.WithAuthTx(ctx, a.Admin.UserID, func(tx pgx.Tx) error {
			require.Equal(t, 1, count(t, tx, "membership"))
			require.Equal(t, 1, count(t, tx, "organization"))
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("an organization scope cannot create a staff user", func(t *testing.T) {
		err := env.Store.WithOrgTx(ctx, b.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO staff_user (id, phone, name) VALUES ($1, '+6281299999999', 'X')", uuid.New())
			return err
		})
		require.ErrorContains(t, err, "row-level security")
	})

	t.Run("an assignment cannot point at another organization's membership", func(t *testing.T) {
		bAdmin := env.Principal(t, b.ID, b.Admin.UserID)
		err := env.Store.WithOrgTx(ctx, a.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				"INSERT INTO role_assignment (id, organization_id, membership_id, builtin_role) VALUES ($1, $2, $3, $4)",
				uuid.New(), a.ID, bAdmin.MembershipID, authz.RoleSupervisor)
			return err
		})
		require.ErrorContains(t, err, "foreign key")
	})
}

func TestFindForMember(t *testing.T) {
	ctx := context.Background()
	env := testenv.New(t)
	a := env.CreateOrg(t, "Kos Melati", "0812303")
	b := env.CreateOrg(t, "Kontrakan Mawar", "0812404")

	tests := []struct {
		name    string
		phone   string
		orgName string
		want    org.Membership
		wantErr error
	}{
		{name: "an admin finds their own organization", phone: a.Admin.Phone, orgName: "Kos Melati", want: org.Membership{OrganizationID: a.ID, UserID: a.Admin.UserID}},
		{name: "the phone may be in any common format", phone: "+62" + b.Karyawan.Phone[1:], orgName: " Kontrakan Mawar ", want: org.Membership{OrganizationID: b.ID, UserID: b.Karyawan.UserID}},
		{name: "another organization's name finds nothing", phone: a.Admin.Phone, orgName: "Kontrakan Mawar", wantErr: org.ErrNotFound},
		{name: "an unknown number finds nothing", phone: "0812-9999-9999", orgName: "Kos Melati", wantErr: org.ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := env.Orgs.FindForMember(ctx, tc.phone, tc.orgName)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("a bad number is an error, not a miss", func(t *testing.T) {
		_, err := env.Orgs.FindForMember(ctx, "12", "Kos Melati")
		require.Error(t, err)
		require.NotErrorIs(t, err, org.ErrNotFound)
	})
}

// TestPayrollSettings stores the payroll and expense settings, audits each change as a platform
// action, and refuses invalid ones before writing anything. The database's own checks back the
// service up.
func TestPayrollSettings(t *testing.T) {
	ctx := context.Background()
	env := testenv.New(t)
	o := env.CreateOrg(t, "Griya Sejahtera", "0812721")

	ps, err := env.Orgs.PayrollSettings(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, org.PayrollSettings{
		ComputeDay: 25, ApproveByDay: 27, PayDay: org.LastDayOfMonth,
		CommissionMode: org.CommissionFull, CommissionAmount: 10_000, CommissionGraceDays: 0,
	}, ps, "the defaults of decisions 57 and 58")
	threshold, err := env.Orgs.ExpenseThreshold(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, org.DefaultExpenseThreshold, threshold)

	audited := func(t *testing.T) int {
		t.Helper()
		n := 0
		for _, a := range env.AuditLog(t, o.ID) {
			if a.Action == "settings:update" && a.Resource == "organization/"+o.ID.String() {
				require.Equal(t, "allow", a.Decision)
				require.False(t, a.ActorStaffUserID.Valid, "the operator tool has no acting member")
				n++
			}
		}
		return n
	}

	want := org.PayrollSettings{
		ComputeDay: 20, ApproveByDay: 0, PayDay: 0,
		CommissionMode: org.CommissionInstallment, CommissionAmount: 15_000, CommissionGraceDays: 3,
	}
	require.NoError(t, env.Orgs.SetPayrollSettings(ctx, o.ID, want))
	got, err := env.Orgs.PayrollSettings(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 1, audited(t))

	require.NoError(t, env.Orgs.SetExpenseThreshold(ctx, o.ID, 2_500_000))
	threshold, err = env.Orgs.ExpenseThreshold(ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, int64(2_500_000), threshold)
	require.Equal(t, 2, audited(t))

	t.Run("invalid settings change nothing", func(t *testing.T) {
		err := env.Orgs.SetPayrollSettings(ctx, o.ID, org.PayrollSettings{ComputeDay: 27, ApproveByDay: 25, CommissionMode: org.CommissionFull})
		require.ErrorIs(t, err, org.ErrInvalidSettings)
		require.ErrorIs(t, env.Orgs.SetExpenseThreshold(ctx, o.ID, -1), org.ErrInvalidSettings)
		got, err := env.Orgs.PayrollSettings(ctx, o.ID)
		require.NoError(t, err)
		require.Equal(t, want, got)
		require.Equal(t, 2, audited(t))
	})

	t.Run("an unknown organization", func(t *testing.T) {
		require.ErrorIs(t, env.Orgs.SetPayrollSettings(ctx, uuid.New(), want), org.ErrOrganizationNotFound)
		require.ErrorIs(t, env.Orgs.SetExpenseThreshold(ctx, uuid.New(), 1), org.ErrOrganizationNotFound)
		_, err := env.Orgs.PayrollSettings(ctx, uuid.New())
		require.ErrorIs(t, err, org.ErrOrganizationNotFound)
	})

	t.Run("the database refuses days out of order", func(t *testing.T) {
		err := env.Store.WithOrgTx(ctx, o.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE organization SET payroll_approve_by_day = 10 WHERE id = $1", o.ID)
			return err
		})
		require.ErrorContains(t, err, "organization_payroll_days_in_order")
	})
}
