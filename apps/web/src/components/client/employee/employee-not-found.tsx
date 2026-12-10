"use client";

import { BackLink } from "@/components/client/page-motion/back-link";
import { Button } from "@/components/ui/button";
import { orgPath } from "@/lib/org-path";

type EmployeeNotFoundProps = {
  orgId: string;
};

// The employee in the address does not exist in this organization (the API answers 404,
// employee_not_found).
export function EmployeeNotFound({ orgId }: EmployeeNotFoundProps) {
  return (
    <div className="flex flex-col items-start gap-4">
      <div className="flex flex-col gap-1.5">
        <h1 className="text-[26px] font-bold tracking-[-0.01em] md:text-[34px]">
          Karyawan tidak ditemukan
        </h1>
        <p className="text-[15px] leading-normal text-muted-foreground md:text-[17px]">
          Karyawan ini tidak ada di usaha ini.
        </p>
      </div>
      <Button
        asChild
        variant="outline"
        className="h-12 rounded-xl border-[1.5px] bg-card px-5 text-base font-semibold"
      >
        <BackLink href={orgPath(orgId, "employees")}>
          Kembali ke daftar karyawan
        </BackLink>
      </Button>
    </div>
  );
}
