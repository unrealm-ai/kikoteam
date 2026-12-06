import { computed, effectScope, inject, onScopeDispose, provide, ref, type InjectionKey, type Ref } from 'vue';
import type { TaskRecord } from '../api/tasks';
import { useSessionEvents } from './useSessionEvents';

type Flow = ReturnType<typeof useSessionEvents>;
type Lease = { flow: Flow; release: () => void };
const sessions: InjectionKey<(workspace: string, session: string) => Lease> = Symbol('sub-session activity');

// The receipt and the inspector have independent scroll positions and share one history and SSE cursor.
export function provideSubSessionActivity(tasks: Ref<TaskRecord[]>) {
  const entries = new Map<string, { flow: Flow; users: number; stop: () => void }>();
  provide(sessions, (workspace, session) => {
    const key = workspace + '/' + session;
    let entry = entries.get(key);
    if (!entry) {
      const scope = effectScope(true);
      const flow = scope.run(() => {
        const live = computed(() => {
          const task = tasks.value.find(item => !item.inline && item.session_id === session);
          return !task || task.lifecycle !== 'archived' && (task.execution.state !== 'idle' || task.execution.queued_input_count > 0);
        });
        return useSessionEvents(ref(workspace), ref(session), undefined, undefined, live);
      })!;
      entry = { flow, users: 0, stop: () => scope.stop() };
      entries.set(key, entry);
    }
    entry.users++;
    const current = entry;
    return { flow: current.flow, release: () => {
      if (--current.users === 0) { current.stop(); entries.delete(key); }
    } };
  });
}

export function useSubSessionActivity(workspace: string, session: string) {
  const acquire = inject(sessions)!;
  const { flow, release } = acquire(workspace, session);
  onScopeDispose(release);
  return flow;
}
