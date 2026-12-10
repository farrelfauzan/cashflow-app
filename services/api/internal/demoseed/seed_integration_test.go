//go:build integration

package demoseed_test

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/autogopay"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/demoseed"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/listing"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/member"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/paylink"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/property"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/secret"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/tenant"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

func deps(env *testenv.Env) demoseed.Deps {
	// Units and leases are created on a clock 40 days back, as cmd/admin does.
	past := demoseed.Behind(env.Clock, demoseed.EntryDays)
	return demoseed.Deps{
		Store: env.Store, Authz: env.Authz, Orgs: env.Orgs, Members: env.Members,
		Properties: env.Properties, Tenants: env.Tenants,
		PastProperties: property.NewService(env.Store, env.Authz, past),
		PastTenants:    tenant.NewService(env.Store, env.Authz, past, env.Billing, nil),
		PayLinks:       paylink.NewService(env.Store, env.Authz, env.Clock, ""),
		AutoGoPay:      autogopay.NewService(env.Store, demoKeyring, env.Authz, env.Clock),
		Payroll:        env.Payroll,
	}
}

// demoKeyring encrypts the demo AutoGoPay key in these tests.
var demoKeyring = func() *secret.Keyring {
	k, err := secret.ParseKeyring("test:"+base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))), "")
	if err != nil {
		panic(err)
	}
	return k
}()

// tableState is what one organization's scope sees of one table: its row count and, when the
// table has an id column, the sorted ids.
type tableState struct {
	Rows int
	IDs  []string
}

// tables lists the public tables the app role can read, with whether each has an id and an
// organization_id column.
func tables(t *testing.T, ctx context.Context, tx pgx.Tx) map[string][2]bool {
	t.Helper()
	rows, err := tx.Query(ctx, `
		SELECT table_name,
		       bool_or(column_name = 'id'),
		       bool_or(column_name = 'organization_id')
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name <> 'goose_db_version'
		GROUP BY table_name`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string][2]bool{}
	for rows.Next() {
		var name string
		var hasID, hasOrg bool
		require.NoError(t, rows.Scan(&name, &hasID, &hasOrg))
		out[name] = [2]bool{hasID, hasOrg}
	}
	require.NoError(t, rows.Err())
	require.Contains(t, out, "lease", "the app role should see the business tables")
	return out
}

// snapshot reads every table from inside each organization's scope.
func snapshot(t *testing.T, env *testenv.Env, orgs ...uuid.UUID) map[uuid.UUID]map[string]tableState {
	t.Helper()
	ctx := context.Background()
	out := map[uuid.UUID]map[string]tableState{}
	for _, org := range orgs {
		state := map[string]tableState{}
		err := env.Store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
			for name, cols := range tables(t, ctx, tx) {
				ident := pgx.Identifier{name}.Sanitize()
				var s tableState
				require.NoError(t, tx.QueryRow(ctx, "SELECT count(*) FROM "+ident).Scan(&s.Rows))
				if cols[0] {
					rows, err := tx.Query(ctx, "SELECT id::text FROM "+ident+" ORDER BY id")
					require.NoError(t, err)
					ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
					require.NoError(t, err)
					s.IDs = ids
				}
				state[name] = s
			}
			return nil
		})
		require.NoError(t, err)
		out[org] = state
	}
	return out
}

func employeeNames(es []payroll.Employee) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return out
}

func names(ts []tenant.Tenant) []string {
	out := make([]string, len(ts))
	for i, tn := range ts {
		out[i] = tn.Name
	}
	slices.Sort(out)
	return out
}

func find(t *testing.T, ts []tenant.Tenant, name string) tenant.Tenant {
	t.Helper()
	for _, tn := range ts {
		if tn.Name == name {
			return tn
		}
	}
	t.Fatalf("tenant %s not found", name)
	return tenant.Tenant{}
}

func leaseUnits(tn tenant.Tenant) []string {
	var out []string
	for _, l := range tn.Leases {
		out = append(out, l.PropertyName+"/"+l.UnitLabel)
	}
	slices.Sort(out)
	return out
}

