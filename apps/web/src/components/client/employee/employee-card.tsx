"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";

import { FORWARD_TYPES } from "@/components/client/page-motion/utils";
import type { EmployeeRowView } from "./type";

import { EmployeeAccountChip } from "./employee-account-chip";
import { EmployeeChip } from "./employee-chip";

type EmployeeCardProps = {
  href: string;
  row: EmployeeRowView;
};

// One employee on the phone: name, job and place, the account chip, and the base pay on the
// right. The whole card opens the employee.
export function EmployeeCard({ href, row }: EmployeeCardProps) {
  return (
    <li>
      <Link
        transitionTypes={FORWARD_TYPES}
        href={href}
        className="flex press-row items-center gap-3 rounded-[14px] border bg-card px-4 py-3.5 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
      >
        <div className="flex min-w-0 flex-1 flex-col items-start gap-1">
          <span className="text-[17px] font-semibold">{row.name}</span>
          <span className="text-sm text-muted-foreground">{row.detail}</span>
          <div className="flex flex-wrap gap-1.5">
            <EmployeeAccountChip hasAccount={row.hasAccount} />
            {row.ended !== null && (
              <EmployeeChip tone="neutral">{row.ended}</EmployeeChip>
            )}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-0.5">
          <span className="text-sm text-muted-foreground">Gaji pokok</span>
          <span className="text-[15px] font-semibold tabular-nums">
            {row.basePay}
          </span>
        </div>
        <ChevronRight
          aria-hidden="true"
          className="size-5 shrink-0 text-muted-foreground"
        />
      </Link>
    </li>
  );
}
