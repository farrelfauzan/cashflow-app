//go:build integration

package payroll_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/authz"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/listing"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/member"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/property"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/tenant"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func ptr[T any](v T) *T { return &v }

// world is one organization with a property, a second organization, and the principals the
// tests act as. The clock reads 2 November 2026 in Jakarta.
type world struct {
	env                         *testenv.Env
	org                         testenv.Org
	admin, supervisor, karyawan authz.Principal
	melati                      property.Property
	otherOrgProperty            uuid.UUID
	otherOrgMembership          uuid.UUID
	otherAdmin                  authz.Principal
}

func newWorld(t *testing.T) world {
	t.Helper()
	ctx := context.Background()
	env := testenv.New(t)
	o := env.CreateOrg(t, "Griya Sejahtera", "0812711")
	other := env.CreateOrg(t, "Kontrakan Mawar", "0812712")
	w := world{
		env: env, org: o,
		admin:      env.Principal(t, o.ID, o.Admin.UserID),
		supervisor: env.Principal(t, o.ID, o.Supervisor.UserID),
		karyawan:   env.Principal(t, o.ID, o.Karyawan.UserID),
	}
	var err error
	w.melati, err = env.Properties.Create(ctx, w.admin, property.PropertyInput{Name: "Kos Melati", Kind: property.KindKos})
	require.NoError(t, err)
	otherAdmin := env.Principal(t, other.ID, other.Admin.UserID)
	mawar, err := env.Properties.Create(ctx, otherAdmin, property.PropertyInput{Name: "Mawar", Kind: property.KindKontrakan})
	require.NoError(t, err)
	w.otherOrgProperty = mawar.ID
	w.otherOrgMembership = otherAdmin.MembershipID
	w.otherAdmin = otherAdmin
	return w
}

func (w world) create(t *testing.T, in payroll.NewEmployee) payroll.Employee {
	t.Helper()
	e, err := w.env.Payroll.Create(context.Background(), w.admin, in)
	require.NoError(t, err)
	return e
}

func TestCreateAndReadEmployees(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)

	slamet := w.create(t, payroll.NewEmployee{
		Details:   payroll.Details{Name: "  Pak Slamet  ", JobTitle: "Penjaga", Phone: "0812-7110-9001"},
		StartedOn: day(2026, 10, 1), BasePay: 2_000_000,
	})
	require.Equal(t, "Pak Slamet", slamet.Name)
	require.Equal(t, "+6281271109001", *slamet.Phone)
	require.Nil(t, slamet.PropertyID, "no property means every property")
	require.Nil(t, slamet.MembershipID)
	require.Equal(t, payroll.StatusActive, slamet.Status)
	require.Equal(t, int64(2_000_000), *slamet.CurrentBasePay)

	t.Run("the first pay row takes effect on the start date", func(t *testing.T) {
		history, err := w.env.Payroll.ListPay(ctx, w.admin, slamet.ID)
		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, day(2026, 10, 1), history[0].EffectiveFrom)
		require.Equal(t, int64(2_000_000), history[0].BasePay)
		require.Equal(t, w.org.Admin.Name, *history[0].RecordedByName)
	})

	dimas := w.create(t, payroll.NewEmployee{
		Details: payroll.Details{
			Name: "Mas Dimas", JobTitle: "Penagih", PropertyID: &w.melati.ID,
			MembershipID: &w.karyawan.MembershipID, CommissionEligible: true,
		},
		StartedOn: day(2026, 12, 1), BasePay: 1_500_000,
	})

	t.Run("a linked employee shows the member and the property", func(t *testing.T) {
		got, err := w.env.Payroll.Get(ctx, w.supervisor, dimas.ID)
		require.NoError(t, err)
		require.Equal(t, w.org.Karyawan.Name, *got.MemberName)
		require.Equal(t, "Kos Melati", *got.PropertyName)
		require.True(t, got.CommissionEligible)
		require.Nil(t, got.CurrentBasePay, "no pay applies before the start date")
	})

	t.Run("creating is audited as employee:manage", func(t *testing.T) {
		var found bool
		for _, a := range w.env.AuditLog(t, w.org.ID) {
			if a.Action == authz.ActionEmployeeManage && a.Resource == "employee/"+slamet.ID.String() {
				require.Equal(t, "allow", a.Decision)
				found = true
			}
		}
		require.True(t, found)
	})

	t.Run("a membership is linked to one employee only", func(t *testing.T) {
		_, err := w.env.Payroll.Create(ctx, w.admin, payroll.NewEmployee{
			Details:   payroll.Details{Name: "Dimas lagi", MembershipID: &w.karyawan.MembershipID},
			StartedOn: day(2026, 11, 1),
		})
		require.ErrorIs(t, err, payroll.ErrMembershipTaken)
		_, err = w.env.Payroll.Update(ctx, w.admin, slamet.ID, payroll.Update{
			Details: payroll.Details{Name: "Pak Slamet", MembershipID: &w.karyawan.MembershipID},
		})
		require.ErrorIs(t, err, payroll.ErrMembershipTaken)
	})

	t.Run("another organization's admin does not find it", func(t *testing.T) {
		otherAdmin := w.otherAdmin
		_, err := w.env.Payroll.Get(ctx, otherAdmin, slamet.ID)
		require.ErrorIs(t, err, payroll.ErrNotFound)
		_, err = w.env.Payroll.SetPay(ctx, otherAdmin, slamet.ID, payroll.PayInput{BasePay: 1, EffectiveFrom: day(2026, 12, 1)})
		require.ErrorIs(t, err, payroll.ErrNotFound)
		_, err = w.env.Payroll.ListPay(ctx, otherAdmin, slamet.ID)
		require.ErrorIs(t, err, payroll.ErrNotFound)
	})
}

