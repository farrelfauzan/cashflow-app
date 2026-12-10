import { describe, expect, it } from "vitest";

import type {
  Capability,
  Employee,
  EmployeePay,
} from "@/lib/api/generated/model";
import { createAppAbility } from "@/lib/capabilities";

import type { EmployeeFormValues } from "./type";
import {
  accountOptions,
  ALL_PROPERTIES,
  employeeDetailText,
  employeeFormSchema,
  employeeFormValues,
  employeePermissions,
  employeeRow,
  employeeSummary,
  endedChipText,
  memberOptionLabel,
  NO_ACCOUNT,
  payFormSchema,
  payHistoryRows,
  payInForce,
  payDefaultDate,
  paySinceText,
  propertyOptions,
  readEmployeeFilters,
  readStatusChoice,
  statusParam,
  toEmployeeCreate,
  toEmployeeFormOutput,
  toEmployeeUpdate,
} from "./utils";

const EMPLOYEE: Employee = {
  id: "e-1",
  name: "Pak Darto Sulistyo",
  phone: "+6281234567890",
  jobTitle: "Penagih",
  propertyId: "p-1",
  propertyName: "Kos Melati",
  membershipId: "m-1",
  memberName: "Mas Dimas Saputra",
  commissionEligible: true,
  startedOn: "2026-11-01",
  status: "active",
  currentBasePay: 2_500_000,
  createdAt: "2026-11-01T02:00:00Z",
  updatedAt: "2026-11-01T02:00:00Z",
};

const BARE: Employee = {
  id: "e-2",
  name: "Bu Sumarni",
  jobTitle: "",
  commissionEligible: false,
  startedOn: "2026-12-15",
  status: "active",
  createdAt: "2026-12-01T02:00:00Z",
  updatedAt: "2026-12-01T02:00:00Z",
};

function pay(id: string, basePay: number, effectiveFrom: string): EmployeePay {
  return {
    id,
    basePay,
    effectiveFrom,
    recordedAt: "2026-11-30T03:00:00Z",
    recordedByName: "Pak Hendra Gunawan",
  };
}

function capabilities(
  entries: Record<string, Capability["access"]>,
): Capability[] {
  return Object.entries(entries).map(([action, access]) => ({
    action,
    access,
  }));
}

describe("employeePermissions", () => {
  it("lets an admin of the whole organization manage employees", () => {
    const ability = createAppAbility(
      capabilities({
        "employee:read": "allow",
        "employee:manage": "allow",
        "property:read": "allow",
        "member:read": "allow",
      }),
    );
    expect(employeePermissions(ability)).toEqual({
      canManage: true,
      canReadProperties: true,
      canReadMembers: true,
    });
  });

  it("gives the Supervisor no write and a conditional member list nothing", () => {
    const ability = createAppAbility(
      capabilities({
        "employee:read": "allow",
        "employee:manage": "deny",
        "property:read": "conditional",
        "member:read": "conditional",
      }),
    );
    expect(employeePermissions(ability)).toEqual({
      canManage: false,
      canReadProperties: true,
      canReadMembers: false,
    });
  });
});

describe("list URL", () => {
  it.each([
    { query: "", choice: "active", status: "active" },
    { query: "status=active", choice: "active", status: "active" },
    { query: "status=ended", choice: "ended", status: "ended" },
    { query: "status=all", choice: "all", status: undefined },
    { query: "status=gone", choice: "active", status: "active" },
  ])("reads $query as $choice", ({ query, choice, status }) => {
    const params = new URLSearchParams(query);
    expect(readStatusChoice(params)).toBe(choice);
    expect(readEmployeeFilters(params).status).toBe(status);
  });

  it("trims the search and leaves a blank one out", () => {
    expect(readEmployeeFilters(new URLSearchParams("q=+darto+")).q).toBe(
      "darto",
    );
    expect(readEmployeeFilters(new URLSearchParams("q=+")).q).toBeUndefined();
  });

  it("keeps the default status out of the URL", () => {
    expect(statusParam("active")).toBeNull();
    expect(statusParam("ended")).toBe("ended");
    expect(statusParam("all")).toBe("all");
  });
});

