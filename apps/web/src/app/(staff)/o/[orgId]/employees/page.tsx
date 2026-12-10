import { Suspense } from "react";

import { EmployeesScreen } from "@/components/server/employee/employees-screen";
import { ListScreenSkeleton } from "@/components/server/shell/list-screen-skeleton";

// The screen reads the route's params, so it streams in behind its own boundary: a navigation
// inside the organization (where the shell is already on screen) shows the placeholder at once.
export default function EmployeesPage({
  params,
}: PageProps<"/o/[orgId]/employees">) {
  return (
    <Suspense fallback={<ListScreenSkeleton />}>
      <EmployeesScreen params={params} />
    </Suspense>
  );
}