func TestEmployeeInputIsChecked(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	// A member who is disabled cannot be linked.
	sari, err := w.env.Members.Invite(ctx, w.admin, member.Invite{
		Phone: "0812-7110-0009", Name: "Mbak Sari", Roles: []member.RoleGrant{{Role: authz.RoleKaryawan}},
	})
	require.NoError(t, err)
	_, err = w.env.Members.SetStatus(ctx, w.admin, sari.ID, member.StatusDisabled)
	require.NoError(t, err)

	valid := func(change func(*payroll.NewEmployee)) payroll.NewEmployee {
		in := payroll.NewEmployee{Details: payroll.Details{Name: "Pak Joko"}, StartedOn: day(2026, 11, 1), BasePay: 1_000_000}
		change(&in)
		return in
	}
	tests := []struct {
		name  string
		in    payroll.NewEmployee
		field string
	}{
		{"a blank name", valid(func(in *payroll.NewEmployee) { in.Name = "   " }), "name"},
		{"a phone that is not a number", valid(func(in *payroll.NewEmployee) { in.Phone = "nomor" }), "phone"},
		{"a phone that is not Indonesian", valid(func(in *payroll.NewEmployee) { in.Phone = "+14155550123" }), "phone"},
		{"a landline, not a mobile number", valid(func(in *payroll.NewEmployee) { in.Phone = "021-5551234" }), "phone"},
		{"a mobile number too long", valid(func(in *payroll.NewEmployee) { in.Phone = "0812345678901234" }), "phone"},
		{"a property of another organization", valid(func(in *payroll.NewEmployee) { in.PropertyID = &w.otherOrgProperty }), "propertyId"},
		{"a property that does not exist", valid(func(in *payroll.NewEmployee) { in.PropertyID = ptr(uuid.New()) }), "propertyId"},
		{"a membership of another organization", valid(func(in *payroll.NewEmployee) { in.MembershipID = &w.otherOrgMembership }), "membershipId"},
		{"a disabled membership", valid(func(in *payroll.NewEmployee) { in.MembershipID = &sari.ID }), "membershipId"},
		{"commission without a membership", valid(func(in *payroll.NewEmployee) { in.CommissionEligible = true }), "commissionEligible"},
		{"a negative base pay", valid(func(in *payroll.NewEmployee) { in.BasePay = -1 }), "basePay"},
		{"a base pay above the limit", valid(func(in *payroll.NewEmployee) { in.BasePay = payroll.MaxBasePay + 1 }), "basePay"},
		{"no start date", valid(func(in *payroll.NewEmployee) { in.StartedOn = time.Time{} }), "startedOn"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := w.env.Payroll.Create(ctx, w.admin, tc.in)
			var input *payroll.InputError
			require.ErrorAs(t, err, &input)
			require.Equal(t, tc.field, input.Field)
			require.NotEmpty(t, input.Message)
		})
	}

	t.Run("a base pay of zero is allowed", func(t *testing.T) {
		_, err := w.env.Payroll.Create(ctx, w.admin, valid(func(in *payroll.NewEmployee) { in.BasePay = 0 }))
		require.NoError(t, err)
	})

	t.Run("an employee whose member was disabled later can still be edited", func(t *testing.T) {
		mbak := w.create(t, payroll.NewEmployee{
			Details:   payroll.Details{Name: "Mbak Nia", MembershipID: &w.supervisor.MembershipID},
			StartedOn: day(2026, 9, 1), BasePay: 3_000_000,
		})
		w.disable(t, w.supervisor.MembershipID)
		got, err := w.env.Payroll.Update(ctx, w.admin, mbak.ID, payroll.Update{
			Details: payroll.Details{Name: "Mbak Nia", MembershipID: &w.supervisor.MembershipID},
			EndedOn: ptr(day(2026, 10, 31)),
		})
		require.NoError(t, err)
		require.Equal(t, payroll.StatusEnded, got.Status)
	})
}

