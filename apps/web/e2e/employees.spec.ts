import {
  expect,
  test,
  type APIRequestContext,
  type Locator,
  type Page,
  type TestInfo,
} from "@playwright/test";

import type {
  Employee,
  EmployeeCreate,
  EmployeePage,
  EmployeeUpdate,
  MemberList,
  PropertyList,
} from "../src/lib/api/generated/model";
import { formatDate, jakartaToday } from "../src/lib/format/date";
import {
  dateControl,
  expectDayRefused,
  isCalendarField,
  setDate,
  shiftDay,
} from "./support/date-field";
import {
  attachFullPageScreenshot,
  trackOutsideRequests,
} from "./support/page-checks";
import {
  call,
  GRIYA,
  orgIdByName,
  staffApi,
  uniqueName,
} from "./support/payment-page";
import { projectName, type ProjectName } from "./support/projects";
import {
  isPhone,
  menuSections,
  openAccountMenu,
  openMenu,
  openSection,
  ORG_LANDING_URL,
  orgHomeOf,
} from "./support/shell";
import { HENDRA, SARI, type SeededStaff } from "./support/staff";

// "Karyawan" (W21a): the employee list, adding and changing an employee, and the base pay
// history, against the real API (seed-demo data). Pak Hendra is Admin of the whole of Griya
// Sejahtera and Supervisor in Kost Putri Anggrek; Mbak Sari is Admin limited to Kos Melati, so the
// API denies her employee:read (employees are organization-wide, decision 59). Every employee a
// test makes carries the run id and the project's word in its name. Linking an app account
// changes a seeded member, one per project, so parallel projects never link the same member;
// each run first unlinks the employees earlier runs of this spec linked to it.

const ANGGREK = "Kost Putri Anggrek";
const KOS_MELATI = "Kos Melati";
const FORBIDDEN_MESSAGE = "Anda tidak punya akses untuk tindakan ini.";
const MEMBERSHIP_TAKEN_MESSAGE =
  "Anggota ini sudah terhubung dengan karyawan lain.";
const PAY_BEFORE_START_MESSAGE =
  "Gaji pokok baru tidak bisa berlaku sebelum tanggal mulai kerja.";

// The seeded Griya Sejahtera member each project links an employee to. Not Mas Dimas Saputra:
// seed-demo links him to its own employee (P7-2), so linking him here would answer 409.
const LINKED_MEMBER: Record<ProjectName, string> = {
  ipad: "Mbak Sari Wulandari",
  phone: "Mas Joko Prasetyo",
  desktop: "Pak Budi Hartono",
};

// The names this spec gives the employees it links, so the cleanup unlinks only its own.
const LINKED_NAMES = /^(Mas Yanto Wibowo|Pak Slamet Riyadi) \d{4} /;

async function expectTouchTarget(locator: Locator) {
  const box = await locator.boundingBox();
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
}

// Text on the current page only: the app keeps a page it left in the DOM, hidden.
function visibleText(page: Page, text: string | RegExp): Locator {
  return page.getByText(text).filter({ visible: true });
}

function employeeList(page: Page): Locator {
  return page
    .getByRole("list", { name: "Daftar karyawan" })
    .filter({ visible: true });
}

async function openOrganization(
  page: Page,
  staff: SeededStaff,
  name: string,
): Promise<string> {
  await page.goto("/organizations");
  if (staff.organizations.length > 1) {
    await page
      .getByRole("list", { name: "Daftar usaha" })
      .getByRole("link", { name })
      .click();
  }
  await expect(page).toHaveURL(ORG_LANDING_URL);
  return orgHomeOf(page.url());
}

// Opens "Karyawan" from the menu, as a person would: the side menu on iPad and desktop,
// "Lainnya" on the phone.
async function openEmployeesFromMenu(page: Page, testInfo: TestInfo) {
  await openSection(page, testInfo, "Karyawan");
  await expect(page).toHaveURL(/\/o\/[0-9a-f-]{36}\/employees$/);
  await expect(
    page.getByRole("heading", { level: 1, name: "Karyawan" }),
  ).toBeVisible();
}

