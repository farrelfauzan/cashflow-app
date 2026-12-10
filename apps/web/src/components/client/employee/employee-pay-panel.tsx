"use client";

import { useState } from "react";

import { FormSheet } from "@/components/client/form-sheet/form-sheet";
import { FormSheetContent } from "@/components/client/form-sheet/form-sheet-content";
import { Button } from "@/components/ui/button";
import {
  SheetClose,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { PAY_PANEL_TITLE, PAY_SAVED_NOTICE } from "./utils";

import { EmployeePayForm } from "./employee-pay-form";
import { EmployeePayHistory } from "./employee-pay-history";

type EmployeePayPanelProps = {
  orgId: string;
  employeeId: string;
  employeeName: string;
  // "Today" in Jakarta, read once when the page opened.
  today: string;
  // The employee's first and last day, for the dates "Berlaku mulai" offers.
  startedOn: string;
  endedOn: string | undefined;
  // employee:manage: the "Gaji pokok baru" form under the history.
  canManage: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

// "Gaji pokok": the base pay history and, for a member who may change it, a new base pay from a
// date. From the right on iPad and desktop, a sheet from the bottom on the phone. It stays open
// after a save, which it announces.
export function EmployeePayPanel({
  orgId,
  employeeId,
  employeeName,
  today,
  startedOn,
  endedOn,
  canManage,
  open,
  onOpenChange,
}: EmployeePayPanelProps) {
  const [notice, setNotice] = useState("");
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) setNotice("");
  }

  return (
    <FormSheet open={open} onOpenChange={onOpenChange}>
      <FormSheetContent>
        <SheetHeader className="gap-1 border-b px-6 pt-6 pr-16 pb-4">
          <SheetTitle className="text-2xl font-bold">
            {PAY_PANEL_TITLE}
          </SheetTitle>
          <SheetDescription className="text-base text-muted-foreground">
            {employeeName}
          </SheetDescription>
        </SheetHeader>
        <div
          data-slot="form-sheet-body"
          className="flex min-h-0 flex-1 flex-col gap-[22px] overflow-y-auto px-6 py-5"
        >
          <p
            role="status"
            aria-live="polite"
            className="text-[15px] font-semibold text-primary empty:hidden md:text-base"
          >
            {notice}
          </p>
          <EmployeePayHistory
            orgId={orgId}
            employeeId={employeeId}
            today={today}
          />
          {canManage && (
            <EmployeePayForm
              orgId={orgId}
              employeeId={employeeId}
              today={today}
              startedOn={startedOn}
              endedOn={endedOn}
              onSaved={() => setNotice(PAY_SAVED_NOTICE)}
            />
          )}
        </div>
        <div data-slot="form-sheet-footer" className="flex border-t px-6 py-4">
          <SheetClose asChild>
            <Button
              type="button"
              variant="outline"
              className="h-13 flex-1 rounded-xl border-[1.5px] bg-card text-[17px] font-semibold"
            >
              Tutup
            </Button>
          </SheetClose>
        </div>
      </FormSheetContent>
    </FormSheet>
  );
}
