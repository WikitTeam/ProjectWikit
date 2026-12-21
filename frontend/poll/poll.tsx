import * as React from 'react'
import { useEffect, useState } from 'react'
import styled from 'styled-components'
import { callModule } from '../api/modules'
import { UserData } from '../api/user'
import formatDate from '../util/date-format'
import { showInfoModal } from '../util/wikidot-modal'
import { t } from '~util/i18n'
import UserView from '../util/user-view'

interface PollOption {
  text: string
  mine: boolean
  votes?: number
  voters?: UserData[]
}

interface PollState {
  name: string
  options: PollOption[]
  maxChoices: number
  opensAt: number | null
  closesAt: number | null
  roles: string[]
  closed: boolean
  results: string
  resultsVisible: boolean
  voters: number
  votersMode: string
  manage: number | null
  voted: boolean
  canVote: boolean
  reason: string
}

interface Props {
  name: string
  page: string
  options: string[]
  questionHTML: string
  preview: boolean
  votersKept: boolean
  rulesKept: string
}

const Root = styled.div`
  box-sizing: border-box;
  max-width: 40em;
  margin: 1em 0;
  padding: 0.8em 1em;
  border: 1px solid rgba(128, 128, 128, 0.4);
  text-align: left;

  .w-poll-question > :first-child {
    margin-top: 0;
  }
  .w-poll-question > :last-child {
    margin-bottom: 0.6em;
  }
  .w-poll-hint {
    font-size: 0.9em;
    opacity: 0.7;
    margin-bottom: 0.4em;
  }
  .w-poll-choice {
    display: flex;
    align-items: baseline;
    gap: 0.5em;
    padding: 0.25em 0;
    cursor: pointer;

    input {
      margin: 0;
    }
    .w-poll-count {
      margin-left: auto;
    }
  }
  .w-poll-row {
    padding: 0.3em 0;
  }
  .w-poll-row-head {
    display: flex;
    justify-content: space-between;
    gap: 1em;
  }
  .w-poll-row.mine .w-poll-row-text {
    font-weight: bold;
  }
  .w-poll-row.mine .w-poll-row-text::after {
    content: ' \\2713';
  }
  .w-poll-count {
    white-space: nowrap;
    opacity: 0.75;
    font-variant-numeric: tabular-nums;
  }
  .w-poll-bar {
    height: 6px;
    margin-top: 0.25em;
    background: rgba(128, 128, 128, 0.18);
  }
  .w-poll-bar > div {
    height: 100%;
    background: currentColor;
    opacity: 0.55;
    transition: width 0.3s;
  }
  .w-poll-row.mine .w-poll-bar > div {
    opacity: 0.85;
  }
  .w-poll-who {
    margin-top: 0.3em;
    font-size: 0.9em;
    display: flex;
    flex-wrap: wrap;
    gap: 0.2em 0.8em;
  }
  .w-poll-foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5em 1em;
    margin-top: 0.7em;
    font-size: 0.9em;
  }
  .w-poll-meta {
    opacity: 0.7;
  }
  .w-poll-actions {
    display: flex;
    gap: 0.5em;
    margin-left: auto;
  }
  .w-poll-error {
    color: #c00;
    margin-top: 0.4em;
  }
`

function percent(votes: number, total: number): number {
  return total > 0 ? Math.round((votes / total) * 100) : 0
}

