import { z } from "zod";

import { readSearch, searchQuery } from "@/components/client/list/utils";
import type { SortOptions } from "@/components/client/list/type";
import type { ToastMessage } from "@/components/client/toast/type";
import { ApiError } from "@/lib/api/errors";
import type {
  Employee,
  EmployeeCreate,
  EmployeePay,
  EmployeeStatus,
  EmployeeUpdate,
  Member,
  Property,
} from "@/lib/api/generated/model";
import { everywhere, type AppAbility } from "@/lib/capabilities";
import { formatDate, formatTimestampDate } from "@/lib/format/date";
import { formatPhone } from "@/lib/format/phone";
import { formatRupiah, parseRupiahInput } from "@/lib/format/rupiah";

import type {
  EmployeeFormMode,
  EmployeeFormOutput,
  EmployeeFormValues,
  EmployeeListFilters,
  EmployeePayRowView,
  EmployeePermissions,
  EmployeeRowView,
  EmployeeSort,
  EmployeeStatusChoice,
  SelectOption,
} from "./type";

export const LOADING_TEXT = "Memuat…";

export const EMPLOYEES_TITLE = "Karyawan";
export const EMPLOYEES_SUBTITLE =
  "Gaji pokok, akun aplikasi dan komisi tagih karyawan.";
export const ADD_EMPLOYEE_TEXT = "Tambah karyawan";
export const LIST_LABEL = "Daftar karyawan";
export const SEARCH_LABEL = "Cari nama, peran atau nomor WA";

export const ALL_PROPERTIES = "all";
export const ALL_PROPERTIES_LABEL = "Semua properti";
export const NO_ACCOUNT = "none";
export const NO_ACCOUNT_LABEL = "Tanpa akun";
export const LINKED_ACCOUNT_LABEL = "Terhubung";
export const NO_BASE_PAY_TEXT = "—";

// Which controls show, from the member's ability (getOrgMe's capabilities), never from role names.
// Hiding is visibility only; the API checks every request.
export function employeePermissions(ability: AppAbility): EmployeePermissions {
  return {
    canManage: ability.can("manage", everywhere("employee")),
    canReadProperties: ability.can("read", "property"),
    canReadMembers: ability.can("read", everywhere("member")),
  };
}

// ---------- The list's URL state ----------

export const STATUS_PARAM = "status";

// "Masih bekerja" is the default and stays out of the URL.
export const DEFAULT_STATUS: EmployeeStatusChoice = "active";

export const STATUS_OPTIONS: readonly {
  value: EmployeeStatusChoice;
  label: string;
}[] = [
  { value: "active", label: "Masih bekerja" },
  { value: "ended", label: "Sudah berhenti" },
  { value: "all", label: "Semua" },
];

export const SORT_OPTIONS: SortOptions<EmployeeSort> = [
  { value: "name", label: "Nama A–Z" },
  { value: "-name", label: "Nama Z–A" },
  { value: "startedOn", label: "Mulai bekerja terlama" },
  { value: "-startedOn", label: "Mulai bekerja terbaru" },
];

// The status select's choice in the URL; anything else is the default, so a hand-edited URL never
// makes the API answer 400.
export function readStatusChoice(
  params: URLSearchParams,
): EmployeeStatusChoice {
  const raw = params.get(STATUS_PARAM);
  return (
    STATUS_OPTIONS.find((option) => option.value === raw)?.value ??
    DEFAULT_STATUS
  );
}

// The select's choice as a URL param: the default removes it.
export function statusParam(choice: EmployeeStatusChoice): string | null {
  return choice === DEFAULT_STATUS ? null : choice;
}

export function readEmployeeFilters(
  params: URLSearchParams,
): EmployeeListFilters {
  const choice = readStatusChoice(params);
  const status: EmployeeStatus | undefined =
    choice === "all" ? undefined : choice;
  return { q: searchQuery(readSearch(params)), status };
}

// "Tampilkan semua karyawan": the search off and every status, so an organization that has
// employees always shows some.
export const SHOW_ALL: Readonly<Record<string, string | null>> = {
  q: null,
  [STATUS_PARAM]: "all",
};

// ---------- Rows ----------

// Where the employee works: the property, or every property.
export function placeText(employee: Pick<Employee, "propertyName">): string {
  return employee.propertyName ?? ALL_PROPERTIES_LABEL;
}

// "Penagih · Kos Melati", or just the place when the job title is empty.
export function employeeDetailText(
  employee: Pick<Employee, "jobTitle" | "propertyName">,
): string {
  const job = employee.jobTitle.trim();
  return job === "" ? placeText(employee) : `${job} · ${placeText(employee)}`;
}

export function basePayText(
  employee: Pick<Employee, "currentBasePay">,
): string {
  return employee.currentBasePay === undefined
    ? NO_BASE_PAY_TEXT
    : formatRupiah(employee.currentBasePay);
}

