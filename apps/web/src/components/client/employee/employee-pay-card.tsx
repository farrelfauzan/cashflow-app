"use client";

import { useId } from "react";

import { Button } from "@/components/ui/button";
import { EDIT_PAY_TEXT, PAY_PANEL_TITLE, VIEW_PAY_TEXT } from "./utils";

type EmployeePayCardProps = {
  // "Rp2.500.000", or "—" before the first base pay applies.
  amount: string;
  // "sejak 1 Des 2026" or "mulai 1 Jan 2027"; null while the history loads or has no row.
  since: string | null;
  // employee:manage: "Ubah gaji pokok"; otherwise "Lihat riwayat".
  canManage: boolean;
  onOpen: () => void;
};

// "Gaji pokok": the base pay in force today, since when, and the way to its history.
export function EmployeePayCard({
  amount,
  since,
  canManage,
  onOpen,
}: EmployeePayCardProps) {
  const id = useId();
  return (
    <section
      aria-labelledby={`${id}-title`}
      className="flex flex-col gap-1.5 rounded-2xl border bg-card px-5 py-4"
    >
      <h2
        id={`${id}-title`}
        className="text-[15px] font-semibold text-muted-foreground md:text-base"
      >
        {PAY_PANEL_TITLE}
      </h2>
      <p className="text-2xl font-bold tabular-nums">{amount}</p>
      {since !== null && (
        <p className="text-sm text-muted-foreground md:text-base">{since}</p>
      )}
      <Button
        type="button"
        variant="link"
        onClick={onOpen}
        className="h-11 self-start px-0 text-base font-semibold"
      >
        {canManage ? EDIT_PAY_TEXT : VIEW_PAY_TEXT}
      </Button>
    </section>
  );
}