// disable marks a membership disabled straight in the database: the member service refuses to
// disable a Supervisor through the API.
func (w world) disable(t *testing.T, membershipID uuid.UUID) {
	t.Helper()
	err := w.env.Store.WithOrgTx(context.Background(), w.org.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "UPDATE membership SET status = 'disabled' WHERE id = $1", membershipID)
		return err
	})
	require.NoError(t, err)
}

func TestUpdateEmployee(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	joko := w.create(t, payroll.NewEmployee{
		Details:   payroll.Details{Name: "Pak Joko", JobTitle: "Perawatan", PropertyID: &w.melati.ID, Phone: "081271109002"},
		StartedOn: day(2026, 6, 1), BasePay: 2_200_000,
	})

	t.Run("PUT replaces every field but the start date", func(t *testing.T) {
		got, err := w.env.Payroll.Update(ctx, w.admin, joko.ID, payroll.Update{
			Details: payroll.Details{Name: "Pak Joko Susilo", JobTitle: "Penjaga"},
		})
		require.NoError(t, err)
		require.Equal(t, "Pak Joko Susilo", got.Name)
		require.Equal(t, "Penjaga", got.JobTitle)
		require.Nil(t, got.PropertyID)
		require.Nil(t, got.Phone)
		require.Equal(t, day(2026, 6, 1), got.StartedOn)
		require.Equal(t, int64(2_200_000), *got.CurrentBasePay, "the pay is untouched")
	})

	tests := []struct {
		name       string
		endedOn    *time.Time
		wantStatus string
	}{
		{"a last day in the past ends the employee", ptr(day(2026, 11, 1)), payroll.StatusEnded},
		{"a last day of today is still active", ptr(day(2026, 11, 2)), payroll.StatusActive},
		{"a later last day is still active", ptr(day(2026, 12, 31)), payroll.StatusActive},
		{"no last day clears it", nil, payroll.StatusActive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := w.env.Payroll.Update(ctx, w.admin, joko.ID, payroll.Update{
				Details: payroll.Details{Name: "Pak Joko"}, EndedOn: tc.endedOn,
			})
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, got.Status)
			require.Equal(t, tc.endedOn, got.EndedOn)
		})
	}

	t.Run("a last day before the start is refused", func(t *testing.T) {
		_, err := w.env.Payroll.Update(ctx, w.admin, joko.ID, payroll.Update{
			Details: payroll.Details{Name: "Pak Joko"}, EndedOn: ptr(day(2026, 5, 31)),
		})
		var input *payroll.InputError
		require.ErrorAs(t, err, &input)
		require.Equal(t, "endedOn", input.Field)
	})

	t.Run("an unknown employee", func(t *testing.T) {
		_, err := w.env.Payroll.Update(ctx, w.admin, uuid.New(), payroll.Update{Details: payroll.Details{Name: "Siapa"}})
		require.ErrorIs(t, err, payroll.ErrNotFound)
	})
}

