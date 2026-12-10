"use client";

import { useId } from "react";

import { Button } from "@/components/ui/button";
import { useListEmployeePay } from "@/lib/api/generated/payroll/payroll";
import {
  LOADING_TEXT,
  NO_PAY_HISTORY_TEXT,
  PAY_HISTORY_ERROR_TEXT,
  PAY_HISTORY_TITLE,
  payHistoryRows,
} from "./utils";

import { EmployeePayHistoryRow } from "./employee-pay-history-row";

type EmployeePayHistoryProps = {
  orgId: string;
  employeeId: string;
  // "Today" in Jakarta, read once when the page opened.
  today: string;
};

// "Riwayat gaji pokok": every base pay recorded for the employee, newest first, as the API orders
// them.
export function EmployeePayHistory({
  orgId,
  employeeId,
  today,
}: EmployeePayHistoryProps) {
  const id = useId();
  const history = useListEmployeePay(orgId, employeeId);

  return (
    <section aria-labelledby={`${id}-title`} className="flex flex-col gap-2">
      <h3
        id={`${id}-title`}
        className="text-[15px] leading-normal font-semibold md:text-base"
      >
        {PAY_HISTORY_TITLE}
      </h3>
      {history.isError ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-[15px] text-foreground md:text-base">
            {PAY_HISTORY_ERROR_TEXT}
          </p>
          <Button
            type="button"
            variant="outline"
            onClick={() => void history.refetch()}
            className="h-11 rounded-xl border-[1.5px] bg-card px-4 text-[15px] font-semibold md:text-base"
          >
            Coba lagi
          </Button>
        </div>
      ) : history.data === undefined ? (
        <p className="text-[15px] text-muted-foreground md:text-base">
          {LOADING_TEXT}
        </p>
      ) : history.data.length === 0 ? (
        <p className="text-[15px] text-muted-foreground md:text-base">
          {NO_PAY_HISTORY_TEXT}
        </p>
      ) : (
        <ul
          aria-label={PAY_HISTORY_TITLE}
          className="flex flex-col rounded-xl border-[1.5px] bg-card px-3.5"
        >
          {payHistoryRows(history.data, today).map((row) => (
            <EmployeePayHistoryRow key={row.id} row={row} />
          ))}
        </ul>
      )}
    </section>
  );
}