export function endedChipText(
  employee: Pick<Employee, "status" | "endedOn">,
): string | null {
  if (employee.status !== "ended" || employee.endedOn === undefined) {
    return null;
  }
  return `Berhenti ${formatDate(employee.endedOn)}`;
}

export function employeeRow(employee: Employee): EmployeeRowView {
  return {
    id: employee.id,
    name: employee.name,
    detail: employeeDetailText(employee),
    ended: endedChipText(employee),
    hasAccount: employee.membershipId !== undefined,
    commission: employee.commissionEligible ? "Ya" : "Tidak",
    basePay: basePayText(employee),
  };
}

// The line under the name on the employee's page: "Penagih · Kos Melati · akun Mas Dimas Saputra ·
// 0812-3456-7890 · dapat komisi tagih · berhenti 30 Nov 2026".
export function employeeSummary(employee: Employee): string {
  const parts: string[] = [];
  const job = employee.jobTitle.trim();
  if (job !== "") parts.push(job);
  parts.push(placeText(employee));
  parts.push(
    employee.membershipId === undefined
      ? "tanpa akun"
      : `akun ${employee.memberName ?? ""}`.trim(),
  );
  if (employee.phone !== undefined) parts.push(formatPhone(employee.phone));
  if (employee.commissionEligible) parts.push("dapat komisi tagih");
  if (employee.endedOn !== undefined) {
    parts.push(`berhenti ${formatDate(employee.endedOn)}`);
  }
  return parts.join(" · ");
}

// An employee the page cannot show because it does not exist (404). A 403 (a member limited to a
// property) shows the API's own message instead.
export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404;
}

// ---------- Base pay history ----------

export const PAY_PANEL_TITLE = "Gaji pokok";
export const PAY_HISTORY_TITLE = "Riwayat gaji pokok";
export const NEW_PAY_TITLE = "Gaji pokok baru";
export const NO_PAY_HISTORY_TEXT = "Belum ada gaji pokok yang dicatat.";
export const PAY_HISTORY_ERROR_TEXT = "Riwayat gaji pokok tidak bisa dimuat.";
export const CURRENT_PAY_CHIP = "Berlaku sekarang";
export const FUTURE_PAY_CHIP = "Akan berlaku";
export const EDIT_PAY_TEXT = "Ubah gaji pokok";
export const VIEW_PAY_TEXT = "Lihat riwayat";
export const PAY_SAVED_NOTICE = "Gaji pokok baru disimpan.";

// The row in force on `today` (Jakarta): the API orders the history by effective date, newest
// first, and on the same date the latest recorded first, so it is the first row that has started.
export function payInForce(
  history: readonly EmployeePay[],
  today: string,
): EmployeePay | undefined {
  return history.find((row) => row.effectiveFrom <= today);
}

// Under the current base pay: "sejak 1 Des 2026" for the row in force, or "mulai 1 Jan 2027"
// when none has started yet; null without any row.
export function paySinceText(
  history: readonly EmployeePay[],
  today: string,
): string | null {
  const current = payInForce(history, today);
  if (current !== undefined)
    return `sejak ${formatDate(current.effectiveFrom)}`;
  const earliest = history.at(-1);
  return earliest === undefined
    ? null
    : `mulai ${formatDate(earliest.effectiveFrom)}`;
}

export function payHistoryRows(
  history: readonly EmployeePay[],
  today: string,
): EmployeePayRowView[] {
  const current = payInForce(history, today);
  return history.map((row) => {
    const recordedOn = formatTimestampDate(row.recordedAt);
    return {
      id: row.id,
      amount: formatRupiah(row.basePay),
      effective: `berlaku mulai ${formatDate(row.effectiveFrom)}`,
      recorded:
        row.recordedByName === undefined
          ? `dicatat ${recordedOn}`
          : `dicatat ${recordedOn} oleh ${row.recordedByName}`,
      chip:
        row.effectiveFrom > today
          ? FUTURE_PAY_CHIP
          : row === current
            ? CURRENT_PAY_CHIP
            : null,
    };
  });
}

// ---------- The add and edit form ----------

// The API's limits (EmployeeDetails).
export const EMPLOYEE_NAME_MAX_LENGTH = 100;
export const JOB_TITLE_MAX_LENGTH = 50;

export const EMPTY_NAME_MESSAGE = "Isi nama karyawan.";
export const EMPTY_BASE_PAY_MESSAGE = "Isi gaji pokok.";
export const INVALID_BASE_PAY_MESSAGE = "Tulis gaji pokok dengan angka saja.";
export const EMPTY_STARTED_ON_MESSAGE = "Isi tanggal mulai bekerja.";
export const EMPTY_EFFECTIVE_FROM_MESSAGE = "Isi tanggal berlaku.";