func TestEmployeePayHistory(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	budi := w.create(t, payroll.NewEmployee{
		Details: payroll.Details{Name: "Mas Budi"}, StartedOn: day(2026, 7, 1), BasePay: 2_000_000,
	})
	setPay := func(t *testing.T, pay int64, from time.Time) payroll.Pay {
		t.Helper()
		got, err := w.env.Payroll.SetPay(ctx, w.admin, budi.ID, payroll.PayInput{BasePay: pay, EffectiveFrom: from})
		require.NoError(t, err)
		return got
	}
	first := setPay(t, 2_500_000, day(2026, 12, 1))
	require.Equal(t, int64(2_500_000), first.BasePay)
	require.Equal(t, w.org.Admin.Name, *first.RecordedByName)
	setPay(t, 2_600_000, day(2026, 12, 1)) // the same date, recorded later: it wins
	setPay(t, 2_100_000, day(2026, 9, 1))

	tests := []struct {
		name  string
		day   time.Time
		want  int64
		found bool
	}{
		{"before the start nothing applies", day(2026, 6, 30), 0, false},
		{"the start date takes the first pay", day(2026, 7, 1), 2_000_000, true},
		{"a later effective date applies from that day", day(2026, 9, 1), 2_100_000, true},
		{"the day before a change keeps the old pay", day(2026, 11, 30), 2_100_000, true},
		{"on the same date the latest recorded row wins", day(2026, 12, 1), 2_600_000, true},
		{"and stays after it", day(2027, 3, 31), 2_600_000, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pay, found, err := w.env.Payroll.PayInForce(ctx, w.supervisor, budi.ID, tc.day)
			require.NoError(t, err)
			require.Equal(t, tc.found, found)
			require.Equal(t, tc.want, pay)
		})
	}

	t.Run("the history is newest first, the latest recorded first on a date", func(t *testing.T) {
		history, err := w.env.Payroll.ListPay(ctx, w.supervisor, budi.ID)
		require.NoError(t, err)
		var pays []int64
		for _, h := range history {
			pays = append(pays, h.BasePay)
		}
		require.Equal(t, []int64{2_600_000, 2_500_000, 2_100_000, 2_000_000}, pays)
	})

	t.Run("the employee shows the pay in force today", func(t *testing.T) {
		got, err := w.env.Payroll.Get(ctx, w.admin, budi.ID)
		require.NoError(t, err)
		require.Equal(t, int64(2_100_000), *got.CurrentBasePay)
	})

	t.Run("a pay before the start is refused", func(t *testing.T) {
		_, err := w.env.Payroll.SetPay(ctx, w.admin, budi.ID, payroll.PayInput{BasePay: 1, EffectiveFrom: day(2026, 6, 30)})
		require.ErrorIs(t, err, payroll.ErrPayBeforeStart)
	})

	t.Run("a pay after the last day is refused, on the last day it is not", func(t *testing.T) {
		_, err := w.env.Payroll.Update(ctx, w.admin, budi.ID, payroll.Update{
			Details: payroll.Details{Name: "Mas Budi"}, EndedOn: ptr(day(2027, 1, 31)),
		})
		require.NoError(t, err)
		_, err = w.env.Payroll.SetPay(ctx, w.admin, budi.ID, payroll.PayInput{BasePay: 1, EffectiveFrom: day(2027, 2, 1)})
		require.ErrorIs(t, err, payroll.ErrPayAfterEnd)
		setPay(t, 2_700_000, day(2027, 1, 31))
	})

	t.Run("bad input", func(t *testing.T) {
		cases := []struct {
			name  string
			in    payroll.PayInput
			field string
		}{
			{"a negative pay", payroll.PayInput{BasePay: -1, EffectiveFrom: day(2026, 12, 1)}, "basePay"},
			{"no date", payroll.PayInput{BasePay: 1}, "effectiveFrom"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := w.env.Payroll.SetPay(ctx, w.admin, budi.ID, tc.in)
				var input *payroll.InputError
				require.ErrorAs(t, err, &input)
				require.Equal(t, tc.field, input.Field)
			})
		}
	})
}

