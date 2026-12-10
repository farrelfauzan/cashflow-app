"use client";

import { ChevronLeft } from "lucide-react";

import { BackLink } from "@/components/client/page-motion/back-link";
import { Button } from "@/components/ui/button";
import { orgPath } from "@/lib/org-path";
import { EMPLOYEES_TITLE } from "./utils";

type EmployeeDetailHeaderProps = {
  orgId: string;
  name: string;
  // "Penagih · Kos Melati · akun Mas Dimas Saputra · …".
  summary: string;
  // employee:manage for the whole organization: "Ubah data".
  canEdit: boolean;
  onEdit: () => void;
};

// The back link, the employee's name and the line about them, and "Ubah data" (an outline
// button) to the right on iPad and full width under it on the phone.
export function EmployeeDetailHeader({
  orgId,
  name,
  summary,
  canEdit,
  onEdit,
}: EmployeeDetailHeaderProps) {
  return (
    <header className="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between lg:gap-5">
      <div className="flex min-w-0 flex-col gap-1.5">
        <BackLink
          href={orgPath(orgId, "employees")}
          className="-ml-1 inline-flex min-h-11 items-center gap-1 self-start rounded-md pr-2 pl-1 text-[15px] font-semibold text-primary transition-colors hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none md:text-base"
        >
          <ChevronLeft
            aria-hidden="true"
            className="size-[18px]"
            strokeWidth={2.2}
          />
          {EMPLOYEES_TITLE}
        </BackLink>
        <h1 className="text-[26px] font-bold tracking-[-0.01em] md:text-[34px]">
          {name}
        </h1>
        <p className="text-[15px] leading-normal text-muted-foreground md:text-[17px]">
          {summary}
        </p>
      </div>
      {canEdit && (
        <Button
          type="button"
          variant="outline"
          onClick={onEdit}
          className="h-12 w-full shrink-0 rounded-xl border-[1.5px] bg-card text-base font-semibold lg:w-auto lg:px-[18px] lg:text-[17px]"
        >
          Ubah data
        </Button>
      )}
    </header>
  );
}
