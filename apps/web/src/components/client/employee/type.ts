import type { Employee, EmployeeStatus } from "@/lib/api/generated/model";

// Which employee controls show, from the signed-in member's capabilities (getOrgMe), never from
// role names.
export type EmployeePermissions = {
  // "Tambah karyawan", "Ubah data" and "Ubah gaji pokok": the API accepts employee:manage only
  // for the whole organization (employees are organization-wide, decision 59).
  canManage: boolean;
  // "Tempat" offers the properties only to a member who may list them.
  canReadProperties: boolean;
  // "Akun di aplikasi" lists the members only for a member who may list them, which the API
  // allows for the whole organization only.
  canReadMembers: boolean;
};

// The status select of the list: the API's two statuses, or every employee. "active" is the
// default and stays out of the URL.
export type EmployeeStatusChoice = EmployeeStatus | "all";

// The employee filters, read from the URL. Each is undefined when it is not set, so the request
// and its query key leave it out.
export type EmployeeListFilters = {
  // The trimmed search.
  q: string | undefined;
  // What the API gets: undefined for "Semua".
  status: EmployeeStatus | undefined;
};

export type EmployeeSort = "name" | "-name" | "startedOn" | "-startedOn";

// One employee in the list, every value ready to show.
export type EmployeeRowView = {
  id: string;
  name: string;
  // "Penagih · Kos Melati", or just the place when the job title is empty.
  detail: string;
  // "Berhenti 30 Nov 2026" for an employee who has left; null otherwise.
  ended: string | null;
  // Linked to a member of the app.
  hasAccount: boolean;
  // "Ya" or "Tidak".
  commission: string;
  // "Rp2.500.000", or "—" before the first base pay applies.
  basePay: string;
};

// One row of "Riwayat gaji pokok".
export type EmployeePayRowView = {
  id: string;
  // "Rp2.500.000".
  amount: string;
  // "berlaku mulai 1 Des 2026".
  effective: string;
  // "dicatat 30 Nov 2026 oleh Pak Hendra Gunawan".
  recorded: string;
  chip: "Berlaku sekarang" | "Akan berlaku" | null;
};

// The panel of the employee screens: adding one, or changing the one given.
export type EmployeePanelState =
  { kind: "closed" } | { kind: "add" } | { kind: "edit"; employee: Employee };

// The add and edit form's fields, as text. "all" in propertyId means every property, "none" in
// membershipId no account (a select cannot hold an empty value).
export type EmployeeFormValues = {
  name: string;
  phone: string;
  jobTitle: string;
  propertyId: string;
  membershipId: string;
  commissionEligible: boolean;
  // Create only: digits grouped with dots.
  basePay: string;
  // Create only: YYYY-MM-DD.
  startedOn: string;
  // Edit only: YYYY-MM-DD, "" for still working.
  endedOn: string;
};

// What the form's checks hand on: the API's values, before they are split into EmployeeCreate or
// EmployeeUpdate.
export type EmployeeFormOutput = {
  name: string;
  phone: string | null;
  jobTitle: string;
  propertyId: string | null;
  membershipId: string | null;
  commissionEligible: boolean;
  // null when editing, where the base pay is not a field.
  basePay: number | null;
  startedOn: string;
  endedOn: string | null;
};

export type EmployeeFormMode = "create" | "edit";

// "Gaji pokok baru" in the pay panel.
export type EmployeePayFormValues = {
  basePay: string;
  effectiveFrom: string;
};

export type SelectOption = {
  value: string;
  label: string;
};