func TestEmployeeAuthorization(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	slamet := w.create(t, payroll.NewEmployee{
		Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000,
	})
	// An admin limited to Kos Melati: employees are organization-wide, so this admin gets nothing.
	joko, err := w.env.Members.Invite(ctx, w.admin, member.Invite{
		Phone: "0812-7110-0008", Name: "Mas Joko", Roles: []member.RoleGrant{{Role: authz.RoleAdmin, PropertyID: w.melati.ID}},
	})
	require.NoError(t, err)
	limited := w.env.Principal(t, w.org.ID, joko.UserID)

	newEmployee := payroll.NewEmployee{Details: payroll.Details{Name: "Pak Agus"}, StartedOn: day(2026, 11, 1)}
	calls := map[string]func(p authz.Principal) error{
		"list": func(p authz.Principal) error {
			_, err := w.env.Payroll.List(ctx, p, payroll.ListQuery{})
			return err
		},
		"get": func(p authz.Principal) error {
			_, err := w.env.Payroll.Get(ctx, p, slamet.ID)
			return err
		},
		"list pay": func(p authz.Principal) error {
			_, err := w.env.Payroll.ListPay(ctx, p, slamet.ID)
			return err
		},
		"create": func(p authz.Principal) error {
			_, err := w.env.Payroll.Create(ctx, p, newEmployee)
			return err
		},
		"update": func(p authz.Principal) error {
			_, err := w.env.Payroll.Update(ctx, p, slamet.ID, payroll.Update{Details: payroll.Details{Name: "Pak Slamet"}})
			return err
		},
		"set pay": func(p authz.Principal) error {
			_, err := w.env.Payroll.SetPay(ctx, p, slamet.ID, payroll.PayInput{BasePay: 1, EffectiveFrom: day(2026, 12, 1)})
			return err
		},
	}
	reads := map[string]bool{"list": true, "get": true, "list pay": true}
	who := []struct {
		name       string
		p          authz.Principal
		read, edit bool
	}{
		{"admin", w.admin, true, true},
		{"supervisor", w.supervisor, true, false},
		{"karyawan", w.karyawan, false, false},
		{"admin limited to a property", limited, false, false},
	}
	for _, pr := range who {
		for name, call := range calls {
			t.Run(pr.name+" "+name, func(t *testing.T) {
				err := call(pr.p)
				allowed := pr.edit
				if reads[name] {
					allowed = pr.read
				}
				if allowed {
					require.NoError(t, err)
					return
				}
				require.ErrorIs(t, err, authz.ErrForbidden)
			})
		}
	}

	t.Run("a denial is audited", func(t *testing.T) {
		var denied int
		for _, a := range w.env.AuditLog(t, w.org.ID) {
			if a.Decision == "deny" && a.Action == authz.ActionEmployeeManage && a.ActorStaffUserID.UUID == w.org.Karyawan.UserID {
				denied++
			}
		}
		require.Equal(t, 3, denied, "create, update and set pay")
	})
}

