import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue';
import { D2ApiError } from '../api/client';
import { eventTypes, managerApi, mergeEvents, projectEvents, type ManagerSession, type SessionEvent } from '../api/manager';
import { t, type MessageKey } from '../i18n';

type LocalizedText = { key: MessageKey } | { raw: string } | null;

class LocalizedStreamError extends Error {
  readonly key: MessageKey;
  constructor(key: MessageKey) {
    super(t(key));
    this.key = key;
  }
}

export function useSessionEvents(workspace: Ref<string>, sessionID: Ref<string>, changed?: (event: SessionEvent) => void, turnID?: Ref<string | undefined>, live?: Ref<boolean>) {
  const events = shallowRef<SessionEvent[]>([]);
  const session = shallowRef<ManagerSession | null>(null);
  const loading = ref(false), loadingOlder = ref(false);
  const errorState = ref<LocalizedText>(null);
  const connectionState = ref<LocalizedText>(null);
  const error = computed(() => !errorState.value ? '' : 'key' in errorState.value ? t(errorState.value.key) : errorState.value.raw);
  const connection = computed(() => !connectionState.value ? '' : 'key' in connectionState.value ? t(connectionState.value.key) : connectionState.value.raw);
  const olderCursor = ref<string | null>(null);
  let reconnectAttempts = 0;
  let refreshAgain = false;
  let generation = 0, controller: AbortController | null = null, source: EventSource | null = null;
  let retry: ReturnType<typeof setTimeout> | null = null, refreshPending = false;
  function setError(e: unknown, fallback: MessageKey) {
    errorState.value = e instanceof LocalizedStreamError
      ? { key: e.key }
      : e instanceof Error
        ? { raw: e.message }
        : { key: fallback };
  }
  function close() { generation++; controller?.abort(); source?.close(); source = null; if (retry) clearTimeout(retry); retry = null; refreshPending = false; refreshAgain = false; }
  async function refresh() {
    const g = generation;
    if (!sessionID.value || !controller) return;
    if (refreshPending) { refreshAgain = true; return; }
    refreshPending = true;
    try { const value = await managerApi.session(workspace.value, sessionID.value, controller.signal); if (g === generation) session.value = value; }
    catch (e) { if (g === generation) setError(e, 'chat.stream.error.refreshFailed'); }
    finally { if (g === generation) { refreshPending = false; if (refreshAgain) { refreshAgain = false; void refresh(); } } }
  }
  function open(cursor: string, g: number, w: string, id: string) {
    if (g !== generation) return;
    source?.close();
    const stream = new EventSource(managerApi.streamURL(w, id, cursor, turnID?.value || ''), { withCredentials: true }); source = stream;
    let last = cursor, reconnecting = false;
    stream.onopen = () => { if (g === generation) { connectionState.value = { key: 'common.state.connected' }; errorState.value = null; reconnectAttempts = 0; } };
    async function reconnect(message: LocalizedText = { key: 'chat.stream.reconnecting' }) {
      if (g !== generation || reconnecting) return;
      reconnecting = true; stream.close(); connectionState.value = message;
      if (++reconnectAttempts > 3) { connectionState.value = { key: 'chat.stream.stopped' }; errorState.value = { key: 'chat.stream.error.reconnectExhausted' }; return; }
      try {
        const current = await managerApi.session(w, id, controller!.signal);
        if (g !== generation) return;
        session.value = current;
        retry = setTimeout(() => open(last, g, w, id), 2000);
      } catch (e) {
        if (g !== generation) return;
        setError(e, 'chat.stream.error.cannotRecover');
        if (e instanceof D2ApiError && [400, 401, 403, 404].includes(e.status)) { connectionState.value = { key: 'chat.stream.stopped' }; events.value = []; session.value = null; return; }
        retry = setTimeout(() => { reconnecting = false; void reconnect(); }, 3000);
      }
    }
    stream.onerror = () => { void reconnect(); };
    for (const type of eventTypes) stream.addEventListener(type, raw => {
      if (g !== generation) return;
      try {
        const event = raw as MessageEvent<string>; const value = JSON.parse(event.data) as SessionEvent;
        events.value = mergeEvents(events.value, [value], id);
        if (!event.lastEventId) throw new LocalizedStreamError('chat.stream.error.missingEventCursor');
        last = event.lastEventId;
        // The progress event is already a full snapshot. A counter update
        // does not invalidate the session or task detail resources.
        if (value.type === 'task.progress_updated') return;
        if (value.type === 'task.card_updated') { changed?.(value); return; }
        if (value.type.endsWith('.updated') || value.type === 'session.requires_action') void refresh();
        changed?.(value);
      } catch (e) { stream.close(); setError(e, 'chat.stream.error.invalidEventFormat'); connectionState.value = { key: 'chat.stream.stopped' }; }
    });
    stream.addEventListener('stream.error', raw => {
      if (g !== generation) return;
      let message: LocalizedText = { key: 'chat.stream.error.interrupted' }, code = '';
      try {
        const value = JSON.parse((raw as MessageEvent<string>).data);
        if (value.message) message = { raw: value.message };
        code = value.code || '';
      } catch { /* keep safe fallback */ }
      if (['invalid_cursor', 'invalid_argument'].includes(code)) { stream.close(); connectionState.value = { key: 'chat.stream.stopped' }; errorState.value = message; return; }
      void reconnect(message);
    });
  }
  async function load(keepHistory = false) {
    close(); reconnectAttempts = 0;
    if (!keepHistory) { events.value = []; session.value = null; olderCursor.value = null; }
    errorState.value = null; connectionState.value = null; loadingOlder.value = false;
    const g = generation, w = workspace.value, id = sessionID.value;
    if (!w || !id) { loading.value = false; return; }
    controller = new AbortController(); loading.value = true;
    try {
      const page = await managerApi.history(w, id, '', controller.signal, turnID?.value || '');
      if (g !== generation) return;
      const resource = await managerApi.session(w, id, controller.signal);
      if (g !== generation) return;
      session.value = resource;
      // The first page after an idle interval may be disjoint from the old history.
      const previousLast = events.value.at(-1)?.seq;
      const overlaps = keepHistory && page.items.some(item => item.seq === previousLast);
      events.value = mergeEvents(overlaps ? events.value : [], page.items, id);
      if (!overlaps) olderCursor.value = page.next_cursor;
      if (live?.value === false) return;
      if (!page.resume_cursor) throw new LocalizedStreamError('chat.stream.error.missingHistoryCursor');
      open(page.resume_cursor, g, w, id);
    } catch (e) {
      if (g === generation) {
        if (e instanceof D2ApiError && [401, 403, 404].includes(e.status)) { events.value = []; session.value = null; olderCursor.value = null; }
        setError(e, 'chat.stream.error.loadFailed');
      }
    }
    finally { if (g === generation) loading.value = false; }
  }
  async function older() {
    const cursor = olderCursor.value, g = generation;
    if (!cursor || loadingOlder.value || !controller) return;
    loadingOlder.value = true;
    try {
      const page = await managerApi.history(workspace.value, sessionID.value, cursor, controller.signal, turnID?.value || '');
      if (g !== generation) return;
      if (page.next_cursor === cursor) throw new LocalizedStreamError('chat.stream.error.duplicatePageCursor');
      events.value = mergeEvents(events.value, page.items, sessionID.value); olderCursor.value = page.next_cursor;
    } catch (e) { if (g === generation) setError(e, 'chat.stream.error.loadOlderFailed'); }
    finally { if (g === generation) loadingOlder.value = false; }
  }
  watch(turnID ? [workspace, sessionID, turnID] : [workspace, sessionID], () => { void load(); }, { immediate: true });
  if (live) watch(live, () => { void load(true); });
  onScopeDispose(close);
  return { events, rows: computed(() => projectEvents(events.value)), session, loading, loadingOlder, error, connection, olderCursor, older, reload: () => load(), refresh };
}