export const EMPLOYEE_FORM_TITLES: Record<EmployeeFormMode, string> = {
  create: "Tambah karyawan",
  edit: "Ubah data karyawan",
};
export const EMPLOYEE_FORM_DESCRIPTION =
  "Karyawan tidak harus punya akun aplikasi.";
export const EMPLOYEE_FORM_SUBMIT: Record<EmployeeFormMode, string> = {
  create: "Simpan karyawan",
  edit: "Simpan perubahan",
};
export const PHONE_HINT = "Slip gaji dikirim ke nomor ini.";
export const JOB_TITLE_PLACEHOLDER = "Penagih, Penjaga, Perawatan";
export const ENDED_ON_HINT =
  "Isi kalau ia sudah berhenti. Kosongkan kalau masih bekerja.";
export const ACCOUNT_HINT =
  "Pilih kalau ia juga memakai aplikasi, supaya tagihannya dihitung untuk komisi.";
export const COMMISSION_LABEL = "Dapat komisi tagih";
export const COMMISSION_HINT =
  "Komisi dihitung dari tagihan penyewa yang ia tagih. Perlu akun di aplikasi.";
export const MEMBER_SEARCH_PLACEHOLDER = "Cari nama anggota";
export const MEMBER_LIST_LABEL = "Daftar anggota";
export const MEMBERS_LOADING_TEXT = "Memuat anggota…";
export const NO_MEMBER_FOUND_TEXT = "Tidak ada anggota dengan nama itu.";

// The fields of the form an API error can name; any other goes to the alert.
export const EMPLOYEE_FORM_API_FIELDS = [
  "name",
  "phone",
  "jobTitle",
  "propertyId",
  "membershipId",
  "commissionEligible",
  "basePay",
  "startedOn",
  "endedOn",
] as const;

// The form's starting values: empty (starting today) when adding, the employee's own when
// changing them, with the number the way people read it.
export function employeeFormValues(
  employee: Employee | undefined,
  today: string,
): EmployeeFormValues {
  if (employee === undefined) {
    return {
      name: "",
      phone: "",
      jobTitle: "",
      propertyId: ALL_PROPERTIES,
      membershipId: NO_ACCOUNT,
      commissionEligible: false,
      basePay: "",
      startedOn: today,
      endedOn: "",
    };
  }
  return {
    name: employee.name,
    phone: employee.phone === undefined ? "" : formatPhone(employee.phone),
    jobTitle: employee.jobTitle,
    propertyId: employee.propertyId ?? ALL_PROPERTIES,
    membershipId: employee.membershipId ?? NO_ACCOUNT,
    commissionEligible: employee.commissionEligible,
    basePay: "",
    startedOn: employee.startedOn,
    endedOn: employee.endedOn ?? "",
  };
}

// The friendly early checks: a name, and when adding a base pay and a start date. The Go API
// checks everything again and its message always wins; nothing here is stricter than it.
export function employeeFormSchema(mode: EmployeeFormMode) {
  return z
    .object({
      name: z.string().trim().min(1, EMPTY_NAME_MESSAGE),
      phone: z.string().trim(),
      jobTitle: z.string().trim(),
      propertyId: z.string(),
      membershipId: z.string(),
      commissionEligible: z.boolean(),
      basePay: z.string(),
      startedOn: z.string(),
      endedOn: z.string(),
    })
    .superRefine((values, ctx) => {
      if (mode !== "create") return;
      if (values.basePay.trim() === "") {
        ctx.addIssue({
          code: "custom",
          path: ["basePay"],
          message: EMPTY_BASE_PAY_MESSAGE,
        });
      } else if (parseRupiahInput(values.basePay) === null) {
        ctx.addIssue({
          code: "custom",
          path: ["basePay"],
          message: INVALID_BASE_PAY_MESSAGE,
        });
      }
      if (values.startedOn === "") {
        ctx.addIssue({
          code: "custom",
          path: ["startedOn"],
          message: EMPTY_STARTED_ON_MESSAGE,
        });
      }
    })
    .transform((values): EmployeeFormOutput =>
      toEmployeeFormOutput(values, mode),
    );
}

// The checked text as the API's values. A blank number is no number; "Semua properti" and "Tanpa
// akun" are null; without an account there is no commission.
export function toEmployeeFormOutput(
  values: EmployeeFormValues,
  mode: EmployeeFormMode,
): EmployeeFormOutput {
  const phone = values.phone.trim();
  const membershipId =
    values.membershipId === NO_ACCOUNT || values.membershipId === ""
      ? null
      : values.membershipId;
  return {
    name: values.name.trim(),
    phone: phone === "" ? null : phone,
    jobTitle: values.jobTitle.trim(),
    propertyId:
      values.propertyId === ALL_PROPERTIES || values.propertyId === ""
        ? null
        : values.propertyId,
    membershipId,
    commissionEligible: membershipId !== null && values.commissionEligible,
    basePay: mode === "create" ? parseRupiahInput(values.basePay) : null,
    startedOn: values.startedOn,
    endedOn: values.endedOn === "" ? null : values.endedOn,
  };
}