func TestListEmployees(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.create(t, payroll.NewEmployee{
		Details:   payroll.Details{Name: "Bu Rahayu", JobTitle: "Kebersihan", Phone: "0813-7110-5001"},
		StartedOn: day(2026, 3, 1), BasePay: 1_800_000,
	})
	w.create(t, payroll.NewEmployee{
		Details:   payroll.Details{Name: "Agus Salim", JobTitle: "Penjaga", PropertyID: &w.melati.ID},
		StartedOn: day(2025, 1, 15), BasePay: 2_000_000,
	})
	cahyo := w.create(t, payroll.NewEmployee{
		Details:   payroll.Details{Name: "Cahyo", JobTitle: "Penagih", PropertyID: &w.melati.ID, MembershipID: &w.karyawan.MembershipID},
		StartedOn: day(2026, 8, 1), BasePay: 1_500_000,
	})
	_, err := w.env.Payroll.Update(ctx, w.admin, cahyo.ID, payroll.Update{
		Details: payroll.Details{Name: "Cahyo", JobTitle: "Penagih", PropertyID: &w.melati.ID, MembershipID: &w.karyawan.MembershipID},
		EndedOn: ptr(day(2026, 10, 31)),
	})
	require.NoError(t, err)

	names := func(es []payroll.Employee) []string {
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.Name
		}
		return out
	}
	tests := []struct {
		name string
		q    payroll.ListQuery
		want []string
	}{
		{"every employee by name", payroll.ListQuery{}, []string{"Agus Salim", "Bu Rahayu", "Cahyo"}},
		{"by name, reversed", payroll.ListQuery{Sort: "-name"}, []string{"Cahyo", "Bu Rahayu", "Agus Salim"}},
		{"by start date", payroll.ListQuery{Sort: "startedOn"}, []string{"Agus Salim", "Bu Rahayu", "Cahyo"}},
		{"by start date, reversed", payroll.ListQuery{Sort: "-startedOn"}, []string{"Cahyo", "Bu Rahayu", "Agus Salim"}},
		{"q matches a name", payroll.ListQuery{Search: listing.NewSearch("rahay")}, []string{"Bu Rahayu"}},
		{"q matches a job title", payroll.ListQuery{Search: listing.NewSearch("penJAGA")}, []string{"Agus Salim"}},
		{"q matches a national phone", payroll.ListQuery{Search: listing.NewSearch("0813 7110")}, []string{"Bu Rahayu"}},
		{"q matches a phone with 62", payroll.ListQuery{Search: listing.NewSearch("6281371105001")}, []string{"Bu Rahayu"}},
		{"q matches a phone with +62", payroll.ListQuery{Search: listing.NewSearch("+62 813-7110")}, []string{"Bu Rahayu"}},
		{"a property", payroll.ListQuery{PropertyID: w.melati.ID}, []string{"Agus Salim", "Cahyo"}},
		{"active", payroll.ListQuery{Status: payroll.StatusActive}, []string{"Agus Salim", "Bu Rahayu"}},
		{"ended", payroll.ListQuery{Status: payroll.StatusEnded}, []string{"Cahyo"}},
		{"page 2 of size 2", payroll.ListQuery{Page: listing.Page{Number: 2, Size: 2}}, []string{"Cahyo"}},
		{"past the last page", payroll.ListQuery{Page: listing.Page{Number: 5, Size: 2}}, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := w.env.Payroll.List(ctx, w.supervisor, tc.q)
			require.NoError(t, err)
			require.Equal(t, tc.want, names(res.Items))
		})
	}

	t.Run("total counts every match on all pages", func(t *testing.T) {
		res, err := w.env.Payroll.List(ctx, w.admin, payroll.ListQuery{Page: listing.Page{Number: 1, Size: 1}})
		require.NoError(t, err)
		require.Len(t, res.Items, 1)
		require.Equal(t, int64(3), res.Total)
		res, err = w.env.Payroll.List(ctx, w.admin, payroll.ListQuery{Status: payroll.StatusEnded})
		require.NoError(t, err)
		require.Equal(t, int64(1), res.Total)
	})

	t.Run("each item has its pay in force today", func(t *testing.T) {
		res, err := w.env.Payroll.List(ctx, w.admin, payroll.ListQuery{})
		require.NoError(t, err)
		for _, e := range res.Items {
			require.NotNil(t, e.CurrentBasePay, e.Name)
		}
		require.Equal(t, int64(2_000_000), *res.Items[0].CurrentBasePay)
	})

	t.Run("an unknown sort or status names the parameter", func(t *testing.T) {
		for field, q := range map[string]payroll.ListQuery{
			"sort":   {Sort: "createdAt"},
			"status": {Status: "upcoming"},
		} {
			_, err := w.env.Payroll.List(ctx, w.admin, q)
			var input *payroll.InputError
			require.ErrorAs(t, err, &input)
			require.Equal(t, field, input.Field)
		}
	})
}