func TestSeedDemo(t *testing.T) {
	ctx := context.Background()
	env := testenv.New(t) // the clock reads 2 November 2026, 09:00 in Jakarta

	first, err := demoseed.Run(ctx, deps(env), env.Clock)
	require.NoError(t, err)
	require.Empty(t, first.Notes)

	a, err := env.Orgs.FindForMember(ctx, "0812-0001-0002", demoseed.OrgGriya)
	require.NoError(t, err)
	b, err := env.Orgs.FindForMember(ctx, "0812-0002-0002", demoseed.OrgAnggrek)
	require.NoError(t, err)
	c, err := env.Orgs.FindForMember(ctx, "0812-0009-0027", demoseed.OrgBulanan)
	require.NoError(t, err)
	k, err := env.Orgs.FindForMember(ctx, "0812-0010-0002", demoseed.OrgKunjungan)
	require.NoError(t, err)
	before := snapshot(t, env, a.OrganizationID, b.OrganizationID, c.OrganizationID, k.OrganizationID)

	t.Run("running it again creates and changes nothing", func(t *testing.T) {
		second, err := demoseed.Run(ctx, deps(env), env.Clock)
		require.NoError(t, err)
		require.Empty(t, second.Notes)
		require.Equal(t, first, second)

		a2, err := env.Orgs.FindForMember(ctx, "0812-0001-0002", demoseed.OrgGriya)
		require.NoError(t, err)
		require.Equal(t, a, a2)
		c2, err := env.Orgs.FindForMember(ctx, "0812-0009-0027", demoseed.OrgBulanan)
		require.NoError(t, err)
		require.Equal(t, c, c2)
		require.Equal(t, before, snapshot(t, env, a.OrganizationID, b.OrganizationID, c.OrganizationID, k.OrganizationID))
	})

	t.Run("the counts match the demo contents", func(t *testing.T) {
		ga, gb := before[a.OrganizationID], before[b.OrganizationID]
		require.Equal(t, 7, ga["membership"].Rows)
		require.Equal(t, 3, ga["property"].Rows)
		require.Equal(t, 10, ga["unit"].Rows)
		require.Equal(t, 7, ga["tenant"].Rows)
		require.Equal(t, 8, ga["lease"].Rows, "seven running leases and Dewi's ended one")
		require.Equal(t, 5, ga["charge_type"].Rows)
		require.Equal(t, 4, ga["lease_charge"].Rows, "Wi-Fi on two rooms, parkir and kebersihan on Ruko 1")
		require.Equal(t, 4, gb["membership"].Rows)
		require.Equal(t, 1, gb["property"].Rows)
		require.Equal(t, 4, gb["unit"].Rows)
		require.Equal(t, 3, gb["tenant"].Rows)
		require.Equal(t, 3, gb["lease"].Rows)
		require.Zero(t, gb["charge_type"].Rows)
		require.Zero(t, gb["lease_charge"].Rows)
		require.Equal(t, 13, ga["unit_price"].Rows, "one price per unit, plus Kamar 1's yearly and scheduled prices and Ruko 2's two-year price")
		require.Equal(t, 4, gb["unit_price"].Rows)
		require.Positive(t, ga["audit_log"].Rows, "the snapshot covers the audit log too")
		require.Equal(t, 7, ga["staff_user"].Rows, "an organization scope sees its own members' users")

		gc := before[c.OrganizationID]
		require.Equal(t, 27, gc["membership"].Rows)
		require.Equal(t, 25, gc["property"].Rows)
		require.Equal(t, 95, gc["unit"].Rows)
		require.Equal(t, 45, gc["tenant"].Rows)
		require.Equal(t, 42, gc["lease"].Rows, "33 running, 5 booked and 4 ended leases")
		require.Zero(t, gc["charge_type"].Rows)
		require.Equal(t, 95, gc["unit_price"].Rows, "every unit is let by the month at one price")
		require.Equal(t, 27, gc["staff_user"].Rows)
	})

	t.Run("the login list has every member with E.164 phones", func(t *testing.T) {
		require.Len(t, first.Logins, 50)
		var disabled []string
		for _, l := range first.Logins {
			require.Regexp(t, `^\+62\d+$`, l.Phone)
			require.NotEmpty(t, l.Roles)
			if l.Disabled {
				disabled = append(disabled, l.Organization+"/"+l.Name)
			}
		}
		require.ElementsMatch(t, []string{
			"Griya Sejahtera/Mas Agus Setiawan",
			"Kos Bulanan Sejahtera/Mas Bayu Firmansyah",
			"Kos Bulanan Sejahtera/Mas Eko Susilo",
			"Kos Bulanan Sejahtera/Mas Imam Santoso",
			"Kos Bulanan Sejahtera/Mbak Nia Ramadhani",
		}, disabled)
		limits := map[string][]string{}
		for _, l := range first.Logins {
			if len(l.PropertyLimits) > 0 {
				limits[l.Organization+"/"+l.Name] = l.PropertyLimits
			}
		}
		require.Equal(t, map[string][]string{
			"Griya Sejahtera/Mbak Sari Wulandari":       {"Admin: Kos Melati"},
			"Griya Sejahtera/Mas Joko Prasetyo":         {"Admin: Kontrakan Mawar"},
			"Kos Bulanan Sejahtera/Mbak Lestari Anjani": {"Admin: Kontrakan Seturan"},
			"Kos Bulanan Sejahtera/Bu Retno Handayani":  {"Admin: Kos Sejahtera Utama"},
			"Kos Bulanan Sejahtera/Mas Bayu Firmansyah": {"Admin: Ruko Condongcatur"},
		}, limits)
	})

	adminA := env.Principal(t, a.OrganizationID, a.UserID)
	adminB := env.Principal(t, b.OrganizationID, b.UserID)
	tenantsA, err := env.AllTenants(ctx, adminA)
	require.NoError(t, err)
	tenantsB, err := env.AllTenants(ctx, adminB)
	require.NoError(t, err)

	t.Run("the limited admin sees only Kos Melati's tenants", func(t *testing.T) {
		sari := env.Principal(t, a.OrganizationID, env.UserID(t, "0812-0001-0004"))
		got, err := env.AllTenants(ctx, sari)
		require.NoError(t, err)
		require.Equal(t, []string{"Budi Santoso", "Citra Lestari", "Fajar Nugroho", "Rina Wulandari"}, names(got))
		require.Equal(t, []string{"Kos Melati/Kamar 1"}, leaseUnits(find(t, got, "Rina Wulandari")))
	})

	t.Run("Dimas sees only the tenants he collects from", func(t *testing.T) {
		dimas := env.Principal(t, a.OrganizationID, env.UserID(t, "0812-0001-0003"))
		got, err := env.AllTenants(ctx, dimas)
		require.NoError(t, err)
		require.Equal(t, []string{"Budi Santoso", "Rina Wulandari"}, names(got))
		require.Equal(t, []string{"Kos Melati/Kamar 1"}, leaseUnits(find(t, got, "Rina Wulandari")))
	})

	t.Run("Joko is karyawan everywhere and admin of Kontrakan Mawar", func(t *testing.T) {
		members, err := env.AllMembers(ctx, adminA)
		require.NoError(t, err)
		mawar := propertyID(t, env, adminA, "Kontrakan Mawar")
		var joko member.Member
		for _, m := range members {
			if m.Phone == "+6281200010005" {
				joko = m
			}
		}
		require.Equal(t, "Mas Joko Prasetyo", joko.Name)
		var got []member.RoleRef
		for _, r := range joko.Roles {
			got = append(got, member.RoleRef{Key: r.Key, PropertyID: r.PropertyID})
		}
		require.ElementsMatch(t, []member.RoleRef{
			{Key: authz.RoleKaryawan},
			{Key: authz.RoleAdmin, PropertyID: mawar},
		}, got)

		p := env.Principal(t, a.OrganizationID, joko.UserID)
		seen, err := env.AllTenants(ctx, p)
		require.NoError(t, err)
		require.Equal(t, []string{"Citra Lestari", "Eko Prasetyo", "Rina Wulandari", "Toko Sumber Rejeki (Pak Agus)"}, names(seen))
	})

	t.Run("Hendra belongs to both organizations with different roles", func(t *testing.T) {
		hendra := env.UserID(t, "0812-0009-0001")
		orgs, err := env.Auth.Organizations(ctx, hendra)
		require.NoError(t, err)
		var got []uuid.UUID
		for _, o := range orgs {
			got = append(got, o.ID)
		}
		require.ElementsMatch(t, []uuid.UUID{a.OrganizationID, b.OrganizationID}, got, "not Kos Bulanan Sejahtera")
		require.Equal(t, []string{authz.RoleAdmin}, roleKeys(env.Principal(t, a.OrganizationID, hendra)))
		require.Equal(t, []string{authz.RoleSupervisor}, roleKeys(env.Principal(t, b.OrganizationID, hendra)))
	})

	t.Run("Agus is disabled and still collects from Eko", func(t *testing.T) {
		members, err := env.AllMembers(ctx, adminA)
		require.NoError(t, err)
		var agus member.Member
		for _, m := range members {
			if m.Phone == "+6281200010006" {
				agus = m
			}
		}
		require.Equal(t, "Mas Agus Setiawan", agus.Name)
		require.Equal(t, member.StatusDisabled, agus.Status)
		require.Equal(t, int64(1), agus.CollectorLeaseCount, "the flag: 1 penyewa belum punya penagih")

		eko := find(t, tenantsA, "Eko Prasetyo")
		require.Len(t, eko.Leases, 1)
		require.Equal(t, agus.ID, eko.Leases[0].CollectorMemberID)
		require.False(t, eko.Leases[0].CollectorActive)
	})

	t.Run("Dewi has moved out and Fajar's booking starts next month", func(t *testing.T) {
		dewi := find(t, tenantsA, "Dewi Anggraini")
		require.Len(t, dewi.Leases, 1)
		require.Equal(t, tenant.StatusEnded, dewi.Leases[0].Status)
		require.NotNil(t, dewi.Leases[0].EndDate)
		require.Equal(t, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), *dewi.Leases[0].EndDate)

		fajar := find(t, tenantsA, "Fajar Nugroho")
		require.Len(t, fajar.Leases, 1)
		require.Equal(t, tenant.StatusActive, fajar.Leases[0].Status)
		require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), fajar.Leases[0].StartDate)
	})

	t.Run("only Griya Sejahtera has a bank account for transfers", func(t *testing.T) {
		pl := paylink.NewService(env.Store, env.Authz, env.Clock, "")
		got, err := pl.BankAccount(ctx, a.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, &paylink.BankAccount{BankName: "BCA", AccountNumber: "0123 456 789", AccountHolder: "Ani Rahmawati"}, got)
		for _, org := range []uuid.UUID{b.OrganizationID, c.OrganizationID} {
			got, err := pl.BankAccount(ctx, org)
			require.NoError(t, err)
			require.Nil(t, got)
		}
	})

	t.Run("only Griya Sejahtera has QRIS, with the demo AutoGoPay key", func(t *testing.T) {
		agp := autogopay.NewService(env.Store, demoKeyring, env.Authz, env.Clock)
		key := func(org uuid.UUID) (secret.Value, error) {
			var k secret.Value
			err := env.Store.WithOrgTx(ctx, org, func(tx pgx.Tx) error {
				var err error
				k, err = agp.APIKey(ctx, tx, org)
				return err
			})
			return k, err
		}
		got, err := key(a.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, demoseed.DemoAutoGoPayKey, got.Reveal())
		for _, org := range []uuid.UUID{b.OrganizationID, c.OrganizationID} {
			_, err := key(org)
			require.ErrorIs(t, err, autogopay.ErrNoAccount)
		}

		// A key set by hand is kept when the seed runs again.
		_, err = agp.SetAPIKey(ctx, a.OrganizationID, "agp-set-by-hand")
		require.NoError(t, err)
		_, err = demoseed.Run(ctx, deps(env), env.Clock)
		require.NoError(t, err)
		got, err = key(a.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, "agp-set-by-hand", got.Reveal())
	})

	t.Run("Rina has two leases in A and a separate record in B", func(t *testing.T) {
		rinaA, rinaB := find(t, tenantsA, "Rina Wulandari"), find(t, tenantsB, "Rina Wulandari")
		require.Equal(t, rinaA.Phone, rinaB.Phone)
		require.NotEqual(t, rinaA.ID, rinaB.ID)
		require.Equal(t, []string{"Kontrakan Mawar/Rumah B", "Kos Melati/Kamar 1"}, leaseUnits(rinaA))
		require.Equal(t, []string{"Kos Putri Anggrek/Kamar 3"}, leaseUnits(rinaB))
	})

	t.Run("a few leases carry fixed extras", func(t *testing.T) {
		types, err := env.Tenants.ListChargeTypes(ctx, adminA)
		require.NoError(t, err)
		metered := map[string]bool{}
		for _, ct := range types {
			metered[ct.Name] = ct.Metered
		}
		require.Equal(t, map[string]bool{
			"Air": true, "Kebersihan": false, "Listrik": true, "Parkir": false, "Wi-Fi": false,
		}, metered, "listrik and air are billed from the meter, the rest are fixed")

		got := map[string][]tenant.Charge{}
		for _, tn := range tenantsA {
			for _, l := range tn.Leases {
				require.NotNil(t, l.Charges, "%s %s", l.PropertyName, l.UnitLabel)
				for _, c := range l.Charges {
					// Ids differ per run; names and amounts are fixed.
					got[tn.Name+"/"+l.UnitLabel] = append(got[tn.Name+"/"+l.UnitLabel], tenant.Charge{Name: c.Name, Amount: c.Amount})
				}
			}
		}
		require.Equal(t, map[string][]tenant.Charge{
			"Rina Wulandari/Kamar 1": {{Name: "Wi-Fi", Amount: 50_000}},
			"Budi Santoso/Kamar 2":   {{Name: "Wi-Fi", Amount: 50_000}},
			"Toko Sumber Rejeki (Pak Agus)/Ruko 1": {
				{Name: "Kebersihan", Amount: 50_000}, {Name: "Parkir", Amount: 100_000},
			},
		}, got)
	})

	t.Run("units offer their terms with prices, and leases pick one", func(t *testing.T) {
		price := func(v int64) *int64 { return &v }
		ruko, err := env.AllUnits(ctx, adminA, propertyID(t, env, adminA, "Ruko Godean"))
		require.NoError(t, err)
		for _, u := range ruko {
			want := []property.UnitTerm{{Months: 12, Price: price(50_000_000)}}
			if u.Label == "Ruko 2" {
				want = append(want, property.UnitTerm{Months: 24, Price: price(95_000_000)})
			}
			require.Equal(t, want, u.Terms, "a ruko is let by the year, Ruko 2 also for two years")
		}
		toko := find(t, tenantsA, "Toko Sumber Rejeki (Pak Agus)")
		require.Equal(t, 12, toko.Leases[0].TermMonths)
		require.Equal(t, int64(50_000_000), *toko.Leases[0].PeriodRent)

		melati, err := env.AllUnits(ctx, adminA, propertyID(t, env, adminA, "Kos Melati"))
		require.NoError(t, err)
		kamar1 := melati[0]
		require.Equal(t, "Kamar 1", kamar1.Label)
		require.Equal(t, []property.UnitTerm{
			{Months: 1, Price: price(850_000), Next: &property.ScheduledPrice{Amount: 900_000, EffectiveFrom: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}},
			{Months: 12, Price: price(9_000_000)},
		}, kamar1.Terms, "Kamar 1 is let by the month or the year, and its monthly price rises in January")
		history, err := env.Properties.ListUnitPrices(ctx, adminA, kamar1.ID)
		require.NoError(t, err)
		var monthly []int64
		for _, p := range history {
			if p.Months == 1 {
				monthly = append(monthly, p.Amount)
			}
		}
		require.Equal(t, []int64{900_000, 850_000}, monthly, "two monthly prices, newest first")
		require.Equal(t, int64(900_000), *find(t, tenantsA, "Budi Santoso").Leases[0].PeriodRent, "Kamar 2 has its own price")

		for _, tn := range tenantsA {
			for _, l := range tn.Leases {
				require.NotNil(t, l.PeriodRent, "%s %s has a price for its term", l.PropertyName, l.UnitLabel)
			}
		}
	})

	t.Run("a lease whose extras were changed keeps them on a rerun", func(t *testing.T) {
		budi := find(t, tenantsA, "Budi Santoso")
		_, err := env.Tenants.SetLeaseCharges(ctx, adminA, budi.Leases[0].ID, tenant.LeaseChargesInput{Charges: []tenant.ChargeInput{
			{ChargeTypeID: budi.Leases[0].Charges[0].ChargeTypeID, Amount: 60_000},
		}})
		require.NoError(t, err)
		_, err = demoseed.Run(ctx, deps(env), env.Clock)
		require.NoError(t, err)
		again, err := env.Tenants.Get(ctx, adminA, budi.ID)
		require.NoError(t, err)
		require.Len(t, again.Leases[0].Charges, 1)
		require.Equal(t, int64(60_000), again.Leases[0].Charges[0].Amount, "the seed never overwrites extras a lease already has")
	})

	t.Run("A's admin cannot see B's tenants", func(t *testing.T) {
		for _, tn := range tenantsA {
			for _, l := range tn.Leases {
				require.NotEqual(t, "Kos Putri Anggrek", l.PropertyName)
			}
		}
		require.NotContains(t, names(tenantsA), "Ayu Lestari")
		require.NotContains(t, names(tenantsA), "Nadia Putri")
		for _, tn := range tenantsB {
			_, err := env.Tenants.Get(ctx, adminA, tn.ID)
			require.ErrorIs(t, err, tenant.ErrNotFound, "A read B's %s", tn.Name)
		}
	})

	t.Run("no table shows A's scope a row of B", func(t *testing.T) {
		// The store package's isolation test is internal to that package, so the check is
		// repeated here against the seeded data: every table with organization_id.
		for _, pair := range [][2]uuid.UUID{{a.OrganizationID, b.OrganizationID}, {b.OrganizationID, a.OrganizationID}} {
			scope, other := pair[0], pair[1]
			err := env.Store.WithOrgTx(ctx, scope, func(tx pgx.Tx) error {
				checked := 0
				for name, cols := range tables(t, ctx, tx) {
					if !cols[1] {
						continue
					}
					var n int
					q := "SELECT count(*) FROM " + pgx.Identifier{name}.Sanitize() + " WHERE organization_id = $1"
					require.NoError(t, tx.QueryRow(ctx, q, other).Scan(&n))
					require.Zero(t, n, "table %s shows another organization's rows", name)
					checked++
				}
				require.GreaterOrEqual(t, checked, 6)
				return nil
			})
			require.NoError(t, err)
		}
	})

	t.Run("Kos Bulanan Sejahtera has volume for several pages", func(t *testing.T) {
		adminC := env.Principal(t, c.OrganizationID, c.UserID)

		props, err := env.AllProperties(ctx, adminC)
		require.NoError(t, err)
		require.Len(t, props, 25)
		lower := map[string]bool{}
		for _, p := range props {
			require.False(t, lower[strings.ToLower(p.Name)], "duplicate property name %s", p.Name)
			lower[strings.ToLower(p.Name)] = true
		}
		require.True(t, lower["kos melati 2"] && lower["ruko cempaka"], "small properties with searchable names")
		bigUnits, err := env.AllUnits(ctx, adminC, propertyID(t, env, adminC, "Kos Sejahtera Utama"))
		require.NoError(t, err)
		require.Len(t, bigUnits, 30)

		members, err := env.AllMembers(ctx, adminC)
		require.NoError(t, err)
		require.Len(t, members, 27)
		var disabled int
		byPhone := map[string]member.Member{}
		for _, m := range members {
			byPhone[m.Phone] = m
			if m.Status == member.StatusDisabled {
				disabled++
			}
		}
		require.Equal(t, 4, disabled)

		tenantsC, err := env.AllTenants(ctx, adminC)
		require.NoError(t, err)
		require.Len(t, tenantsC, 45)
		first, err := env.Tenants.List(ctx, adminC, tenant.ListQuery{})
		require.NoError(t, err)
		require.Len(t, first.Items, listing.DefaultPageSize, "the first page is full")
		require.Equal(t, int64(45), first.Total)
		today := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC) // the test clock
		var active, booked, ended, none, flagged int
		for _, tn := range tenantsC {
			switch {
			case len(tn.Leases) == 0:
				none++
			case tn.Leases[0].Status == tenant.StatusEnded:
				ended++
			case tn.Leases[0].StartDate.After(today):
				booked++
			default:
				active++
			}
			for _, l := range tn.Leases {
				if l.Status == tenant.StatusActive && l.CollectorMemberID != uuid.Nil && !l.CollectorActive {
					flagged++
				}
			}
		}
		require.Equal(t, [5]int{33, 5, 4, 3, 3}, [5]int{active, booked, ended, none, flagged})

		eko, imam := byPhone["+6281200090008"], byPhone["+6281200090012"]
		require.Equal(t, "Mas Eko Susilo", eko.Name)
		require.Equal(t, "Mas Imam Santoso", imam.Name)
		require.Equal(t, member.StatusDisabled, eko.Status)
		require.Equal(t, member.StatusDisabled, imam.Status)
		require.Equal(t, int64(2), eko.CollectorLeaseCount)
		require.Equal(t, int64(1), imam.CollectorLeaseCount)
		require.Equal(t, []string{"Kos Sejahtera Utama/Kamar 7"}, leaseUnits(find(t, tenantsC, "Gita Savitri")))
		require.False(t, find(t, tenantsC, "Gita Savitri").Leases[0].CollectorActive)

		// Each leased unit is let by the month at the rent its lease had before terms existed.
		rents := map[string]int64{}
		for _, tn := range tenantsC {
			for _, l := range tn.Leases {
				require.Equal(t, 1, l.TermMonths, "%s %s", l.PropertyName, l.UnitLabel)
				require.NotNil(t, l.PeriodRent, "%s %s", l.PropertyName, l.UnitLabel)
				rents[tn.Name] = *l.PeriodRent
			}
		}
		require.Equal(t, int64(1_100_000), rents["Umi Kulsum"])
		require.Equal(t, int64(6_500_000), rents["Klinik Sehat Sentosa"], "a ruko here is let by the month")
	})

	t.Run("Kos Kunjungan Asri has its karyawan and their tenants", func(t *testing.T) {
		adminK := env.Principal(t, k.OrganizationID, k.UserID)
		gk := before[k.OrganizationID]
		require.Equal(t, 8, gk["membership"].Rows)
		require.Equal(t, 1, gk["property"].Rows)
		require.Equal(t, 18, gk["unit"].Rows)
		require.Equal(t, 18, gk["tenant"].Rows)
		require.Equal(t, 18, gk["lease"].Rows)
		require.Equal(t, 18, gk["unit_price"].Rows)
		require.Zero(t, gk["invoice"].Rows, "seed-demo creates no invoice")

		members, err := env.AllMembers(ctx, adminK)
		require.NoError(t, err)
		roles := map[string][]string{}
		for _, m := range members {
			require.Equal(t, member.StatusActive, m.Status, m.Name)
			for _, r := range m.Roles {
				require.Equal(t, uuid.Nil, r.PropertyID, "%s is not limited to a property", m.Name)
				roles[m.Name] = append(roles[m.Name], r.Key)
			}
		}
		require.Equal(t, map[string][]string{
			"Bu Ratna Wulandari":   {authz.RoleSupervisor},
			"Pak Bambang Sutrisno": {authz.RoleAdmin},
			"Mas Arif Setiadi":     {authz.RoleKaryawan},
			"Mbak Sri Lestari":     {authz.RoleKaryawan},
			"Mas Teguh Prasetyo":   {authz.RoleKaryawan},
			"Mbak Nurul Hidayah":   {authz.RoleKaryawan},
			"Mas Bagus Wicaksono":  {authz.RoleKaryawan},
			"Mbak Mira Widyastuti": {authz.RoleKaryawan},
		}, roles)
		for _, phone := range []string{"0812-0010-0001", "0812-0010-0002", "0812-0010-0011", "0812-0010-0012", "0812-0010-0013",
			"0812-0010-0021", "0812-0010-0022", "0812-0010-0023"} {
			orgs, err := env.Auth.Organizations(ctx, env.UserID(t, phone))
			require.NoError(t, err)
			require.Len(t, orgs, 1, "%s belongs to this organization only", phone)
		}

		props, err := env.AllProperties(ctx, adminK)
		require.NoError(t, err)
		require.Len(t, props, 1)
		require.Equal(t, "Kos Asri Kaliurang", props[0].Name)
		require.Equal(t, property.KindKos, props[0].Kind)
		require.Equal(t, "Jl. Kaliurang Km 7 No. 21, Sleman", props[0].Address)
		units, err := env.AllUnits(ctx, adminK, props[0].ID)
		require.NoError(t, err)
		require.Len(t, units, 18)
		for _, u := range units {
			price := int64(800_000)
			require.Equal(t, []property.UnitTerm{{Months: 1, Price: &price}}, u.Terms, u.Label)
		}

		collector := map[string]uuid.UUID{}
		for _, m := range members {
			collector[m.Name] = m.ID
		}
		tenantsK, err := env.AllTenants(ctx, adminK)
		require.NoError(t, err)
		require.Len(t, tenantsK, 18)
		want := []struct{ name, phone, unit, collector string }{
			{"Ahmad Fauzi", "+6281300100001", "Kamar 1", "Mas Arif Setiadi"},
			{"Bayu Saputra", "+6281300100002", "Kamar 2", "Mas Arif Setiadi"},
			{"Citra Ayu Lestari", "+6281300100003", "Kamar 3", "Mas Arif Setiadi"},
			{"Danu Prakoso", "+6281300100004", "Kamar 4", "Mas Arif Setiadi"},
			{"Eko Nugroho", "+6281300100005", "Kamar 5", "Mbak Sri Lestari"},
			{"Fajar Ramadhan", "+6281300100006", "Kamar 6", "Mbak Sri Lestari"},
			{"Gilang Permana", "+6281300100007", "Kamar 7", "Mbak Sri Lestari"},
			{"Hesti Wulansari", "+6281300100008", "Kamar 8", "Mbak Sri Lestari"},
			{"Imam Santoso", "+6281300100009", "Kamar 9", "Mas Teguh Prasetyo"},
			{"Joko Susilo", "+6281300100010", "Kamar 10", "Mas Teguh Prasetyo"},
			{"Kiki Amelia", "+6281300100011", "Kamar 11", "Mas Teguh Prasetyo"},
			{"Lutfi Hakim", "+6281300100012", "Kamar 12", "Mas Teguh Prasetyo"},
			{"Nico Pranata", "+6281300100013", "Kamar 13", "Mbak Nurul Hidayah"},
			{"Satria Nugraha", "+6281300100014", "Kamar 14", "Mbak Nurul Hidayah"},
			{"Galuh Kartiko", "+6281300100015", "Kamar 15", "Mas Bagus Wicaksono"},
			{"Zaskia Ardiningsih", "+6281300100016", "Kamar 16", "Mas Bagus Wicaksono"},
			{"Ilham Sasongko", "+6281300100017", "Kamar 17", "Mbak Mira Widyastuti"},
			{"Tiara Anindita", "+6281300100018", "Kamar 18", "Mbak Mira Widyastuti"},
		}
		for _, w := range want {
			tn := find(t, tenantsK, w.name)
			require.Equal(t, w.phone, tn.Phone, w.name)
			require.Equal(t, []string{"Kos Asri Kaliurang/" + w.unit}, leaseUnits(tn), w.name)
			l := tn.Leases[0]
			require.Equal(t, tenant.StatusActive, l.Status, w.name)
			require.Equal(t, 1, l.TermMonths, w.name)
			require.Equal(t, collector[w.collector], l.CollectorMemberID, w.name)
			require.True(t, l.CollectorActive, w.name)
			require.Equal(t, int64(800_000), *l.PeriodRent, w.name)
			require.True(t, l.StartDate.Before(tenant.Today(env.Clock)), "a running lease")
		}
	})

	t.Run("Lestari is limited to Kontrakan Seturan in Kos Bulanan Sejahtera", func(t *testing.T) {
		members, err := env.AllMembers(ctx, env.Principal(t, c.OrganizationID, c.UserID))
		require.NoError(t, err)
		var lestari member.Member
		for _, m := range members {
			if m.Phone == "+6281200090028" {
				lestari = m
			}
		}
		require.Equal(t, "Mbak Lestari Anjani", lestari.Name)
		var got []member.RoleRef
		for _, r := range lestari.Roles {
			got = append(got, member.RoleRef{Key: r.Key, PropertyID: r.PropertyID})
		}
		require.Equal(t, []member.RoleRef{{
			Key: authz.RoleAdmin, PropertyID: propertyID(t, env, env.Principal(t, c.OrganizationID, c.UserID), "Kontrakan Seturan"),
		}}, got)

		orgs, err := env.Auth.Organizations(ctx, lestari.UserID)
		require.NoError(t, err)
		require.Len(t, orgs, 1, "only Kos Bulanan Sejahtera")

		seen, err := env.AllTenants(ctx, env.Principal(t, c.OrganizationID, lestari.UserID))
		require.NoError(t, err)
		// Seven running leases and Mulyadi's booking; Novita's ended lease is not listed.
		require.Equal(t, []string{
			"Fitriani Nur Hasanah", "Gunawan Santoso", "Heri Setiawan", "Irfan Hakim", "Jumiati",
			"Kurniawan Adi", "Laila Fitria", "Mulyadi",
		}, names(seen))
		for _, tn := range seen {
			for _, l := range tn.Leases {
				require.Equal(t, "Kontrakan Seturan", l.PropertyName, tn.Name)
			}
		}
		require.Contains(t, names(seen), "Heri Setiawan", "his collector Imam has left")
		require.NotContains(t, names(seen), "Andi Pratama")
	})

	// Last: it moves Eko out, which the subtests above rely on.
	t.Run("a lease recreated on a rerun gets no disabled collector", func(t *testing.T) {
		eko := find(t, tenantsA, "Eko Prasetyo")
		_, err := env.Tenants.MoveOut(ctx, adminA, eko.Leases[0].ID, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err)
		res, err := demoseed.Run(ctx, deps(env), env.Clock)
		require.NoError(t, err)
		require.Len(t, res.Notes, 1)
		require.Contains(t, res.Notes[0], "Kontrakan Mawar Rumah A: collector")
		require.Contains(t, res.Notes[0], "is disabled; lease created without a collector")

		again, err := env.Tenants.Get(ctx, adminA, eko.ID)
		require.NoError(t, err)
		require.Len(t, again.Leases, 2)
		for _, l := range again.Leases {
			if l.Status == tenant.StatusActive {
				require.Equal(t, uuid.Nil, l.CollectorMemberID)
			}
		}
	})

	t.Run("the employees, their pay, kasbon and adjustments", func(t *testing.T) {
		griya, err := env.Payroll.List(ctx, adminA, payroll.ListQuery{})
		require.NoError(t, err)
		require.Equal(t, []string{"Mas Dimas Saputra", "Pak Udin Sumarno"}, employeeNames(griya.Items))
		dimas, udin := griya.Items[0], griya.Items[1]
		require.Equal(t, "Mas Dimas Saputra", *dimas.MemberName)
		require.True(t, dimas.CommissionEligible)
		require.Equal(t, int64(2_500_000), *dimas.CurrentBasePay)
		require.Equal(t, int64(400_000), dimas.OutstandingKasbon)
		require.Nil(t, udin.MembershipID)
		require.Nil(t, udin.PropertyID)
		require.Zero(t, udin.OutstandingKasbon)
		thisMonth := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		adj, err := env.Payroll.ListAdjustments(ctx, adminA, dimas.ID, thisMonth)
		require.NoError(t, err)
		require.Len(t, adj, 1)
		require.Equal(t, payroll.AdjustmentOvertime, adj[0].Kind)

		// Pak Hendra is the Supervisor of Kost Putri Anggrek: he reads its employees, edits none.
		hendra := env.Principal(t, b.OrganizationID, env.UserID(t, "0812-0009-0001"))
		anggrek, err := env.Payroll.List(ctx, hendra, payroll.ListQuery{})
		require.NoError(t, err)
		require.Equal(t, []string{"Mas Rudi Hartanto", "Pak Slamet Riyadi"}, employeeNames(anggrek.Items))
		rudi := anggrek.Items[0]
		require.Equal(t, int64(2_250_000), *rudi.CurrentBasePay)
		require.Equal(t, int64(300_000), rudi.OutstandingKasbon)
		pay, err := env.Payroll.ListPay(ctx, hendra, rudi.ID)
		require.NoError(t, err)
		require.Len(t, pay, 2)
		_, err = env.Payroll.SetPay(ctx, hendra, rudi.ID, payroll.PayInput{BasePay: 1, EffectiveFrom: thisMonth})
		require.ErrorIs(t, err, authz.ErrForbidden)
	})
}

func roleKeys(p authz.Principal) []string {
	var out []string
	for _, r := range p.Roles {
		out = append(out, r.Key)
	}
	return out
}

func propertyID(t *testing.T, env *testenv.Env, p authz.Principal, name string) uuid.UUID {
	t.Helper()
	props, err := env.AllProperties(context.Background(), p)
	require.NoError(t, err)
	for _, pr := range props {
		if pr.Name == name {
			return pr.ID
		}
	}
	t.Fatalf("property %s not found", name)
	return uuid.Nil
}
