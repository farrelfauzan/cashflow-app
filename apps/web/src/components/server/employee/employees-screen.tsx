import { EmployeesView } from "@/components/client/employee/employees-view";

type EmployeesScreenProps = {
  params: Promise<{ orgId: string }>;
};

// "Karyawan": the organization's employees. The list loads in the client view, one page at a
// time, with the page, search, status and sort in the URL. The shell around it has already sent
// anyone who is not a member of this organization back to the picker.
export async function EmployeesScreen({ params }: EmployeesScreenProps) {
  const { orgId } = await params;

  return <EmployeesView orgId={orgId} />;
}