async function searchEmployee(page: Page, name: string): Promise<Locator> {
  await page
    .getByRole("searchbox", { name: "Cari nama, peran atau nomor WA" })
    .fill(name);
  await expect(page).toHaveURL(/[?&]q=/);
  const row = employeeList(page)
    .getByRole("listitem")
    .filter({ hasText: name });
  await expect(row).toHaveCount(1);
  return row;
}

async function propertyIdByName(
  api: APIRequestContext,
  orgId: string,
  name: string,
): Promise<string> {
  const list = await call<PropertyList>(
    api,
    "GET",
    `/orgs/${orgId}/properties?pageSize=100&q=${encodeURIComponent(name)}`,
    200,
  );
  const found = list.items.find((property) => property.name === name);
  if (found === undefined) throw new Error(`${name} is not seeded.`);
  return found.id;
}

async function memberIdByName(
  api: APIRequestContext,
  orgId: string,
  name: string,
): Promise<string> {
  const list = await call<MemberList>(
    api,
    "GET",
    `/orgs/${orgId}/members?status=active&q=${encodeURIComponent(name)}`,
    200,
  );
  const found = list.items.find((member) => member.name === name);
  if (found === undefined) throw new Error(`${name} is not seeded.`);
  return found.id;
}

async function createEmployee(
  api: APIRequestContext,
  orgId: string,
  data: EmployeeCreate,
): Promise<Employee> {
  return call<Employee>(api, "POST", `/orgs/${orgId}/employees`, 201, data);
}

async function updateEmployee(
  api: APIRequestContext,
  orgId: string,
  employeeId: string,
  data: EmployeeUpdate,
): Promise<void> {
  const response = await api.put(`/api/orgs/${orgId}/employees/${employeeId}`, {
    data,
  });
  expect(response.status(), await response.text()).toBe(200);
}

// Unlinks every employee an earlier run of this spec linked to the member, so the member is free
// again. An employee linked to it by anything else is a clash between specs, reported as such.
async function freeMember(
  api: APIRequestContext,
  orgId: string,
  memberId: string,
): Promise<void> {
  const linked: Employee[] = [];
  for (let page = 1; ; page++) {
    const list = await call<EmployeePage>(
      api,
      "GET",
      `/orgs/${orgId}/employees?pageSize=100&page=${page}`,
      200,
    );
    linked.push(...list.items.filter((e) => e.membershipId === memberId));
    if (page * list.pageSize >= list.total) break;
  }
  for (const employee of linked) {
    if (!LINKED_NAMES.test(employee.name)) {
      throw new Error(
        `${employee.name} is linked to the member this spec reserves for its project.`,
      );
    }
    await updateEmployee(api, orgId, employee.id, {
      name: employee.name,
      phone: employee.phone ?? null,
      jobTitle: employee.jobTitle,
      propertyId: employee.propertyId ?? null,
      membershipId: null,
      commissionEligible: false,
      endedOn: employee.endedOn ?? null,
    });
  }
}