// TestLeaseCollectorHistory checks the trigger on lease: a row when a lease is made, one when its
// collector changes, none when another term changes.
func TestLeaseCollectorHistory(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	unit, err := w.env.Properties.CreateUnit(ctx, w.admin, w.melati.ID, property.UnitInput{Label: "Kamar 1", Terms: testenv.Monthly(700_000)})
	require.NoError(t, err)
	rina, err := w.env.Tenants.Create(ctx, w.admin, tenant.Input{Name: "Rina Wulandari", Phone: "081271105101"})
	require.NoError(t, err)
	start := tenant.Today(w.env.Clock)
	lease, err := w.env.Tenants.CreateLease(ctx, w.admin, tenant.NewLease{
		TenantID: rina.ID, UnitID: unit.ID, TermMonths: 1,
		Terms: tenant.Terms{StartDate: start, CollectorMemberID: w.karyawan.MembershipID},
	})
	require.NoError(t, err)

	type change struct {
		collector uuid.NullUUID
	}
	history := func(t *testing.T) []change {
		t.Helper()
		var out []change
		err := w.env.Store.WithOrgTx(ctx, w.org.ID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT collector_staff_user_id FROM lease_collector_change
				WHERE lease_id = $1 ORDER BY seq`, lease.ID)
			if err != nil {
				return err
			}
			out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (change, error) {
				var c change
				return c, r.Scan(&c.collector)
			})
			return err
		})
		require.NoError(t, err)
		return out
	}
	karyawan := uuid.NullUUID{UUID: w.org.Karyawan.UserID, Valid: true}
	admin := uuid.NullUUID{UUID: w.org.Admin.UserID, Valid: true}

	steps := []struct {
		name  string
		terms tenant.Terms
		want  []change
	}{
		{"a new lease records its collector", tenant.Terms{}, []change{{karyawan}}},
		{"another deposit keeps the history", tenant.Terms{StartDate: start, DepositAmount: 500_000, CollectorMemberID: w.karyawan.MembershipID},
			[]change{{karyawan}}},
		{"another collector adds a row", tenant.Terms{StartDate: start, DepositAmount: 500_000, CollectorMemberID: w.admin.MembershipID},
			[]change{{karyawan}, {admin}}},
		{"no collector adds a row", tenant.Terms{StartDate: start, DepositAmount: 500_000},
			[]change{{karyawan}, {admin}, {}}},
	}
	for i, st := range steps {
		t.Run(st.name, func(t *testing.T) {
			if i > 0 {
				_, err := w.env.Tenants.UpdateLease(ctx, w.admin, lease.ID, st.terms)
				require.NoError(t, err)
			}
			require.Equal(t, st.want, history(t))
		})
	}
}

// TestAppendOnlyTables: the app role cannot change or remove pay and collector history, nor
// delete an employee.
func TestAppendOnlyTables(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.create(t, payroll.NewEmployee{Details: payroll.Details{Name: "Pak Slamet"}, StartedOn: day(2026, 10, 1), BasePay: 2_000_000})
	unit, err := w.env.Properties.CreateUnit(ctx, w.admin, w.melati.ID, property.UnitInput{Label: "Kamar 1", Terms: testenv.Monthly(700_000)})
	require.NoError(t, err)
	rina, err := w.env.Tenants.Create(ctx, w.admin, tenant.Input{Name: "Rina Wulandari", Phone: "081271105102"})
	require.NoError(t, err)
	_, err = w.env.Tenants.CreateLease(ctx, w.admin, tenant.NewLease{
		TenantID: rina.ID, UnitID: unit.ID, TermMonths: 1, Terms: tenant.Terms{StartDate: tenant.Today(w.env.Clock)},
	})
	require.NoError(t, err)

	tests := []struct {
		name string
		stmt string
	}{
		{"update a pay", "UPDATE employee_pay SET base_pay = 1"},
		{"delete a pay", "DELETE FROM employee_pay"},
		{"truncate pay", "TRUNCATE employee_pay"},
		{"delete an employee", "DELETE FROM employee"},
		{"truncate employees", "TRUNCATE employee CASCADE"},
		{"update a collector change", "UPDATE lease_collector_change SET collector_staff_user_id = NULL"},
		{"delete a collector change", "DELETE FROM lease_collector_change"},
		{"truncate collector changes", "TRUNCATE lease_collector_change"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := w.env.Store.WithOrgTx(ctx, w.org.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, tc.stmt)
				return err
			})
			var pgErr *pgconn.PgError
			require.True(t, errors.As(err, &pgErr), "expected a Postgres error, got %v", err)
			require.Equal(t, "42501", pgErr.Code, "expected insufficient_privilege")
		})
	}
}
