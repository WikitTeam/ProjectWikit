import * as React from 'react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import styled from 'styled-components'
import { ChatMessage, ChatMessagesResponse, deleteChatMessage, fetchChatMessages, sendChatMessage, watchChatRoom } from '../api/chat'
import formatDate from '../util/date-format'
import { t } from '~util/i18n'
import UserView from '../util/user-view'
import { showConfirmModal, showErrorModal } from '../util/wikidot-modal'
import { showReportModal } from '../util/report-modal'

interface Props {
  roomId: number
  page: string
}

const maxLength = 1000
const groupGap = 5 * 60 * 1000
const narrowWidth = 400
const tinyWidth = 160

const Root = styled.div`
  display: flex;
  flex-direction: column;
  height: 100%;
  box-sizing: border-box;
  border: 1px solid rgba(128, 128, 128, 0.4);
  position: relative;
  font-size: 0.95em;
  text-align: left;

  .w-chat-title {
    padding: 0.4em 0.7em;
    font-weight: bold;
    border-bottom: 1px solid rgba(128, 128, 128, 0.3);
  }
  .w-chat-list {
    flex: 1 1 auto;
    overflow-y: auto;
    padding: 0.3em 0;
    min-height: 0;
  }
  .w-chat-older {
    text-align: center;
    margin: 0.3em 0;
  }
  .w-chat-empty {
    text-align: center;
    opacity: 0.6;
    margin: 1em 0;
  }
  .w-chat-message {
    position: relative;
    padding: 0.15em 0.7em;
    border-left: 3px solid transparent;

    &.first {
      margin-top: 0.5em;
    }
    &.mentions-me {
      border-left-color: #e0a800;
      background: rgba(255, 200, 0, 0.12);
    }
    &.highlight {
      background: rgba(255, 200, 0, 0.35);
      transition: background 1.5s;
    }
    &:hover,
    &:focus-within {
      background-color: rgba(128, 128, 128, 0.08);
    }
    &:hover .w-chat-actions,
    &:focus-within .w-chat-actions {
      visibility: visible;
    }
  }
  .w-chat-head {
    display: flex;
    align-items: baseline;
    gap: 0.6em;
  }
  .w-chat-time {
    font-size: 0.85em;
    opacity: 0.6;
  }
  .w-chat-body {
    white-space: pre-wrap;
    word-break: break-word;
    overflow-wrap: anywhere;
  }
  .w-chat-mention {
    font-weight: bold;
  }
  .w-chat-mention.me {
    background: rgba(255, 200, 0, 0.35);
    padding: 0 2px;
  }
  .w-chat-actions {
    visibility: hidden;
    position: absolute;
    top: 0.1em;
    right: 0.5em;
    font-size: 0.85em;

    a {
      margin-left: 0.6em;
      cursor: pointer;
    }
  }
  .w-chat-jump {
    position: absolute;
    left: 50%;
    transform: translateX(-50%);
    z-index: 1;
    padding: 0.2em 0.9em;
    border: 1px solid rgba(128, 128, 128, 0.5);
    border-radius: 1em;
    background: #fff;
    color: #333;
    cursor: pointer;
    box-shadow: 0 1px 4px rgba(0, 0, 0, 0.2);
    white-space: nowrap;
  }
  .w-chat-jump.up {
    top: 2.6em;
  }
  .w-chat-jump.up::before {
    content: '\\2191\\00a0';
  }
  .w-chat-jump.down {
    bottom: 4.5em;
  }
  .w-chat-jump.down::before {
    content: '\\2193\\00a0';
  }
  .w-chat-composer {
    display: flex;
    gap: 0.4em;
    padding: 0.4em;
    border-top: 1px solid rgba(128, 128, 128, 0.3);

    textarea {
      flex: 1 1 auto;
      min-width: 0;
      resize: none;
      height: 2.6em;
      box-sizing: border-box;
      font: inherit;
    }
  }
  .w-chat-notice {
    padding: 0.5em 0.7em;
    border-top: 1px solid rgba(128, 128, 128, 0.3);
    opacity: 0.75;
  }
  .w-chat-error {
    color: #c00;
    padding: 0 0.7em 0.3em;
  }

  &.narrow {
    font-size: 0.9em;
    .w-chat-message {
      padding: 0.15em 0.4em;
    }
    .w-chat-actions {
      position: static;
      display: none;
      text-align: right;

      a {
        margin-left: 0.5em;
      }
    }
    .w-chat-message:hover .w-chat-actions,
    .w-chat-message:focus-within .w-chat-actions {
      display: block;
    }
  }

  &.tiny .printuser img {
    display: none;
  }
`