test.describe("Admin of the whole organization", () => {
  test.use({ storageState: HENDRA.storageState });

  test("adds an employee from the Karyawan menu and finds them in the list", async ({
    page,
  }, testInfo) => {
    const outsideRequests = trackOutsideRequests(page);
    const name = uniqueName(testInfo, "Pak Darto Sulistyo");
    await openOrganization(page, HENDRA, GRIYA);
    await openEmployeesFromMenu(page, testInfo);
    await expect(
      visibleText(page, "Gaji pokok, akun aplikasi dan komisi tagih karyawan."),
    ).toBeVisible();

    const add = page
      .getByRole("button", { name: "Tambah karyawan" })
      .filter({ visible: true });
    await expectTouchTarget(add);
    await add.click();
    const panel = page.getByRole("dialog", { name: "Tambah karyawan" });
    await expect(panel).toBeVisible();
    await expect(
      panel.getByText("Karyawan tidak harus punya akun aplikasi."),
    ).toBeVisible();

    // The early checks: a name and a base pay.
    await panel.getByRole("button", { name: "Simpan karyawan" }).click();
    await expect(panel.getByText("Isi nama karyawan.")).toBeVisible();
    await expect(panel.getByText("Isi gaji pokok.")).toBeVisible();

    await panel.getByRole("textbox", { name: "Nama lengkap" }).fill(name);
    await panel.getByRole("textbox", { name: "Peran" }).fill("Penagih");
    await panel.getByRole("combobox", { name: "Tempat" }).click();
    await page.getByRole("option", { name: KOS_MELATI, exact: true }).click();
    await panel
      .getByRole("textbox", { name: "Gaji pokok", exact: true })
      .fill("2500000");
    await expect(
      panel.getByRole("textbox", { name: "Gaji pokok", exact: true }),
    ).toHaveValue("2.500.000");
    const today = jakartaToday(new Date());
    await setDate(panel, "Mulai bekerja", today);
    // Without an account there is no commission.
    await expect(
      panel.getByRole("switch", { name: "Dapat komisi tagih" }),
    ).toBeDisabled();
    await attachFullPageScreenshot(page, testInfo, "employees-add-panel");

    const created = page.waitForResponse(
      (response) =>
        response.request().method() === "POST" &&
        /\/api\/orgs\/[0-9a-f-]{36}\/employees$/.test(response.url()),
    );
    await panel.getByRole("button", { name: "Simpan karyawan" }).click();
    expect((await created).status()).toBe(201);
    await expect(panel).toBeHidden();
    await expect(visibleText(page, `${name} ditambahkan.`)).toBeVisible();

    const row = await searchEmployee(page, name);
    await expect(row).toContainText(`Penagih · ${KOS_MELATI}`);
    await expect(row).toContainText("Tanpa akun");
    await expect(row).toContainText("Rp2.500.000");
    await expectTouchTarget(row.getByRole("link"));
    const width = await page.evaluate(
      () => document.documentElement.scrollWidth,
    );
    expect(width).toBeLessThanOrEqual(page.viewportSize()?.width ?? 0);
    await attachFullPageScreenshot(page, testInfo, "employees-list");
    expect(outsideRequests).toEqual([]);
  });

  test("links an app account with commission, and refuses the same account for a second employee", async ({
    page,
  }, testInfo) => {
    const api = await staffApi(HENDRA, testInfo);
    const member = LINKED_MEMBER[projectName(testInfo)];
    const first = uniqueName(testInfo, "Mas Yanto Wibowo");
    const second = uniqueName(testInfo, "Pak Slamet Riyadi");
    let orgId = "";
    try {
      orgId = await orgIdByName(api, GRIYA);
      const memberId = await memberIdByName(api, orgId, member);
      await freeMember(api, orgId, memberId);
      const propertyId = await propertyIdByName(api, orgId, KOS_MELATI);
      const today = jakartaToday(new Date());
      const employee = await createEmployee(api, orgId, {
        name: first,
        jobTitle: "Penagih",
        propertyId,
        basePay: 2_000_000,
        startedOn: today,
      });
      const other = await createEmployee(api, orgId, {
        name: second,
        jobTitle: "Penjaga",
        basePay: 1_800_000,
        startedOn: today,
      });

      const home = await openOrganization(page, HENDRA, GRIYA);
      await page.goto(`${home}/employees/${employee.id}`);
      await expect(
        page.getByRole("heading", { level: 1, name: first }),
      ).toBeVisible();
      await expect(
        visibleText(page, `Penagih · ${KOS_MELATI} · tanpa akun`),
      ).toBeVisible();

      await page.getByRole("button", { name: "Ubah data" }).click();
      const panel = page.getByRole("dialog", { name: "Ubah data karyawan" });
      await expect(panel).toBeVisible();
      // Adding only: the base pay changes on the page, the start date never.
      await expect(panel.getByText("Mulai bekerja")).toHaveCount(0);
      await panel.getByRole("textbox", { name: "Peran" }).fill("Penjaga");
      await panel
        .getByRole("combobox", { name: "Akun di aplikasi (opsional)" })
        .click();
      await page.getByPlaceholder("Cari nama anggota").fill(member);
      await page
        .getByRole("option", { name: new RegExp(`^${member}`) })
        .click();
      const commission = panel.getByRole("switch", {
        name: "Dapat komisi tagih",
      });
      await expect(commission).toBeEnabled();
      await commission.click();
      await expect(commission).toBeChecked();
      await panel.getByRole("button", { name: "Simpan perubahan" }).click();
      await expect(panel).toBeHidden();
      await expect(visibleText(page, `Data ${first} disimpan.`)).toBeVisible();
      await expect(
        visibleText(
          page,
          `Penjaga · ${KOS_MELATI} · akun ${member} · dapat komisi tagih`,
        ),
      ).toBeVisible();

      // A second employee cannot take the same account: the API's 409 under the field.
      await page.goto(`${home}/employees/${other.id}`);
      await expect(
        page.getByRole("heading", { level: 1, name: second }),
      ).toBeVisible();
      await page.getByRole("button", { name: "Ubah data" }).click();
      const again = page.getByRole("dialog", { name: "Ubah data karyawan" });
      await again
        .getByRole("combobox", { name: "Akun di aplikasi (opsional)" })
        .click();
      await page.getByPlaceholder("Cari nama anggota").fill(member);
      await page
        .getByRole("option", { name: new RegExp(`^${member}`) })
        .click();
      await again.getByRole("button", { name: "Simpan perubahan" }).click();
      await expect(again.getByText(MEMBERSHIP_TAKEN_MESSAGE)).toBeVisible();
      await expect(
        again.getByRole("combobox", { name: "Akun di aplikasi (opsional)" }),
      ).toHaveAttribute("aria-invalid", "true");
      await expect(again).toBeVisible();
      await attachFullPageScreenshot(page, testInfo, "employees-link-taken");
    } finally {
      // Leave the member free for the next run.
      if (orgId !== "") {
        const memberId = await memberIdByName(api, orgId, member);
        await freeMember(api, orgId, memberId);
      }
      await api.dispose();
    }
  });

  test("records a new base pay from a later date, and refuses a day before the start date", async ({
    page,
  }, testInfo) => {
    const api = await staffApi(HENDRA, testInfo);
    const name = uniqueName(testInfo, "Bu Sumarni Lestari");
    const today = jakartaToday(new Date());
    const startedOn = shiftDay(today, -30);
    const later = shiftDay(today, 20);
    const employee = await createEmployee(api, await orgIdByName(api, GRIYA), {
      name,
      jobTitle: "Perawatan",
      basePay: 2_500_000,
      startedOn,
    }).finally(() => api.dispose());

    const home = await openOrganization(page, HENDRA, GRIYA);
    await page.goto(`${home}/employees/${employee.id}`);
    await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    const card = page
      .getByRole("region", { name: "Gaji pokok", exact: true })
      .filter({ visible: true });
    await expect(card).toContainText("Rp2.500.000");
    await expect(card).toContainText(`sejak ${formatDate(startedOn)}`);

    await card.getByRole("button", { name: "Ubah gaji pokok" }).click();
    const panel = page.getByRole("dialog", { name: "Gaji pokok" });
    await expect(panel).toBeVisible();
    const history = panel.getByRole("list", { name: "Riwayat gaji pokok" });
    await expect(history.getByRole("listitem")).toHaveCount(1);

    const amount = panel.getByRole("textbox", {
      name: "Gaji pokok",
      exact: true,
    });
    await amount.fill("2750000");
    // The calendar offers no day before the start; the phone's own input can still take one, and
    // the API's refusal shows under the field.
    const dayBefore = shiftDay(startedOn, -1);
    if (await isCalendarField(dateControl(panel, "Berlaku mulai"))) {
      await expectDayRefused(panel, "Berlaku mulai", dayBefore);
    } else {
      await setDate(panel, "Berlaku mulai", dayBefore);
      await panel.getByRole("button", { name: "Simpan gaji pokok" }).click();
      await expect(panel.getByText(PAY_BEFORE_START_MESSAGE)).toBeVisible();
    }

    await setDate(panel, "Berlaku mulai", later);
    await panel.getByRole("button", { name: "Simpan gaji pokok" }).click();
    await expect(panel.getByText("Gaji pokok baru disimpan.")).toBeVisible();
    await expect(amount).toHaveValue("");

    const rows = history.getByRole("listitem");
    await expect(rows).toHaveCount(2);
    await expect(rows.nth(0)).toContainText("Rp2.750.000");
    await expect(rows.nth(0)).toContainText(
      `berlaku mulai ${formatDate(later)}`,
    );
    await expect(rows.nth(0)).toContainText("Akan berlaku");
    await expect(rows.nth(0)).toContainText(HENDRA.name);
    await expect(rows.nth(1)).toContainText("Rp2.500.000");
    await expect(rows.nth(1)).toContainText("Berlaku sekarang");
    await attachFullPageScreenshot(page, testInfo, "employees-pay-panel");

    await panel
      .locator("[data-slot=form-sheet-footer]")
      .getByRole("button", { name: "Tutup" })
      .click();
    await expect(panel).toBeHidden();
    // The pay in force today has not changed.
    await expect(card).toContainText("Rp2.500.000");
  });
});