describe("rows", () => {
  it("joins the job title and the place", () => {
    expect(employeeDetailText(EMPLOYEE)).toBe("Penagih · Kos Melati");
  });

  it("shows only the place without a job title, every property without one", () => {
    expect(employeeDetailText(BARE)).toBe("Semua properti");
    expect(
      employeeDetailText({ jobTitle: "Penjaga", propertyName: undefined }),
    ).toBe("Penjaga · Semua properti");
  });

  it("makes a list row", () => {
    expect(employeeRow(EMPLOYEE)).toEqual({
      id: "e-1",
      name: "Pak Darto Sulistyo",
      detail: "Penagih · Kos Melati",
      ended: null,
      hasAccount: true,
      commission: "Ya",
      basePay: "Rp2.500.000",
    });
    expect(employeeRow(BARE)).toMatchObject({
      hasAccount: false,
      commission: "Tidak",
      basePay: "—",
    });
  });

  it("marks an employee who has left", () => {
    expect(endedChipText({ status: "ended", endedOn: "2026-11-30" })).toBe(
      "Berhenti 30 Nov 2026",
    );
    // A last day still ahead is not "Berhenti" yet.
    expect(
      endedChipText({ status: "active", endedOn: "2026-12-31" }),
    ).toBeNull();
  });

  it("sums the employee up on their page", () => {
    expect(employeeSummary({ ...EMPLOYEE, endedOn: "2026-12-31" })).toBe(
      "Penagih · Kos Melati · akun Mas Dimas Saputra · 0812-3456-7890 · dapat komisi tagih · berhenti 31 Des 2026",
    );
    expect(employeeSummary(BARE)).toBe("Semua properti · tanpa akun");
  });
});

describe("base pay history", () => {
  // Newest effective date first, as the API orders it.
  const history = [
    pay("future", 2_750_000, "2027-01-01"),
    pay("current", 2_500_000, "2026-11-01"),
    pay("old", 2_000_000, "2026-06-01"),
  ];

  it("finds the row in force today", () => {
    expect(payInForce(history, "2026-12-10")?.id).toBe("current");
    expect(payInForce(history, "2027-01-01")?.id).toBe("future");
    expect(payInForce(history, "2026-05-31")).toBeUndefined();
  });

  it("says since when, or from when none has started", () => {
    expect(paySinceText(history, "2026-12-10")).toBe("sejak 1 Nov 2026");
    expect(paySinceText([history[0]!], "2026-12-10")).toBe("mulai 1 Jan 2027");
    expect(paySinceText([], "2026-12-10")).toBeNull();
  });

  it("marks the row in force and the ones still to come", () => {
    const rows = payHistoryRows(history, "2026-12-10");
    expect(rows.map((row) => row.chip)).toEqual([
      "Akan berlaku",
      "Berlaku sekarang",
      null,
    ]);
    expect(rows[0]).toMatchObject({
      amount: "Rp2.750.000",
      effective: "berlaku mulai 1 Jan 2027",
      recorded: "dicatat 30 Nov 2026 oleh Pak Hendra Gunawan",
    });
  });

  it("leaves the recorder out when the API does not name one", () => {
    const [row] = payHistoryRows(
      [{ ...pay("a", 1, "2026-01-01"), recordedByName: undefined }],
      "2026-12-10",
    );
    expect(row?.recorded).toBe("dicatat 30 Nov 2026");
  });
});

describe("the employee form", () => {
  const filled: EmployeeFormValues = {
    name: "  Pak Darto Sulistyo ",
    phone: " 0812-3456-7890 ",
    jobTitle: " Penagih ",
    propertyId: "p-1",
    membershipId: "m-1",
    commissionEligible: true,
    basePay: "2.500.000",
    startedOn: "2026-12-01",
    endedOn: "",
  };

  it("starts empty, today, every property and no account when adding", () => {
    expect(employeeFormValues(undefined, "2026-12-10")).toEqual({
      name: "",
      phone: "",
      jobTitle: "",
      propertyId: ALL_PROPERTIES,
      membershipId: NO_ACCOUNT,
      commissionEligible: false,
      basePay: "",
      startedOn: "2026-12-10",
      endedOn: "",
    });
  });

  it("starts from the employee when changing them", () => {
    expect(employeeFormValues(BARE, "2026-12-10")).toMatchObject({
      phone: "",
      propertyId: ALL_PROPERTIES,
      membershipId: NO_ACCOUNT,
      endedOn: "",
    });
    expect(
      employeeFormValues({ ...EMPLOYEE, endedOn: "2026-12-31" }, "2026-12-10"),
    ).toMatchObject({
      phone: "0812-3456-7890",
      propertyId: "p-1",
      membershipId: "m-1",
      commissionEligible: true,
      endedOn: "2026-12-31",
    });
  });

  it("maps a new employee to EmployeeCreate", () => {
    expect(toEmployeeCreate(toEmployeeFormOutput(filled, "create"))).toEqual({
      name: "Pak Darto Sulistyo",
      phone: "0812-3456-7890",
      jobTitle: "Penagih",
      propertyId: "p-1",
      membershipId: "m-1",
      commissionEligible: true,
      basePay: 2_500_000,
      startedOn: "2026-12-01",
    });
  });

  it("sends null for every property, no account and no number, and no commission without an account", () => {
    const values = {
      ...filled,
      phone: "",
      propertyId: ALL_PROPERTIES,
      membershipId: NO_ACCOUNT,
      commissionEligible: true,
    };
    expect(toEmployeeCreate(toEmployeeFormOutput(values, "create"))).toEqual({
      name: "Pak Darto Sulistyo",
      phone: null,
      jobTitle: "Penagih",
      propertyId: null,
      membershipId: null,
      commissionEligible: false,
      basePay: 2_500_000,
      startedOn: "2026-12-01",
    });
  });

  it("maps a change to EmployeeUpdate, with the last day or null", () => {
    expect(
      toEmployeeUpdate(
        toEmployeeFormOutput({ ...filled, basePay: "" }, "edit"),
      ),
    ).toEqual({
      name: "Pak Darto Sulistyo",
      phone: "0812-3456-7890",
      jobTitle: "Penagih",
      propertyId: "p-1",
      membershipId: "m-1",
      commissionEligible: true,
      endedOn: null,
    });
    expect(
      toEmployeeUpdate(
        toEmployeeFormOutput({ ...filled, endedOn: "2026-12-31" }, "edit"),
      ).endedOn,
    ).toBe("2026-12-31");
  });

  it("asks for a name, a base pay and a start date when adding", () => {
    const result = employeeFormSchema("create").safeParse({
      ...filled,
      name: " ",
      basePay: "",
      startedOn: "",
    });
    expect(result.success).toBe(false);
    const messages = Object.fromEntries(
      (result.error?.issues ?? []).map((issue) => [
        issue.path.join("."),
        issue.message,
      ]),
    );
    expect(messages).toEqual({
      name: "Isi nama karyawan.",
      basePay: "Isi gaji pokok.",
      startedOn: "Isi tanggal mulai bekerja.",
    });
  });

  it("accepts a base pay of Rp0, as the API does", () => {
    const result = employeeFormSchema("create").safeParse({
      ...filled,
      basePay: "0",
    });
    expect(result.success && result.data.basePay).toBe(0);
  });

  it("does not ask for the base pay or start date when changing", () => {
    const result = employeeFormSchema("edit").safeParse({
      ...filled,
      basePay: "",
      startedOn: "",
    });
    expect(result.success).toBe(true);
  });
});

