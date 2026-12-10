"use client";

import { TABLE_COLUMN_GAP } from "@/components/client/list/utils";
import { orgPath } from "@/lib/org-path";
import { cn } from "@/lib/utils";
import type { EmployeeRowView } from "./type";
import { EMPLOYEE_TABLE_COLUMNS, LIST_LABEL } from "./utils";

import { EmployeeCard } from "./employee-card";
import { EmployeeTableRow } from "./employee-table-row";

type EmployeeListProps = {
  orgId: string;
  rows: readonly EmployeeRowView[];
};

// The employees, in the API's order: a table on iPad and desktop, cards on the phone. Only one of
// the two is displayed.
export function EmployeeList({ orgId, rows }: EmployeeListProps) {
  return (
    <>
      <section className="hidden overflow-hidden rounded-2xl border bg-card lg:block">
        <div
          aria-hidden="true"
          className={cn(
            "grid min-h-11 items-center border-b bg-muted/40 px-5 text-base font-semibold text-muted-foreground",
            EMPLOYEE_TABLE_COLUMNS,
            TABLE_COLUMN_GAP,
          )}
        >
          <span>Karyawan</span>
          <span>Akun aplikasi</span>
          <span>Komisi tagih</span>
          <span className="text-right">Gaji pokok</span>
          <span />
        </div>
        <ul aria-label={LIST_LABEL}>
          {rows.map((row) => (
            <EmployeeTableRow
              key={row.id}
              href={orgPath(orgId, `employees/${row.id}`)}
              row={row}
            />
          ))}
        </ul>
      </section>

      <ul aria-label={LIST_LABEL} className="flex flex-col gap-2.5 lg:hidden">
        {rows.map((row) => (
          <EmployeeCard
            key={row.id}
            href={orgPath(orgId, `employees/${row.id}`)}
            row={row}
          />
        ))}
      </ul>
    </>
  );
}