const Poll: React.FC<Props> = ({ name, page, options, questionHTML, preview, votersKept, rulesKept }) => {
  const [state, setState] = useState<PollState>()
  const [picked, setPicked] = useState<string[]>([])
  const [editing, setEditing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const apply = (next: PollState) => {
    setState(next)
    setPicked(next.options.filter(o => o.mine).map(o => o.text))
    setEditing(false)
  }

  useEffect(() => {
    if (preview) return
    callModule<PollState>({ module: 'poll', method: 'get', pageId: page, params: { name } })
      .then(apply)
      .catch(e => setError(e?.error || t('common.server-unreachable')))
  }, [name, page, preview])

  const submit = async (choices: string[]) => {
    if (state?.reason === 'role' && choices.length > 0) {
      showInfoModal(
        <>
          {t('poll.role-only')}
          <br />
          {t('poll.roles', { roles: state.roles.join(t('poll.roles-separator')) })}
        </>,
      )
      return
    }
    setBusy(true)
    setError('')
    try {
      apply(await callModule<PollState>({ module: 'poll', method: 'vote', pageId: page, params: { name, choices: choices.join('\n') } }))
    } catch (e: any) {
      setError(e?.error || t('common.server-unreachable'))
    } finally {
      setBusy(false)
    }
  }

  const max = state?.maxChoices ?? 1
  const toggle = (text: string) => {
    if (max === 1) setPicked([text])
    else if (picked.includes(text)) setPicked(picked.filter(one => one !== text))
    else if (picked.length < max) setPicked([...picked, text])
  }

  const choosing = preview || (!!state && (state.canVote || state.reason === 'role') && (!state.voted || editing))
  const total = state?.voters ?? 0
  const labels = state ? state.options.map(o => o.text) : options
  const votesOf = (text: string) => state?.options.find(o => o.text === text)?.votes

  const reasonText = () => {
    if (!state || state.canVote) return null
    switch (state.reason) {
      case 'login':
        return <a href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>{t('poll.login')}</a>
      case 'unverified':
        return t('poll.unverified')
      case 'forbidden':
        return t('poll.forbidden')
      case 'unapproved':
        return t('poll.unapproved')
      default:
        return null
    }
  }

  const hiddenText = () => {
    if (!state || state.resultsVisible || choosing) return null
    return state.results === 'closed' ? t('poll.results-after-close') : t('poll.results-after-vote')
  }

  return (
    <Root>
      <div className="w-poll-question" dangerouslySetInnerHTML={{ __html: questionHTML }} />
      {choosing && max > 1 && <div className="w-poll-hint">{t('poll.pick-up-to', { count: max })}</div>}
      {choosing
        ? labels.map(text => (
            <label key={text} className="w-poll-choice">
              <input
                type={max === 1 ? 'radio' : 'checkbox'}
                name={`w-poll-${name}`}
                checked={picked.includes(text)}
                disabled={preview || busy || (max > 1 && !picked.includes(text) && picked.length >= max)}
                onChange={() => toggle(text)}
              />
              <span>{text}</span>
              {votesOf(text) !== undefined && (
                <span className="w-poll-count">{t('poll.count', { count: votesOf(text)!, percent: percent(votesOf(text)!, total) })}</span>
              )}
            </label>
          ))
        : state?.options.map(option => (
            <div key={option.text} className={`w-poll-row${option.mine ? ' mine' : ''}`}>
              <div className="w-poll-row-head">
                <span className="w-poll-row-text">{option.text}</span>
                {option.votes !== undefined && (
                  <span className="w-poll-count">{t('poll.count', { count: option.votes, percent: percent(option.votes, total) })}</span>
                )}
              </div>
              {option.votes !== undefined && (
                <div className="w-poll-bar">
                  <div style={{ width: `${percent(option.votes, total)}%` }} />
                </div>
              )}
              {option.voters && option.voters.length > 0 && (
                <div className="w-poll-who">
                  {option.voters.map(user => (
                    <UserView key={user.id} data={user} />
                  ))}
                </div>
              )}
            </div>
          ))}
      <div className="w-poll-foot">
        <span className="w-poll-meta">
          {preview && t('poll.preview')}
          {state && t('poll.voters', { count: state.voters })}
          {state?.opensAt && state.reason === 'notopen' && ' '}
          {state?.opensAt && state.reason === 'notopen' && t('poll.opens', { when: formatDate(new Date(state.opensAt)) })}
          {state?.closesAt && ' '}
          {state?.closesAt && (state.closed ? t('poll.closed') : t('poll.closes', { when: formatDate(new Date(state.closesAt)) }))}
        </span>
        {hiddenText() && <span className="w-poll-meta">{hiddenText()}</span>}
        {state?.votersMode === 'staff' && <span className="w-poll-meta">{t('poll.voters-staff')}</span>}
        {votersKept && <span className="w-poll-meta">{t('poll.voters-kept')}</span>}
        {rulesKept === 'votes' && <span className="w-poll-meta">{t('poll.rules-kept')}</span>}
        {rulesKept === 'managed' && <span className="w-poll-meta">{t('poll.rules-managed')}</span>}
        {state?.manage && <a href={`/-/admin/polls/${state.manage}`}>{t('poll.manage')}</a>}
        {reasonText() && <span>{reasonText()}</span>}
        {state && (
          <span className="w-poll-actions">
            {choosing && editing && <input type="button" className="btn" value={t('poll.cancel')} disabled={busy} onClick={() => apply(state)} />}
            {choosing && state.voted && <input type="button" className="btn" value={t('poll.retract')} disabled={busy} onClick={() => submit([])} />}
            {choosing && (
              <input
                type="button"
                className="btn btn-primary"
                value={t('poll.vote')}
                disabled={busy || picked.length === 0}
                onClick={() => submit(picked)}
              />
            )}
            {!choosing && state.canVote && state.voted && (
              <input type="button" className="btn" value={t('poll.change')} onClick={() => setEditing(true)} />
            )}
          </span>
        )}
      </div>
      {error && <div className="w-poll-error">{error}</div>}
    </Root>
  )
}

export default Poll
