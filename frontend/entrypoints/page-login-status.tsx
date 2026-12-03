import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { Paths } from '~reactive/paths'
import { t } from '~util/i18n'
import { onUnreadMessages } from '~util/message-stream'
import { UnreadCounts } from '../api/notifications'
import { UserData } from '../api/user'
import useConstCallback from '../util/const-callback'
import { DEFAULT_AVATAR } from '../util/user-view'
import formatDate from '../util/date-format'
import WikidotModal, { showErrorModal } from '../util/wikidot-modal'

interface Sanction {
  kind: 'ban' | 'mute' | 'edit' | 'rating'
  until: string | null
  reason: string
  setAt: string
}

interface Props {
  user: UserData
  notificationCount: number
  unread?: UnreadCounts
  signupClosed?: boolean
  sanctions?: Sanction[]
}

const SEEN_SANCTIONS = 'pwikit-seen-sanctions'

const sanctionKey = (one: Sanction) => `${one.kind}@${one.setAt}`

function seenSanctions(): string[] {
  try {
    return JSON.parse(window.localStorage.getItem(SEEN_SANCTIONS) || '[]')
  } catch {
    return []
  }
}

const SanctionNotice: React.FC<{ sanctions: Sanction[] }> = ({ sanctions }) => {
  const [shown, setShown] = useState<Sanction[]>(() => {
    const seen = seenSanctions()
    return sanctions.filter(one => !seen.includes(sanctionKey(one)))
  })

  const onClose = useConstCallback(() => {
    try {
      window.localStorage.setItem(SEEN_SANCTIONS, JSON.stringify(sanctions.map(sanctionKey)))
    } catch {}
    setShown([])
  })

  if (!shown.length) {
    return null
  }
  return (
    <WikidotModal buttons={[{ title: t('page-login-status.sanction-close'), onClick: onClose }]}>
      {shown.map(one => (
        <div key={sanctionKey(one)}>
          <p>
            <strong>{t(`page-login-status.sanction-${one.kind}`)}</strong>
          </p>
          {one.until && <p>{t('page-login-status.sanction-until', { when: formatDate(new Date(one.until)) })}</p>}
          {one.reason && <p>{t('page-login-status.sanction-reason', { reason: one.reason })}</p>}
        </div>
      ))}
    </WikidotModal>
  )
}

const PageLoginStatus: React.FC<Props> = ({ user, notificationCount, unread, signupClosed, sanctions }: Props) => {
  const withCount = (label: string, count?: number) => (count ? t('page-login-status.with-count', { label, count }) : label)
  const [isOpen, setIsOpen] = useState(false)
  const [unreadMessages, setUnreadMessages] = useState(unread?.messages)

  useEffect(() => onUnreadMessages(setUnreadMessages), [])
  const menuRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    window.addEventListener('click', onPageClick)

    return () => {
      window.removeEventListener('click', onPageClick)
    }
  }, [])

  const onPageClick = useConstCallback(e => {
    let p = e.target
    while (p) {
      if (p === menuRef) {
        return
      }
      p = p.parentNode
    }
    setIsOpen(false)
  })

  const toggleMenu = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()

    setIsOpen(!isOpen)
  })

  const onSignUp = useConstCallback(e => {
    if (!signupClosed) {
      return
    }
    e.preventDefault()
    showErrorModal(t('page-login-status.signup-closed'))
  })

  if (user.type === 'anonymous') {
    return (
      <>
        <a className="login-status-create-account btn" href="/-/signup" onClick={onSignUp}>
          {t('page-login-status.sign-up')}
        </a>{' '}
        <span>{t('page-login-status.or')}</span>{' '}
        <a className="login-status-sign-in btn btn-primary" href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>
          {t('page-login-status.sign-in')}
        </a>
      </>
    )
  } else {
    return (
      <>
        {sanctions && sanctions.length > 0 && <SanctionNotice sanctions={sanctions} />}
        <span className="printuser w-user">
          <a href={`/-/users/${user.urlName || user.username}`}>
            <img className="small" src={user.avatar || DEFAULT_AVATAR} alt={user.name || user.username} />
          </a>
          {user.name || user.username}
        </span>
        {(user.admin || user.staff) && (
          <>
            {' '}|{' '}
            <a id="w-admin-link" href={`/-/admin`} target="_blank">
              {t('page-login-status.admin')}
            </a>
          </>
        )}
        {' | '}
        <a id="my-account" href={`/-/profile/edit`}>
          {t('page-login-status.profile')}
        </a>
        {notificationCount > 0 && (
          <>
            {' '}
            <a href={`/-${Paths.notificationsUnread}`}>
              <strong>({notificationCount})</strong>
            </a>
          </>
        )}
        <a id="account-topbutton" href="#" onClick={toggleMenu}>
          ▼
        </a>
        {isOpen && (
          <div id="account-options" ref={menuRef} style={{ display: 'block' }}>
            <ul>
              <li>
                <a href={`/-/notifications`}>{withCount(t('page-login-status.notifications'), unread?.notices)}</a>
              </li>
              <li>
                <a href={`/-/notifications/comments`}>{withCount(t('page-login-status.comments'), unread?.comments)}</a>
              </li>
              <li>
                <a href={`/-/messages`}>{withCount(t('page-login-status.messages'), unreadMessages)}</a>
              </li>
              <li>
                <a href={`/-/favourites`}>{t('page-login-status.favourites')}</a>
              </li>
              <li>
                <a href={`/-/ratings`}>{t('page-login-status.ratings')}</a>
              </li>
              <li>
                <a href={`/-/liked-posts`}>{t('page-login-status.liked-posts')}</a>
              </li>
              <li>
                <a href={`/-/my-tickets`}>{t('page-login-status.my-tickets')}</a>
              </li>
              <li>
                <a href={`/-/profile/edit`}>{t('page-login-status.settings')}</a>
              </li>
              <li>
                <a href={`/-/logout?to=${encodeURIComponent(window.location.href)}`}>{t('page-login-status.sign-out')}</a>
              </li>
            </ul>
          </div>
        )}
      </>
    )
  }
}

export default PageLoginStatus
