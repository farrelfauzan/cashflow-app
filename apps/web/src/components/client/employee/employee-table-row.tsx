"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";

import { TABLE_COLUMN_GAP } from "@/components/client/list/utils";
import { FORWARD_TYPES } from "@/components/client/page-motion/utils";
import { cn } from "@/lib/utils";
import type { EmployeeRowView } from "./type";
import { EMPLOYEE_TABLE_COLUMNS } from "./utils";

import { EmployeeAccountChip } from "./employee-account-chip";
import { EmployeeChip } from "./employee-chip";

type EmployeeTableRowProps = {
  href: string;
  row: EmployeeRowView;
};

// One employee on iPad and desktop: name with job and place, account, commission and base pay.
// The whole row opens the employee.
export function EmployeeTableRow({ href, row }: EmployeeTableRowProps) {
  return (
    <li className="border-t first:border-t-0">
      <Link
        transitionTypes={FORWARD_TYPES}
        href={href}
        className={cn(
          "grid min-h-[68px] items-center px-5 py-2 hover:bg-accent/50 focus-visible:bg-accent/50 focus-visible:outline-none",
          EMPLOYEE_TABLE_COLUMNS,
          TABLE_COLUMN_GAP,
        )}
      >
        <div className="flex min-w-0 flex-col items-start gap-0.5">
          <span className="max-w-full truncate text-[17px] font-semibold">
            {row.name}
          </span>
          <span className="text-base text-muted-foreground">{row.detail}</span>
          {row.ended !== null && (
            <EmployeeChip tone="neutral">{row.ended}</EmployeeChip>
          )}
        </div>
        <div className="flex items-start">
          <EmployeeAccountChip hasAccount={row.hasAccount} />
        </div>
        <span className="text-base">{row.commission}</span>
        <span className="text-right text-base font-semibold tabular-nums">
          {row.basePay}
        </span>
        <ChevronRight
          aria-hidden="true"
          className="size-5 text-muted-foreground"
        />
      </Link>
    </li>
  );
}
