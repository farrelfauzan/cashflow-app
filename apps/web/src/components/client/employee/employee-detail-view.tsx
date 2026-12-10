"use client";

import { useAbility } from "@casl/react";
import { useState } from "react";

import { toFormError } from "@/lib/api/form-error";
import {
  useGetEmployee,
  useListEmployeePay,
} from "@/lib/api/generated/payroll/payroll";
import type { AppAbility } from "@/lib/capabilities";
import { jakartaToday } from "@/lib/format/date";
import type { EmployeePanelState } from "./type";
import {
  basePayText,
  employeePermissions,
  employeeSummary,
  isNotFound,
  LOADING_TEXT,
  paySinceText,
} from "./utils";

import { EmployeeDetailHeader } from "./employee-detail-header";
import { EmployeeLoadError } from "./employee-load-error";
import { EmployeeNotFound } from "./employee-not-found";
import { EmployeePanel } from "./employee-panel";
import { EmployeePayCard } from "./employee-pay-card";
import { EmployeePayPanel } from "./employee-pay-panel";

type EmployeeDetailViewProps = {
  orgId: string;
  employeeId: string;
};

// One employee: who they are, "Ubah data" (employee:manage), and the "Gaji pokok" card with its
// history panel. The other two slots of the card grid are for "Sisa kasbon" and "Perkiraan
// gaji" (W21b). The API answers 404 for an employee that does not exist and 403 for a member
// limited to a property, whose message shows as it is.
export function EmployeeDetailView({
  orgId,
  employeeId,
}: EmployeeDetailViewProps) {
  const employee = useGetEmployee(orgId, employeeId);
  const history = useListEmployeePay(orgId, employeeId);
  const ability = useAbility<AppAbility>();
  const permissions = employeePermissions(ability);
  const [today] = useState(() => jakartaToday(new Date()));
  const [panel, setPanel] = useState<EmployeePanelState>({ kind: "closed" });
  const [payOpen, setPayOpen] = useState(false);
  // A short confirmation after the panel closes, announced to screen readers.
  const [notice, setNotice] = useState("");

  if (employee.isError) {
    if (isNotFound(employee.error)) return <EmployeeNotFound orgId={orgId} />;
    return (
      <EmployeeLoadError
        message={toFormError(employee.error, []).message}
        onRetry={() => void employee.refetch()}
      />
    );
  }
  if (employee.data === undefined) {
    return <p className="text-base text-muted-foreground">{LOADING_TEXT}</p>;
  }

  const data = employee.data;
  return (
    <div className="flex flex-col gap-3.5 md:gap-[22px]">
      <EmployeeDetailHeader
        orgId={orgId}
        name={data.name}
        summary={employeeSummary(data)}
        canEdit={permissions.canManage}
        onEdit={() => {
          setNotice("");
          setPanel({ kind: "edit", employee: data });
        }}
      />
      <p
        role="status"
        aria-live="polite"
        className="text-[15px] font-semibold text-primary empty:hidden md:text-base"
      >
        {notice}
      </p>
      <div className="grid gap-3.5 lg:grid-cols-3 lg:gap-4">
        <EmployeePayCard
          amount={basePayText(data)}
          since={
            history.data === undefined
              ? null
              : paySinceText(history.data, today)
          }
          canManage={permissions.canManage}
          onOpen={() => {
            setNotice("");
            setPayOpen(true);
          }}
        />
      </div>
      <EmployeePanel
        orgId={orgId}
        permissions={permissions}
        panel={panel}
        onPanelChange={setPanel}
        onNotice={setNotice}
      />
      <EmployeePayPanel
        orgId={orgId}
        employeeId={employeeId}
        employeeName={data.name}
        today={today}
        startedOn={data.startedOn}
        endedOn={data.endedOn}
        canManage={permissions.canManage}
        open={payOpen}
        onOpenChange={setPayOpen}
      />
    </div>
  );
}
