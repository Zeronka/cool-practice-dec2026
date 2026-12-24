import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { request } from './api'

export type Message = { id: number; chat_id: number; user_id: number; sent_at: string; edited_at: string | null; text: string }

type Options = {
  chatId?: number
  token?: string
  userId?: number
  isAdmin: boolean
  onError: (error: unknown, background?: boolean) => void
  onPrepend: () => void
}
type Pending = { original: Message } & ({ kind: 'writing' } | { kind: 'update'; message: Message; deadline: number } | { kind: 'delete'; deadline: number })
type ChatWrites = { pending: Map<number, Pending>; revision: number }
type SessionWrites = { controller: AbortController; chats: Map<number, ChatWrites> }
type State = {
  messages: Message[]
  loading: boolean
  loadFailed: boolean
  hasOlder: boolean
  olderLoading: boolean
  pendingIds: ReadonlySet<number>
}
type Visit = Omit<State, 'pendingIds'> & {
  chatId: number
  token: string
  controller: AbortController
  changes: ChatWrites
  session: SessionWrites
  polling: boolean
  initialized: boolean
}

const limit = 150
const emptyState: State = { messages: [], loading: false, loadFailed: false, hasOlder: false, olderLoading: false, pendingIds: new Set() }

function mergeMessages(...lists: Message[][]) {
  const byId = new Map<number, Message>()
  for (const list of lists) for (const message of list) byId.set(message.id, message)
  return [...byId.values()].sort((a, b) => a.id - b.id)
}

function visitRequest<T>(visit: Visit, path: string, init?: RequestInit, keepWrite = false) {
  const signal = AbortSignal.any([keepWrite ? visit.session.controller.signal : visit.controller.signal, AbortSignal.timeout(12000)])
  return request<T>(path, visit.token, { ...init, signal })
}

function matches(actual: Message | undefined, expected: Message) {
  return actual?.text === expected.text && (actual.edited_at === expected.edited_at || (
    !!actual.edited_at && !!expected.edited_at && Date.parse(actual.edited_at) === Date.parse(expected.edited_at)
  ))
}

function confirmsUpdate(actual: Message | undefined, expected: Message) {
  if (matches(actual, expected)) return true
  const actualEditedAt = actual?.edited_at ? Date.parse(actual.edited_at) : Number.NaN
  const expectedEditedAt = expected.edited_at ? Date.parse(expected.edited_at) : Number.NaN
  // Another writer (for example an admin) may have edited the same bubble after PATCH.
  return Number.isFinite(actualEditedAt) && Number.isFinite(expectedEditedAt) && actualEditedAt > expectedEditedAt
}

