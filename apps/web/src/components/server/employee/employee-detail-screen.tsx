import { EmployeeDetailView } from "@/components/client/employee/employee-detail-view";

type EmployeeDetailScreenProps = {
  params: Promise<{ orgId: string; employeeId: string }>;
};

// One employee and their base pay. The employee loads in the client view, which says so when the
// API does not find them.
export async function EmployeeDetailScreen({
  params,
}: EmployeeDetailScreenProps) {
  const { orgId, employeeId } = await params;

  return <EmployeeDetailView orgId={orgId} employeeId={employeeId} />;
}
