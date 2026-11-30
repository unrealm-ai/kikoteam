import { platformRequest, post } from './platform';
import type { Page } from './manager';

export interface EmployeeDebugTask {
  task_id: string;
  session_id: string;
  submitted_by: string;
  submitter_name: string;
  package_ids: string[];
  status: string;
  created_at: string;
}

const path = (workspace: string, employee: string) => `/workspaces/${encodeURIComponent(workspace)}/agents/${encodeURIComponent(employee)}/debug-tasks`;

export const employeeDebugApi = {
  list(workspace: string, employee: string, cursor: string, signal: AbortSignal) {
    const params = new URLSearchParams({limit: '20'});
    if (cursor) params.set('cursor', cursor);
    return platformRequest<Page<EmployeeDebugTask>>(`${path(workspace, employee)}?${params}`, {signal});
  },
  create(workspace: string, employee: string, instruction: string, packageIDs: string[]) {
    return platformRequest<EmployeeDebugTask>(path(workspace, employee), post({instruction, package_ids: packageIDs}));
  },
};
