import { Suspense } from "react";

import { EmployeeDetailScreen } from "@/components/server/employee/employee-detail-screen";
import { DetailScreenSkeleton } from "@/components/server/shell/detail-screen-skeleton";

// The screen reads the route's params, so it streams in behind its own boundary: a navigation
// inside the organization (where the shell is already on screen) shows the placeholder at once.
export default function EmployeeDetailPage({
  params,
}: PageProps<"/o/[orgId]/employees/[employeeId]">) {
  return (
    <Suspense fallback={<DetailScreenSkeleton />}>
      <EmployeeDetailScreen params={params} />
    </Suspense>
  );
}