export function useChatMessages({ chatId, token, userId, isAdmin, onError, onPrepend }: Options) {
  const visitRef = useRef<Visit | null>(null)
  const sessionRef = useRef<SessionWrites | null>(null)
  const [state, setState] = useState(emptyState)

  const active = useCallback((visit: Visit) => {
    return visitRef.current === visit && !visit.controller.signal.aborted
  }, [])

  const publish = useCallback((visit: Visit) => {
    if (!active(visit)) return
    const { messages, loading, loadFailed, hasOlder, olderLoading, changes: { pending } } = visit
    setState({ messages, loading, loadFailed, hasOlder, olderLoading, pendingIds: new Set(pending.keys()) })
  }, [active])

  const poll = useCallback(async (visit: Visit, background: boolean) => {
    if (!active(visit) || visit.polling) return
    visit.polling = true
    if (!visit.initialized && !background) {
      visit.loading = true; visit.loadFailed = false; publish(visit)
    }
    const writes = visit.changes.revision
    const base = `/messages?chat_id=${visit.chatId}`
    try {
      const latest = await visitRequest<Message[]>(visit, `${base}&limit=${limit}`)
      if (!active(visit) || visit.changes.revision !== writes) return
      const min = Math.min(...latest.map(message => message.id))
      const byId = new Map(latest.map(message => [message.id, message]))
      const ready = [...visit.changes.pending].filter((entry): entry is [number, Exclude<Pending, { kind: 'writing' }>] => entry[1].kind !== 'writing')
      const confirmed = new Map<number, Message | undefined>()

      await Promise.all(ready.map(async ([id, pending]) => {
        const inWindow = latest.length < limit || id >= min
        let actual = byId.get(id)
        if (!inWindow) {
          // `before` is exclusive. Ask for the immediate predecessor to verify this ID, not the newest page.
          try {
            const [candidate] = await visitRequest<Message[]>(visit, `${base}&limit=1&before=${id + 1}`)
            if (candidate?.id === id) actual = candidate
          } catch (error) {
            if (active(visit)) onError(error, true)
            return
          }
        }
        if (pending.kind === 'delete' ? actual === undefined : confirmsUpdate(actual, pending.message)) confirmed.set(id, actual)
      }))

      if (!active(visit) || visit.changes.revision !== writes) return
      const old = new Map(visit.messages.map(message => [message.id, message]))
      if (latest.length > 0) for (const [id, message] of old) if (id < min) byId.set(id, message)
      for (const [id, pending] of visit.changes.pending) {
        if (confirmed.has(id)) {
          const message = confirmed.get(id)
          if (!message) byId.delete(id)
          else if (old.has(id) || byId.has(id)) byId.set(id, message)
          visit.changes.pending.delete(id)
          visit.changes.revision++ // Discard older pages fetched before confirmation.
        } else if (old.has(id) || byId.has(id)) {
          byId.set(id, pending.original)
        }
      }
      if (!visit.initialized) visit.hasOlder = latest.length === limit
      visit.messages = mergeMessages([...byId.values()])
      visit.initialized = true
      visit.loadFailed = false
    } catch (error) {
      if (!active(visit)) return
      visit.loadFailed = !visit.initialized
      onError(error, background)
    } finally {
      if (active(visit)) {
        visit.polling = false
        visit.loading = false
        const now = Date.now()
        for (const [id, pending] of visit.changes.pending) {
          if (pending.kind !== 'writing' && pending.deadline <= now) {
            visit.changes.pending.delete(id)
            onError(new Error('Сервер не подтвердил изменение сообщения. Проверьте историю чата.'))
          }
        }
        publish(visit)
      }
    }
  }, [active, onError, publish])

  useLayoutEffect(() => {
    if (!token) return
    const session: SessionWrites = { controller: new AbortController(), chats: new Map() }
    sessionRef.current = session
    return () => {
      session.controller.abort()
      sessionRef.current = null
    }
  }, [token])

  useLayoutEffect(() => {
    const session = sessionRef.current
    if (chatId === undefined || !token || !session) {
      // oxlint-disable-next-line react/set-state-in-effect -- Reset the old chat before rendering another route.
      setState(emptyState)
      return
    }
    const changes = session.chats.get(chatId) ?? { pending: new Map<number, Pending>(), revision: 0 }
    session.chats.set(chatId, changes)
    const visit: Visit = {
      ...emptyState, chatId, token, controller: new AbortController(), changes, session,
      polling: false, initialized: false,
    }
    visitRef.current = visit
    // oxlint-disable-next-line react/set-state-in-effect -- Publish the first-load state for the new visit before paint.
    void poll(visit, false)
    const timer = window.setInterval(() => void poll(visit, true), 4000)
    return () => {
      visit.controller.abort()
      visitRef.current = null
      window.clearInterval(timer)
      if (!changes.pending.size) session.chats.delete(chatId)
    }
  }, [chatId, token, poll])

  async function loadOlder() {
    const visit = visitRef.current
    const oldest = visit?.messages[0]?.id
    if (!visit || oldest === undefined || !visit.hasOlder || visit.olderLoading) return
    visit.olderLoading = true
    const writes = visit.changes.revision
    publish(visit)
    try {
      const older = await visitRequest<Message[]>(visit, `/messages?chat_id=${visit.chatId}&limit=${limit}&before=${oldest}`)
      if (!active(visit) || visit.changes.revision !== writes) return
      if (older.length < limit) visit.hasOlder = false
      if (older.length > 0) onPrepend()
      visit.messages = mergeMessages(older.map(message => visit.changes.pending.get(message.id)?.original ?? message), visit.messages)
    } catch (error) {
      if (active(visit)) onError(error)
    } finally {
      if (active(visit)) { visit.olderLoading = false; publish(visit) }
    }
  }

  async function sendMessage(text: string) {
    const visit = visitRef.current
    if (!visit || !text.trim()) return false
    try {
      const message = await visitRequest<Message>(visit, '/messages', { method: 'POST', body: JSON.stringify({ chat_id: visit.chatId, text: text.trim() }) })
      if (!active(visit)) return false
      visit.changes.revision++
      visit.messages = mergeMessages(visit.messages, [message])
      publish(visit)
      return true
    } catch (error) {
      if (active(visit)) onError(error)
      return false
    }
  }

  async function mutate(id: number, text?: string) {
    const visit = visitRef.current
    const message = visit?.messages.find(item => item.id === id)
    if (!visit || !message || (message.user_id !== userId && !isAdmin) || visit.changes.pending.has(id)) return false
    if (text !== undefined && !text.trim()) return false
    visit.changes.pending.set(id, { kind: 'writing', original: message })
    publish(visit)
    try {
      const path = `/messages?id=${id}`
      const edited = text === undefined
        ? (await visitRequest(visit, path, { method: 'DELETE' }, true), null)
        : await visitRequest<Message>(visit, path, { method: 'PATCH', body: JSON.stringify({ text: text.trim() }) }, true)
      if (visit.session.controller.signal.aborted) return false
      // The next visit to this chat must still confirm the write; a previous GET cannot confirm it.
      visit.changes.revision++
      const deadline = Date.now() + 24000
      visit.changes.pending.set(id, edited
        ? { kind: 'update', original: message, message: edited, deadline }
        : { kind: 'delete', original: message, deadline })
      const current = visitRef.current
      if (current?.changes === visit.changes) publish(current)
      return active(visit)
    } catch (error) {
      visit.changes.pending.delete(id)
      const current = visitRef.current
      if (current?.changes === visit.changes) publish(current)
      // Writes outlive the route, but never a replaced or expired session.
      if (!visit.session.controller.signal.aborted && sessionRef.current === visit.session) onError(error)
      return false
    }
  }

  return {
    ...state, loadOlder, sendMessage,
    reload: async () => { if (visitRef.current) await poll(visitRef.current, false) },
    updateMessage: (id: number, text: string) => mutate(id, text),
    deleteMessage: (id: number) => mutate(id),
  }
}