describe("choices", () => {
  it("offers every property first and keeps the employee's own", () => {
    expect(
      propertyOptions([{ id: "p-2", name: "Kontrakan Mawar" }], EMPLOYEE),
    ).toEqual([
      { value: ALL_PROPERTIES, label: "Semua properti" },
      { value: "p-2", label: "Kontrakan Mawar" },
      { value: "p-1", label: "Kos Melati" },
    ]);
    expect(propertyOptions([], undefined)).toEqual([
      { value: ALL_PROPERTIES, label: "Semua properti" },
    ]);
  });

  it("names a member with their roles once each", () => {
    expect(
      memberOptionLabel({
        name: "Mas Joko Prasetyo",
        roles: [
          { key: "karyawan", name: "Karyawan", builtin: true },
          { key: "admin", name: "Admin", builtin: true, propertyId: "p-1" },
          { key: "admin", name: "Admin", builtin: true, propertyId: "p-2" },
        ],
      }),
    ).toBe("Mas Joko Prasetyo · Karyawan, Admin");
    expect(memberOptionLabel({ name: "Bu Ani", roles: [] })).toBe("Bu Ani");
  });

  it("offers no account first", () => {
    expect(
      accountOptions([{ id: "m-1", name: "Mas Dimas Saputra", roles: [] }]),
    ).toEqual([
      { value: NO_ACCOUNT, label: "Tanpa akun" },
      { value: "m-1", label: "Mas Dimas Saputra" },
    ]);
  });
});

describe("payFormSchema", () => {
  it("turns the amount into integer rupiah", () => {
    expect(
      payFormSchema.parse({
        basePay: "2.750.000",
        effectiveFrom: "2027-01-01",
      }),
    ).toEqual({ basePay: 2_750_000, effectiveFrom: "2027-01-01" });
  });

  it("asks for an amount and a date", () => {
    const result = payFormSchema.safeParse({ basePay: "", effectiveFrom: "" });
    expect(result.error?.issues.map((issue) => issue.message)).toEqual([
      "Isi gaji pokok.",
      "Isi tanggal berlaku.",
    ]);
  });
});

describe("payDefaultDate", () => {
  it.each([
    [
      "today while working",
      "2026-12-10",
      "2026-11-10",
      undefined,
      "2026-12-10",
    ],
    [
      "the last day after leaving",
      "2026-12-10",
      "2026-01-05",
      "2026-11-30",
      "2026-11-30",
    ],
    [
      "the start for someone who starts later",
      "2026-12-10",
      "2027-01-02",
      undefined,
      "2027-01-02",
    ],
    [
      "today on the last day itself",
      "2026-12-10",
      "2026-01-05",
      "2026-12-10",
      "2026-12-10",
    ],
  ])("gives %s", (_name, today, startedOn, endedOn, want) => {
    expect(payDefaultDate(today, startedOn, endedOn)).toBe(want);
  });
});
