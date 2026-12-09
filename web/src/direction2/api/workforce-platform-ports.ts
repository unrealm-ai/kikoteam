import { t } from '../i18n';
import {workforceGroupPoliciesApi} from './workforce-group-policies';
import type {WorkforcePorts} from './workforce-ports';
import {createWorkforcePlatformActions} from './workforce-platform-actions';
import {createWorkforceUsageActions} from './workforce-usage';

/** Never use a prototype fallback for an unsupported real operation. Incomplete
 * sections fail explicitly until their business contract is mapped. */
function strictGroup<T extends object>(implemented:Partial<T>,label:()=>string):T {
 return new Proxy(implemented,{get(target,key){
  if(key in target)return Reflect.get(target,key);
  if(typeof key!=='string')return undefined;
  return ()=>{throw new Error(t('api.workforce.ports.notConnected', { label: label(), key }));};
 }}) as T;
}
export function createWorkforcePlatformPorts():WorkforcePorts {
 const actions={...createWorkforcePlatformActions(),...createWorkforceUsageActions()};
 return {
  groupPoliciesApi:workforceGroupPoliciesApi,
  workforceApi:strictGroup<WorkforcePorts['workforceApi']>(actions,()=>t('api.workforce.ports.groupEmployeeConfig')),
  resourcesApi:strictGroup<WorkforcePorts['resourcesApi']>({},()=>t('api.workforce.ports.groupEmployeeResources')),
  tasksApi:strictGroup<WorkforcePorts['tasksApi']>({},()=>t('api.workforce.ports.groupEmployeeTasks'))
 };
}
