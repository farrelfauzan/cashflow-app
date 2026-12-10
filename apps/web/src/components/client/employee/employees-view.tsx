"use client";

import { useAbility } from "@casl/react";
import { keepPreviousData } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import { ListPagination } from "@/components/client/list/list-pagination";
import { useLastPageRedirect } from "@/components/client/list/use-last-page-redirect";
import { useListUrl } from "@/components/client/list/use-list-url";
import {
  PAGE_SIZE_PARAM,
  readPage,
  readPageSize,
  readSearch,
  readSort,
} from "@/components/client/list/utils";
import { toFormError } from "@/lib/api/form-error";
import { useListEmployees } from "@/lib/api/generated/payroll/payroll";
import type { AppAbility } from "@/lib/capabilities";
import type { EmployeePanelState } from "./type";
import {
  employeePermissions,
  employeeRow,
  LOADING_TEXT,
  readEmployeeFilters,
  readStatusChoice,
  SHOW_ALL,
  SORT_OPTIONS,
} from "./utils";

import { EmployeeFilters } from "./employee-filters";
import { EmployeeList } from "./employee-list";
import { EmployeeLoadError } from "./employee-load-error";
import { EmployeePanel } from "./employee-panel";
import { EmployeesEmpty } from "./employees-empty";
import { EmployeesHeader } from "./employees-header";
import { EmployeesNoResults } from "./employees-no-results";

type EmployeesViewProps = {
  orgId: string;
};

// "Karyawan": one page of the organization's employees. The page, size, search, status and sort
// live in the URL and the API applies them. "Tambah karyawan" shows from the member's
// capabilities (getOrgMe). A member limited to a property gets the API's 403 message.
export function EmployeesView({ orgId }: EmployeesViewProps) {
  const ability = useAbility<AppAbility>();
  const permissions = employeePermissions(ability);

  const url = useListUrl();
  const page = readPage(url.searchParams);
  const pageSize = readPageSize(url.searchParams);
  const search = readSearch(url.searchParams);
  const statusChoice = readStatusChoice(url.searchParams);
  const filters = readEmployeeFilters(url.searchParams);
  const sort = readSort(url.searchParams, SORT_OPTIONS);
  const employees = useListEmployees(
    orgId,
    { page, pageSize, sort, ...filters },
    { query: { placeholderData: keepPreviousData } },
  );
  useLastPageRedirect(url, page, pageSize, employees.data);

  // Whether the organization has any employee at all, asked only when the list came back empty:
  // the default shows those still working, so an empty answer may still hide former employees.
  const listEmpty = employees.data?.total === 0;
  const anyEmployee = useListEmployees(
    orgId,
    { pageSize: 1 },
    { query: { enabled: listEmpty } },
  );

  const items = employees.data?.items;
  const rows = useMemo(
    () => (items === undefined ? [] : items.map(employeeRow)),
    [items],
  );

  const empty = listEmpty && anyEmployee.data?.total === 0;
  const [panel, setPanel] = useState<EmployeePanelState>({ kind: "closed" });
  // A short confirmation after a panel closes, announced to screen readers.
  const [notice, setNotice] = useState("");
  const addEmployee = () => {
    setNotice("");
    setPanel({ kind: "add" });
  };

  return (
    <div className="flex flex-col gap-4 md:gap-[22px]">
      <EmployeesHeader
        canAdd={permissions.canManage && !empty}
        onAdd={addEmployee}
      />

      <p
        role="status"
        aria-live="polite"
        className="text-[15px] font-semibold text-primary empty:hidden md:text-base"
      >
        {notice}
      </p>

      {employees.isError ? (
        <EmployeeLoadError
          message={toFormError(employees.error, []).message}
          onRetry={() => void employees.refetch()}
        />
      ) : employees.data === undefined ||
        (listEmpty &&
          anyEmployee.data === undefined &&
          !anyEmployee.isError) ? (
        <p className="text-base text-muted-foreground">{LOADING_TEXT}</p>
      ) : empty ? (
        <EmployeesEmpty canAdd={permissions.canManage} onAdd={addEmployee} />
      ) : (
        <>
          <EmployeeFilters
            search={search}
            status={statusChoice}
            sort={sort}
            onChange={url.change}
          />
          <div
            aria-busy={employees.isPlaceholderData}
            className="flex flex-col gap-4 aria-busy:opacity-60"
          >
            {employees.data.total === 0 ? (
              <EmployeesNoResults onReset={() => url.change(SHOW_ALL)} />
            ) : (
              <>
                <EmployeeList orgId={orgId} rows={rows} />
                <ListPagination
                  page={page}
                  pageSize={pageSize}
                  total={employees.data.total}
                  hrefFor={url.hrefFor}
                  onPageSizeChange={(size) =>
                    url.change({ [PAGE_SIZE_PARAM]: size })
                  }
                />
              </>
            )}
          </div>
        </>
      )}

      <EmployeePanel
        orgId={orgId}
        permissions={permissions}
        panel={panel}
        onPanelChange={setPanel}
        onNotice={setNotice}
      />
    </div>
  );
}
