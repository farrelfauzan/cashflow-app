package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/farrelfauzan/cashflow-app/services/api/internal/httpapi/apigen"
	"github.com/farrelfauzan/cashflow-app/services/api/internal/payroll"
)

func (s *Server) listEmployees(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	lp, ok := s.readListParams(w, r, withPropertyID)
	if !ok {
		return
	}
	res, err := s.Payroll.List(r.Context(), p, payroll.ListQuery{
		Page: lp.page, Search: lp.search, PropertyID: lp.propertyID, Status: lp.status, Sort: lp.sort,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]apigen.Employee, len(res.Items))
	for i, e := range res.Items {
		items[i] = toAPIEmployee(e)
	}
	s.writeJSON(w, http.StatusOK, apigen.EmployeePage{
		Items: items, Page: res.Page.Number, PageSize: res.Page.Size, Total: int(res.Total),
	})
}

func (s *Server) createEmployee(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	var body apigen.EmployeeCreate
	keys, ok := s.decodeKeys(w, r, &body)
	if !ok {
		return
	}
	// A base pay of 0 is allowed, so a missing one must not read as 0.
	if _, sent := keys["basePay"]; !sent {
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", basePayRequired, "basePay")
		return
	}
	e, err := s.Payroll.Create(r.Context(), p, payroll.NewEmployee{
		Details:   employeeDetails(body.Name, body.Phone, body.JobTitle, body.PropertyId, body.MembershipId, body.CommissionEligible),
		StartedOn: body.StartedOn.Time, BasePay: body.BasePay,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, toAPIEmployee(e))
}

func (s *Server) getEmployee(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	e, err := s.Payroll.Get(r.Context(), p, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, toAPIEmployee(e))
}

func (s *Server) updateEmployee(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	var body apigen.EmployeeUpdate
	if !s.decode(w, r, &body) {
		return
	}
	in := payroll.Update{
		Details: employeeDetails(body.Name, body.Phone, body.JobTitle, body.PropertyId, body.MembershipId, body.CommissionEligible),
	}
	if body.EndedOn != nil {
		in.EndedOn = &body.EndedOn.Time
	}
	e, err := s.Payroll.Update(r.Context(), p, id, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, toAPIEmployee(e))
}

func (s *Server) listEmployeePay(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	rows, err := s.Payroll.ListPay(r.Context(), p, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make(apigen.EmployeePayHistory, len(rows))
	for i, row := range rows {
		out[i] = toAPIEmployeePay(row)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) setEmployeePay(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFrom(r.Context())
	if !ok {
		s.fail(w, r, errMissingContext)
		return
	}
	id, ok := s.employeeID(w, r)
	if !ok {
		return
	}
	var body apigen.EmployeePayInput
	keys, ok := s.decodeKeys(w, r, &body)
	if !ok {
		return
	}
	if _, sent := keys["basePay"]; !sent {
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", basePayRequired, "basePay")
		return
	}
	pay, err := s.Payroll.SetPay(r.Context(), p, id, payroll.PayInput{BasePay: body.BasePay, EffectiveFrom: body.EffectiveFrom.Time})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusCreated, toAPIEmployeePay(pay))
}

// employeeID reads the employeeId path parameter; a malformed one is an unknown employee.
func (s *Server) employeeID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "employeeID"))
	if err != nil {
		s.writeError(w, http.StatusNotFound, "employee_not_found", employeeNotFoundMessage)
		return uuid.Nil, false
	}
	return id, true
}

const (
	employeeNotFoundMessage = "Karyawan tidak ditemukan."
	basePayRequired         = "Gaji pokok wajib diisi."
)

// failPayroll answers the payroll package's errors; it returns false for any other error.
func (s *Server) failPayroll(w http.ResponseWriter, err error) bool {
	var input *payroll.InputError
	switch {
	case errors.As(err, &input):
		s.writeErrorField(w, http.StatusBadRequest, "invalid_input", input.Message, input.Field)
	case errors.Is(err, payroll.ErrNotFound):
		s.writeError(w, http.StatusNotFound, "employee_not_found", employeeNotFoundMessage)
	case errors.Is(err, payroll.ErrMembershipTaken):
		s.writeErrorField(w, http.StatusConflict, "employee_membership_taken",
			"Anggota ini sudah terhubung dengan karyawan lain.", "membershipId")
	case errors.Is(err, payroll.ErrPayBeforeStart):
		s.writeErrorField(w, http.StatusBadRequest, "employee_pay_before_start",
			"Gaji pokok baru tidak bisa berlaku sebelum tanggal mulai kerja.", "effectiveFrom")
	case errors.Is(err, payroll.ErrPayAfterEnd):
		s.writeErrorField(w, http.StatusBadRequest, "employee_pay_after_end",
			"Gaji pokok baru tidak bisa berlaku setelah tanggal berhenti kerja.", "effectiveFrom")
	default:
		return false
	}
	return true
}

func employeeDetails(name string, phone, jobTitle *string, propertyID, membershipID *openapi_types.UUID, eligible *bool) payroll.Details {
	d := payroll.Details{Name: name, PropertyID: propertyID, MembershipID: membershipID}
	if phone != nil {
		d.Phone = *phone
	}
	if jobTitle != nil {
		d.JobTitle = *jobTitle
	}
	if eligible != nil {
		d.CommissionEligible = *eligible
	}
	return d
}

func toAPIEmployee(e payroll.Employee) apigen.Employee {
	out := apigen.Employee{
		Id: e.ID, Name: e.Name, Phone: e.Phone, JobTitle: e.JobTitle,
		PropertyId: e.PropertyID, PropertyName: e.PropertyName,
		MembershipId: e.MembershipID, MemberName: e.MemberName,
		CommissionEligible: e.CommissionEligible, StartedOn: openapi_types.Date{Time: e.StartedOn},
		Status: apigen.EmployeeStatus(e.Status), CurrentBasePay: e.CurrentBasePay, OutstandingKasbon: e.OutstandingKasbon,
		NextKasbonDeduction: e.NextKasbonDeduction,
		CreatedAt:           e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
	if e.EndedOn != nil {
		out.EndedOn = &openapi_types.Date{Time: *e.EndedOn}
	}
	return out
}

func toAPIEmployeePay(p payroll.Pay) apigen.EmployeePay {
	return apigen.EmployeePay{
		Id: p.ID, BasePay: p.BasePay, EffectiveFrom: openapi_types.Date{Time: p.EffectiveFrom},
		RecordedAt: p.RecordedAt, RecordedByName: p.RecordedByName,
	}
}