const tokenPattern = /(https?:\/\/[^\s<>"]+)|(^|[^\p{L}\p{N}_])@([\p{L}\p{N}_.-]+)/gu

function renderBody(body: string, mineName: string | null): React.ReactNode[] {
  const out: React.ReactNode[] = []
  let last = 0
  for (const m of body.matchAll(tokenPattern)) {
    const at = m.index!
    if (m[1]) {
      out.push(body.slice(last, at))
      out.push(
        <a key={at} href={m[1]} target="_blank" rel="nofollow noopener noreferrer">
          {m[1]}
        </a>,
      )
      last = at + m[1].length
    } else {
      const start = at + m[2].length
      out.push(body.slice(last, start))
      const name = m[3].replace(/\.+$/, '')
      const me = mineName !== null && name.toLowerCase() === mineName
      out.push(
        <span key={start} className={`w-chat-mention${me ? ' me' : ''}`}>
          @{name}
        </span>,
      )
      last = start + 1 + name.length
    }
  }
  out.push(body.slice(last))
  return out
}

function timeLabel(at: Date): string {
  const now = new Date()
  const today = at.getFullYear() === now.getFullYear() && at.getMonth() === now.getMonth() && at.getDate() === now.getDate()
  if (today) return formatDate(at, '%H:%M')
  return formatDate(at, at.getFullYear() === now.getFullYear() ? '%m.%d %H:%M' : '%Y.%m.%d %H:%M')
}

const seenKey = (roomId: number) => `pwikit-chat-seen:${roomId}`

function readSeen(roomId: number): number {
  try {
    return Number(localStorage.getItem(seenKey(roomId))) || 0
  } catch {
    return 0
  }
}

function writeSeen(roomId: number, id: number) {
  try {
    localStorage.setItem(seenKey(roomId), String(id))
  } catch {}
}

const Chatroom: React.FC<Props> = ({ roomId, page }) => {
  const [state, setState] = useState<ChatMessagesResponse | null>(null)
  const [loadError, setLoadError] = useState('')
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const composerRef = useRef<HTMLTextAreaElement>(null)
  const [sendError, setSendError] = useState('')
  const [width, setWidth] = useState<number>()
  const [newBelow, setNewBelow] = useState(false)
  const [mentionHidden, setMentionHidden] = useState(false)
  const [seen, setSeen] = useState(() => readSeen(roomId))
  const [highlight, setHighlight] = useState(0)

  const rootRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const items = useRef(new Map<number, HTMLDivElement>())
  const stick = useRef(true)
  const keepOffset = useRef<number | null>(null)
  const scrollTo = useRef<number | null>(null)
  const stateRef = useRef(state)
  stateRef.current = state

  const atBottom = () => {
    const list = listRef.current
    return !list || list.scrollHeight - list.scrollTop - list.clientHeight < 30
  }

  const visible = (id: number) => {
    const list = listRef.current
    const item = items.current.get(id)
    if (!list || !item) return false
    const top = item.offsetTop - list.offsetTop - list.scrollTop
    return top + item.offsetHeight > 0 && top < list.clientHeight
  }

  const checkMention = useCallback(() => {
    const current = stateRef.current
    if (!current || !current.last_mention || current.last_mention <= seen) {
      setMentionHidden(false)
      return
    }
    if (visible(current.last_mention)) {
      setSeen(current.last_mention)
      writeSeen(roomId, current.last_mention)
      setMentionHidden(false)
    } else {
      setMentionHidden(true)
    }
  }, [seen, roomId])

  const refresh = useCallback(async () => {
    const current = stateRef.current
    const first = current?.messages[0]?.id
    const lastBefore = current?.messages[current.messages.length - 1]?.id ?? 0
    try {
      const next = await fetchChatMessages(roomId, first ? { from: first } : {})
      stick.current = atBottom()
      if (current && first) next.more = current.more
      setState(next)
      setLoadError('')
      const lastAfter = next.messages[next.messages.length - 1]?.id ?? 0
      if (!stick.current && lastAfter > lastBefore) setNewBelow(true)
    } catch (e: any) {
      if (!current) setLoadError(e?.error || t('chat.load-failed'))
    }
  }, [roomId])

  useEffect(() => {
    refresh()
    return watchChatRoom(roomId, refresh)
  }, [roomId, refresh])

  useEffect(() => {
    const root = rootRef.current
    if (!root || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(entries => setWidth(entries[0].contentRect.width))
    observer.observe(root)
    return () => observer.disconnect()
  }, [])

  useLayoutEffect(() => {
    const list = listRef.current
    if (!list || !state) return
    if (keepOffset.current !== null) {
      list.scrollTop = list.scrollHeight - keepOffset.current
      keepOffset.current = null
    } else if (scrollTo.current !== null) {
      const item = items.current.get(scrollTo.current)
      if (item) list.scrollTop = item.offsetTop - list.offsetTop - list.clientHeight / 3
      scrollTo.current = null
    } else if (stick.current) {
      list.scrollTop = list.scrollHeight
    }
  }, [state])

  useEffect(() => checkMention(), [state, checkMention])

  const onScroll = () => {
    stick.current = atBottom()
    if (stick.current) setNewBelow(false)
    checkMention()
  }

  const loadOlder = async () => {
    const current = stateRef.current
    if (!current || !current.messages.length) return
    try {
      const older = await fetchChatMessages(roomId, { before: current.messages[0].id })
      const list = listRef.current
      keepOffset.current = list ? list.scrollHeight - list.scrollTop : null
      setState({ ...current, more: older.more, messages: [...older.messages, ...current.messages] })
    } catch (e: any) {
      showErrorModal(e?.error || t('chat.load-failed'))
    }
  }

  const jumpToMention = async () => {
    const current = stateRef.current
    if (!current) return
    const target = current.last_mention
    if (!items.current.has(target)) {
      try {
        const around = await fetchChatMessages(roomId, { from: target })
        around.more = true
        stick.current = false
        scrollTo.current = target
        setState(around)
      } catch (e: any) {
        showErrorModal(e?.error || t('chat.load-failed'))
        return
      }
    } else {
      stick.current = false
      const list = listRef.current!
      const item = items.current.get(target)!
      list.scrollTop = item.offsetTop - list.offsetTop - list.clientHeight / 3
    }
    setSeen(target)
    writeSeen(roomId, target)
    setMentionHidden(false)
    setHighlight(target)
    window.setTimeout(() => setHighlight(0), 2000)
  }

  const jumpToBottom = () => {
    const list = listRef.current
    if (list) list.scrollTop = list.scrollHeight
    stick.current = true
    setNewBelow(false)
  }

  const send = async () => {
    const body = text.trim()
    if (!body || sending) return
    setSending(true)
    setSendError('')
    try {
      await sendChatMessage(roomId, body, page)
      setText('')
      stick.current = true
      await refresh()
      jumpToBottom()
    } catch (e: any) {
      setSendError(e?.error || t('chat.send-failed'))
    } finally {
      setSending(false)
      composerRef.current?.focus()
    }
  }

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      send()
    }
  }

  const remove = (message: ChatMessage) => {
    showConfirmModal(t('chat.delete-confirm'), t('chat.delete'), async () => {
      try {
        await deleteChatMessage(roomId, message.id)
        await refresh()
      } catch (e: any) {
        showErrorModal(e?.error || t('chat.delete-failed'))
      }
    })
  }

  const report = (message: ChatMessage) => {
    showReportModal({ chat_message_id: message.id }, t('chat.report-what', { name: message.author.name }))
  }

  if (loadError) {
    return (
      <div className="error-block">
        <p>{loadError}</p>
      </div>
    )
  }

  const me = state?.me?.id ?? null
  const myName = state?.me?.username ?? null
  const messages = state?.messages ?? []

  return (
    <Root ref={rootRef} className={width === undefined ? '' : `${width < narrowWidth ? 'narrow' : ''} ${width < tinyWidth ? 'tiny' : ''}`.trim()}>
      {state && <div className="w-chat-title">{state.room.title}</div>}
      {mentionHidden && (
        <button type="button" className="w-chat-jump up" onClick={jumpToMention}>
          {t('chat.jump-mention')}
        </button>
      )}
      <div className="w-chat-list" ref={listRef} onScroll={onScroll}>
        {state?.more && (
          <div className="w-chat-older">
            <a href="#" onClick={e => (e.preventDefault(), loadOlder())}>
              {t('chat.load-older')}
            </a>
          </div>
        )}
        {state && !messages.length && <div className="w-chat-empty">{t('chat.empty')}</div>}
        {messages.map((message, i) => {
          const at = new Date(message.created_at)
          const prev = messages[i - 1]
          const first = !prev || prev.author.id !== message.author.id || at.getTime() - new Date(prev.created_at).getTime() > groupGap
          const mine = me !== null && message.author.id === me
          const classes = ['w-chat-message']
          if (first) classes.push('first')
          if (me !== null && message.mentions.includes(me)) classes.push('mentions-me')
          if (highlight === message.id) classes.push('highlight')
          return (
            <div
              key={message.id}
              className={classes.join(' ')}
              ref={el => {
                if (el) items.current.set(message.id, el)
                else items.current.delete(message.id)
              }}
            >
              {first && (
                <div className="w-chat-head">
                  <UserView data={message.author} />
                  <span className="w-chat-time" title={formatDate(at)}>
                    {timeLabel(at)}
                  </span>
                </div>
              )}
              <div className="w-chat-body" title={first ? undefined : formatDate(at)}>
                {renderBody(message.body, myName)}
              </div>
              {me !== null && (
                <span className="w-chat-actions">
                  {!mine && message.author.type !== 'system' && (
                    <a role="button" tabIndex={0} onClick={() => report(message)}>
                      {t('chat.report')}
                    </a>
                  )}
                  {(mine || state?.room.moderate) && (
                    <a role="button" tabIndex={0} onClick={() => remove(message)}>
                      {t('chat.delete')}
                    </a>
                  )}
                </span>
              )}
            </div>
          )
        })}
      </div>
      {newBelow && (
        <button type="button" className="w-chat-jump down" onClick={jumpToBottom}>
          {t('chat.new-messages')}
        </button>
      )}
      {state &&
        (state.room.speak ? (
          <>
            {sendError && <div className="w-chat-error">{sendError}</div>}
            <div className="w-chat-composer">
              <textarea
                ref={composerRef}
                value={text}
                maxLength={maxLength}
                placeholder={t('chat.placeholder')}
                readOnly={sending}
                onChange={e => setText(e.target.value)}
                onKeyDown={onKeyDown}
              />
              <input type="button" className="btn btn-primary" value={t('chat.send')} disabled={sending || !text.trim()} onClick={send} />
            </div>
          </>
        ) : (
          <div className="w-chat-notice">{me === null ? t('chat.login-to-speak') : t('chat.no-speak')}</div>
        ))}
    </Root>
  )
}

export default Chatroom
