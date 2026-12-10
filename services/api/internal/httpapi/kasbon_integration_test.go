//go:build integration

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi/apigen"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/testenv"
)

// TestKasbonAndAdjustmentsOverHTTP covers the kasbon and payroll adjustment endpoints: their
// status codes, error codes and fields, and the shapes the web relies on. The clock reads
// 2 November 2026 in Jakarta.
func TestKasbonAndAdjustmentsOverHTTP(t *testing.T) {
	env := testenv.New(t)
	o := env.CreateOrg(t, "Griya Sejahtera", "0812751")
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{
		Log: env.Log, DB: env.Store, Auth: env.Auth, Authz: env.Authz, Members: env.Members,
		Properties: env.Properties, Tenants: env.Tenants, Payroll: env.Payroll,
		CookieSecure: false, AllowedOrigins: []string{origin},
	}).Handler())
	t.Cleanup(srv.Close)

	orgPath := "/api/orgs/" + o.ID.String()
	admin := newClient(t, srv.URL)
	admin.signIn(env, o.Admin.Phone)
	supervisor := newClient(t, srv.URL)
	supervisor.signIn(env, o.Supervisor.Phone)
	karyawan := newClient(t, srv.URL)
	karyawan.signIn(env, o.Karyawan.Phone)

	requireError := func(t *testing.T, resp result, body []byte, status int, code, field string) {
		t.Helper()
		require.Equal(t, status, resp.StatusCode, string(body))
		e := decode[apigen.Error](t, body).Error
		require.Equal(t, code, e.Code)
		if field == "" {
			require.Nil(t, e.Field)
		} else {
			require.NotNil(t, e.Field, string(body))
			require.Equal(t, field, *e.Field)
		}
		require.NotEmpty(t, e.Message)
	}

	resp, body := admin.do(http.MethodPost, orgPath+"/employees", map[string]any{
		"name": "Pak Slamet", "jobTitle": "Penjaga", "startedOn": "2026-10-01", "basePay": 2_000_000,
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
	slamet := decode[apigen.Employee](t, body)
	require.Zero(t, slamet.OutstandingKasbon)
	employeePath := orgPath + "/employees/" + slamet.Id.String()
	kasbonPath := employeePath + "/kasbon"
	adjustmentsPath := employeePath + "/adjustments"

	kasbonBody := map[string]any{
		"amount": 600_000, "installment": 200_000, "givenOn": "2026-10-10", "method": "cash",
		"note": "Biaya sekolah", "requestId": uuid.New(),
	}
	var kasbon apigen.Kasbon

	t.Run("createKasbon", func(t *testing.T) {
		resp, body := admin.do(http.MethodPost, kasbonPath, kasbonBody)
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
		kasbon = decode[apigen.Kasbon](t, body)
		require.Equal(t, int64(600_000), kasbon.Outstanding)
		require.Equal(t, apigen.KasbonStatusOpen, kasbon.Status)
		require.Equal(t, o.Admin.Name, *kasbon.RecordedByName)
		require.Contains(t, string(body), `"givenOn":"2026-10-10"`)
		require.Contains(t, string(body), `"repayments":[]`)

		resp, body = admin.do(http.MethodPost, kasbonPath, kasbonBody)
		require.Equal(t, http.StatusOK, resp.StatusCode, "a replay answers 200: "+string(body))
		require.Equal(t, kasbon.Id, decode[apigen.Kasbon](t, body).Id)

		tests := []struct {
			name   string
			body   any
			status int
			code   string
			field  string
		}{
			{"the same requestId with another body", map[string]any{
				"amount": 700_000, "installment": 200_000, "givenOn": "2026-10-10", "method": "cash", "requestId": kasbonBody["requestId"],
			}, http.StatusConflict, "request_id_reused", "requestId"},
			{"an installment above the amount", map[string]any{
				"amount": 100_000, "installment": 200_000, "givenOn": "2026-10-10", "method": "cash", "requestId": uuid.New(),
			}, http.StatusBadRequest, "invalid_input", "installment"},
			{"a day after today", map[string]any{
				"amount": 100_000, "installment": 100_000, "givenOn": "2026-11-03", "method": "cash", "requestId": uuid.New(),
			}, http.StatusBadRequest, "invalid_input", "givenOn"},
			{"an unknown field", map[string]any{
				"amount": 100_000, "installment": 100_000, "givenOn": "2026-10-10", "method": "cash", "requestId": uuid.New(), "bunga": 0,
			}, http.StatusBadRequest, "invalid_json", ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodPost, kasbonPath, tc.body)
				requireError(t, resp, body, tc.status, tc.code, tc.field)
			})
		}

		fresh := map[string]any{"amount": 1, "installment": 1, "givenOn": "2026-10-10", "method": "cash", "requestId": uuid.New()}
		resp, body = supervisor.do(http.MethodPost, kasbonPath, fresh)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = karyawan.do(http.MethodPost, kasbonPath, fresh)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodPost, orgPath+"/employees/"+uuid.NewString()+"/kasbon", fresh)
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
	})

	t.Run("listKasbon", func(t *testing.T) {
		resp, body := supervisor.do(http.MethodGet, kasbonPath, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		list := decode[apigen.KasbonList](t, body)
		require.Len(t, list, 1)
		require.Equal(t, kasbon.Id, list[0].Id)
		resp, body = karyawan.do(http.MethodGet, kasbonPath, nil)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodGet, orgPath+"/employees/"+uuid.NewString()+"/kasbon", nil)
		requireError(t, resp, body, http.StatusNotFound, "employee_not_found", "")
	})

	t.Run("recordKasbonRepayment", func(t *testing.T) {
		repaymentsPath := kasbonPath + "/" + kasbon.Id.String() + "/repayments"
		repayment := map[string]any{"amount": 250_000, "receivedOn": "2026-10-20", "requestId": uuid.New()}
		resp, body := admin.do(http.MethodPost, repaymentsPath, repayment)
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
		got := decode[apigen.Kasbon](t, body)
		require.Equal(t, int64(250_000), got.Repaid)
		require.Equal(t, int64(350_000), got.Outstanding)
		require.Len(t, got.Repayments, 1)
		require.Equal(t, apigen.KasbonRepaymentKind("cash"), got.Repayments[0].Kind)
		require.Contains(t, string(body), `"receivedOn":"2026-10-20"`)

		resp, body = admin.do(http.MethodPost, repaymentsPath, repayment)
		require.Equal(t, http.StatusOK, resp.StatusCode, "a replay answers 200: "+string(body))
		require.Equal(t, int64(350_000), decode[apigen.Kasbon](t, body).Outstanding)

		tests := []struct {
			name   string
			path   string
			body   any
			status int
			code   string
			field  string
		}{
			{"more than what is left", repaymentsPath, map[string]any{"amount": 350_001, "receivedOn": "2026-10-21", "requestId": uuid.New()},
				http.StatusConflict, "kasbon_repayment_above_outstanding", "amount"},
			{"a day before the kasbon", repaymentsPath, map[string]any{"amount": 1, "receivedOn": "2026-10-09", "requestId": uuid.New()},
				http.StatusBadRequest, "invalid_input", "receivedOn"},
			{"an unknown kasbon", kasbonPath + "/" + uuid.NewString() + "/repayments",
				map[string]any{"amount": 1, "receivedOn": "2026-10-21", "requestId": uuid.New()}, http.StatusNotFound, "kasbon_not_found", ""},
			{"a malformed kasbon id", kasbonPath + "/bukan-id/repayments",
				map[string]any{"amount": 1, "receivedOn": "2026-10-21", "requestId": uuid.New()}, http.StatusNotFound, "kasbon_not_found", ""},
			{"an unknown field", repaymentsPath, map[string]any{"amount": 1, "receivedOn": "2026-10-21", "requestId": uuid.New(), "kind": "payslip"},
				http.StatusBadRequest, "invalid_json", ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodPost, tc.path, tc.body)
				requireError(t, resp, body, tc.status, tc.code, tc.field)
			})
		}
		resp, body = supervisor.do(http.MethodPost, repaymentsPath, map[string]any{"amount": 1, "receivedOn": "2026-10-21", "requestId": uuid.New()})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
	})

	var adjustment apigen.PayrollAdjustment

	t.Run("createPayrollAdjustment", func(t *testing.T) {
		in := map[string]any{"month": "2026-11", "kind": "overtime", "amount": 150_000, "note": "Lembur jaga malam", "requestId": uuid.New()}
		resp, body := admin.do(http.MethodPost, adjustmentsPath, in)
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
		adjustment = decode[apigen.PayrollAdjustment](t, body)
		require.Equal(t, "2026-11", adjustment.Month)
		require.Equal(t, apigen.PayrollAdjustmentKind("overtime"), adjustment.Kind)
		require.Nil(t, adjustment.Void)
		require.Contains(t, string(body), `"allowedActions":["void"]`)

		resp, body = admin.do(http.MethodPost, adjustmentsPath, in)
		require.Equal(t, http.StatusOK, resp.StatusCode, "a replay answers 200: "+string(body))
		require.Equal(t, adjustment.Id, decode[apigen.PayrollAdjustment](t, body).Id)

		tests := []struct {
			name   string
			body   any
			status int
			code   string
			field  string
		}{
			{"a malformed month", map[string]any{"month": "2026-13", "kind": "bonus", "amount": 1, "note": "Bonus", "requestId": uuid.New()},
				http.StatusBadRequest, "invalid_input", "month"},
			{"a month after next month", map[string]any{"month": "2027-01", "kind": "bonus", "amount": 1, "note": "Bonus", "requestId": uuid.New()},
				http.StatusBadRequest, "invalid_input", "month"},
			{"a blank note", map[string]any{"month": "2026-11", "kind": "bonus", "amount": 1, "note": "  ", "requestId": uuid.New()},
				http.StatusBadRequest, "invalid_input", "note"},
			{"the same requestId with another body", map[string]any{"month": "2026-11", "kind": "bonus", "amount": 150_000,
				"note": "Lembur jaga malam", "requestId": in["requestId"]}, http.StatusConflict, "request_id_reused", "requestId"},
			{"an unknown field", map[string]any{"month": "2026-11", "kind": "bonus", "amount": 1, "note": "Bonus", "requestId": uuid.New(), "hours": 2},
				http.StatusBadRequest, "invalid_json", ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodPost, adjustmentsPath, tc.body)
				requireError(t, resp, body, tc.status, tc.code, tc.field)
			})
		}
		resp, body = karyawan.do(http.MethodPost, adjustmentsPath, map[string]any{"month": "2026-11", "kind": "bonus", "amount": 1, "note": "Bonus", "requestId": uuid.New()})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
	})

	t.Run("listPayrollAdjustments", func(t *testing.T) {
		resp, body := supervisor.do(http.MethodGet, adjustmentsPath+"?month=2026-11", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		list := decode[apigen.PayrollAdjustmentList](t, body)
		require.Len(t, list, 1)
		require.Equal(t, adjustment.Id, list[0].Id)

		resp, body = admin.do(http.MethodGet, adjustmentsPath+"?month=2026-10", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		require.Equal(t, "[]", string(body[:2]), "an empty array, not null: "+string(body))

		for _, tc := range []struct{ name, query string }{
			{"no month", ""}, {"an empty month", "?month="}, {"a full date", "?month=2026-11-01"}, {"month 13", "?month=2026-13"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp, body := admin.do(http.MethodGet, adjustmentsPath+tc.query, nil)
				requireError(t, resp, body, http.StatusBadRequest, "invalid_input", "month")
			})
		}
		resp, body = karyawan.do(http.MethodGet, adjustmentsPath+"?month=2026-11", nil)
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
	})

	t.Run("voidPayrollAdjustment", func(t *testing.T) {
		voidPath := adjustmentsPath + "/" + adjustment.Id.String() + "/void"
		resp, body := supervisor.do(http.MethodPost, voidPath, map[string]any{"reason": "Salah input"})
		requireError(t, resp, body, http.StatusForbidden, "forbidden", "")
		resp, body = admin.do(http.MethodPost, voidPath, map[string]any{"reason": " "})
		requireError(t, resp, body, http.StatusBadRequest, "invalid_input", "reason")
		resp, body = admin.do(http.MethodPost, voidPath, map[string]any{"reason": "Salah input", "by": "admin"})
		requireError(t, resp, body, http.StatusBadRequest, "invalid_json", "")

		resp, body = admin.do(http.MethodPost, voidPath, map[string]any{"reason": "Salah input"})
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		got := decode[apigen.PayrollAdjustment](t, body)
		require.NotNil(t, got.Void)
		require.Equal(t, "Salah input", got.Void.Reason)
		require.Equal(t, o.Admin.Name, *got.Void.VoidedByName)
		require.Contains(t, string(body), `"allowedActions":[]`)

		resp, body = admin.do(http.MethodPost, voidPath, map[string]any{"reason": "Lagi"})
		requireError(t, resp, body, http.StatusConflict, "payroll_adjustment_voided", "")
		resp, body = admin.do(http.MethodPost, adjustmentsPath+"/"+uuid.NewString()+"/void", map[string]any{"reason": "Salah input"})
		requireError(t, resp, body, http.StatusNotFound, "payroll_adjustment_not_found", "")
		resp, body = admin.do(http.MethodPost, adjustmentsPath+"/bukan-id/void", map[string]any{"reason": "Salah input"})
		requireError(t, resp, body, http.StatusNotFound, "payroll_adjustment_not_found", "")

		resp, body = supervisor.do(http.MethodGet, adjustmentsPath+"?month=2026-11", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		list := decode[apigen.PayrollAdjustmentList](t, body)
		require.Len(t, list, 1)
		require.NotNil(t, list[0].Void, "a voided adjustment stays listed with its void")
	})

	t.Run("getEmployee shows the outstanding kasbon", func(t *testing.T) {
		resp, body := supervisor.do(http.MethodGet, employeePath, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		require.Equal(t, int64(350_000), decode[apigen.Employee](t, body).OutstandingKasbon)
		require.Contains(t, string(body), `"outstandingKasbon":350000`)
		require.Contains(t, string(body), `"nextKasbonDeduction":200000`)

		resp, body = admin.do(http.MethodGet, orgPath+"/employees", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
		page := decode[apigen.EmployeePage](t, body)
		require.Len(t, page.Items, 1)
		require.Equal(t, int64(350_000), page.Items[0].OutstandingKasbon)
	})
}