function employeeDetails(output: EmployeeFormOutput) {
  return {
    name: output.name,
    phone: output.phone,
    jobTitle: output.jobTitle,
    propertyId: output.propertyId,
    membershipId: output.membershipId,
    commissionEligible: output.commissionEligible,
  };
}

// createEmployee's body. The schema requires the base pay when adding, so it is a number here.
export function toEmployeeCreate(output: EmployeeFormOutput): EmployeeCreate {
  if (output.basePay === null) {
    throw new Error("toEmployeeCreate needs the base pay");
  }
  return {
    ...employeeDetails(output),
    basePay: output.basePay,
    startedOn: output.startedOn,
  };
}

// updateEmployee's body: every field, the last day null for still working.
export function toEmployeeUpdate(output: EmployeeFormOutput): EmployeeUpdate {
  return { ...employeeDetails(output), endedOn: output.endedOn };
}

// "Tempat": every property, then the properties in the API's order. The employee's own property
// stays a choice when the list does not hold it (the member cannot list properties), so saving
// never moves the employee.
export function propertyOptions(
  properties: readonly Pick<Property, "id" | "name">[],
  employee: Pick<Employee, "propertyId" | "propertyName"> | undefined,
): SelectOption[] {
  const options: SelectOption[] = [
    { value: ALL_PROPERTIES, label: ALL_PROPERTIES_LABEL },
    ...properties.map((p) => ({ value: p.id, label: p.name })),
  ];
  const own = employee?.propertyId;
  if (own !== undefined && !options.some((o) => o.value === own)) {
    options.push({ value: own, label: employee?.propertyName ?? own });
  }
  return options;
}

// One member as a choice of "Akun di aplikasi": "Mas Dimas Saputra · Karyawan".
export function memberOptionLabel(member: Pick<Member, "name" | "roles">) {
  const roles = [...new Set(member.roles.map((role) => role.name))].join(", ");
  return roles === "" ? member.name : `${member.name} · ${roles}`;
}

export function accountOptions(
  members: readonly Pick<Member, "id" | "name" | "roles">[],
): SelectOption[] {
  return [
    { value: NO_ACCOUNT, label: NO_ACCOUNT_LABEL },
    ...members.map((m) => ({ value: m.id, label: memberOptionLabel(m) })),
  ];
}

// ---------- "Gaji pokok baru" ----------

export const PAY_FORM_API_FIELDS = ["basePay", "effectiveFrom"] as const;

export const payFormSchema = z.object({
  basePay: z.string().transform((text, ctx) => {
    const amount = text.trim() === "" ? null : parseRupiahInput(text);
    if (amount === null) {
      ctx.addIssue({
        code: "custom",
        message:
          text.trim() === ""
            ? EMPTY_BASE_PAY_MESSAGE
            : INVALID_BASE_PAY_MESSAGE,
      });
      return z.NEVER;
    }
    return amount;
  }),
  effectiveFrom: z.string().min(1, EMPTY_EFFECTIVE_FROM_MESSAGE),
});

// "Berlaku mulai"'s first value: today, moved into the employee's working days (their start date
// for someone who starts later, their last day for someone who has left). ISO dates compare as
// text.
export function payDefaultDate(
  today: string,
  startedOn: string,
  endedOn: string | undefined,
): string {
  if (today < startedOn) return startedOn;
  if (endedOn !== undefined && today > endedOn) return endedOn;
  return today;
}

// ---------- Notices and toasts ----------

export function employeeAddedNotice(name: string): string {
  return `${name} ditambahkan.`;
}

export function employeeSavedNotice(name: string): string {
  return `Data ${name} disimpan.`;
}

export function employeeAddedToast(name: string): ToastMessage {
  return { tone: "create", title: "Karyawan ditambahkan", description: name };
}

export function employeeSavedToast(name: string): ToastMessage {
  return { tone: "create", title: "Data karyawan disimpan", description: name };
}

export function paySavedToast(pay: Pick<EmployeePay, "effectiveFrom">) {
  const message: ToastMessage = {
    tone: "caution",
    title: "Gaji pokok baru disimpan",
    description: `Berlaku mulai ${formatDate(pay.effectiveFrom)}`,
  };
  return message;
}

// The iPad table's columns: employee, account, commission, base pay and the chevron.
export const EMPLOYEE_TABLE_COLUMNS =
  "grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,0.8fr)_minmax(0,1fr)_20px]";