test.describe("Admin limited to one property", () => {
  test.use({ storageState: SARI.storageState });

  test("has no Karyawan in the menu, and a typed address shows the access error", async ({
    page,
  }, testInfo) => {
    const home = await openOrganization(page, SARI, GRIYA);
    const sections = menuSections(await openMenu(page, testInfo));
    await expect(sections.filter({ hasText: "Penyewa" })).toHaveCount(1);
    await expect(sections.filter({ hasText: "Karyawan" })).toHaveCount(0);
    if (isPhone(testInfo)) {
      const sheet = await openAccountMenu(page, testInfo);
      await expect(sheet.getByRole("link", { name: "Karyawan" })).toHaveCount(
        0,
      );
      await page.keyboard.press("Escape");
      await expect(sheet).toBeHidden();
    }

    await page.goto(`${home}/employees`);
    await expect(
      page.getByRole("heading", { level: 1, name: "Karyawan" }),
    ).toBeVisible();
    await expect(visibleText(page, FORBIDDEN_MESSAGE)).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Coba lagi" }).filter({ visible: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Tambah karyawan" }),
    ).toHaveCount(0);
  });
});

test.describe("Supervisor", () => {
  test.use({ storageState: HENDRA.storageState });

  test("reads the employees but gets no control that changes them", async ({
    page,
  }, testInfo) => {
    await openOrganization(page, HENDRA, ANGGREK);
    await openEmployeesFromMenu(page, testInfo);
    const list = employeeList(page);
    const empty = visibleText(page, "Belum ada karyawan.");
    await expect(list.or(empty)).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Tambah karyawan" }),
    ).toHaveCount(0);
    await attachFullPageScreenshot(page, testInfo, "employees-supervisor");

    // seed-demo has no employee in Kost Putri Anggrek and no admin of it signs in for the specs,
    // so the page of one is checked only when another run left one there.
    if ((await list.count()) === 0) return;
    await list.getByRole("link").first().click();
    await expect(page).toHaveURL(/\/employees\/[0-9a-f-]{36}$/);
    await expect(
      page
        .getByRole("button", { name: "Lihat riwayat" })
        .filter({ visible: true }),
    ).toBeVisible();
    await expect(page.getByRole("button", { name: "Ubah data" })).toHaveCount(
      0,
    );
    await expect(
      page.getByRole("button", { name: "Ubah gaji pokok" }),
    ).toHaveCount(0);
  });
});
