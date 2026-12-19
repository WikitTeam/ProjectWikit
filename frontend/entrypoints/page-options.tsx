import React, { useEffect, useState } from 'react'
import ReactDOM from 'react-dom'
import { sprintf } from 'sprintf-js'
import { attachHovertip } from '~util/hovertip'
import { t } from '~util/i18n'
import { NotificationSubscriptionData, subscribeToNotifications, unsubscribeFromNotifications } from '../api/notifications'
import { RatingMode } from '../api/rate'
import ArticleAuthorship from '../articles/article-authorship'
import ArticleBacklinksView from '../articles/article-backlinks'
import ArticleChild from '../articles/article-child'
import ArticleDelete from '../articles/article-delete'
import ArticleEditor from '../articles/article-editor'
import ArticleFavourite from '../articles/article-favourite'
import ArticleFiles from '../articles/article-files'
import ArticleHistory from '../articles/article-history'
import ArticleLock from '../articles/article-lock'
import ArticleParent from '../articles/article-parent'
import ArticleRating from '../articles/article-rating'
import ArticleRename from '../articles/article-rename'
import ArticleSource from '../articles/article-source'
import ArticleTags from '../articles/article-tags'
import useConstCallback from '../util/const-callback'
import { showReportModal } from '../util/report-modal'
import WikidotModal from '../util/wikidot-modal'

interface Props {
  pageId: string
  optionsEnabled?: boolean
  editable?: boolean
  lockable?: boolean
  tagable?: boolean
  rating?: number
  ratingVotes?: number
  ratingMode?: RatingMode
  pathParams?: { [key: string]: string }
  canRate?: boolean
  canDelete?: boolean
  canComment?: boolean
  canViewComments?: boolean
  commentThread?: string
  commentCount?: number
  canCreateTags?: boolean
  canManageFiles?: boolean
  canRename?: boolean
  canCreateHere?: boolean
  canManageAuthors?: boolean
  canResetVotes?: boolean
  canWatch?: boolean
  isWatching?: boolean
  favourites?: number
  isFavourited?: boolean
  isForm?: boolean
  editForbiddenHint?: string
  requiredTags?: string[][]
  preferences?: { [key: string]: any }
  pageInfo?: string
}

type SubViewType =
  | 'edit'
  | 'rating'
  | 'favourite'
  | 'tags'
  | 'history'
  | 'source'
  | 'parent'
  | 'child'
  | 'lock'
  | 'rename'
  | 'files'
  | 'delete'
  | 'backlinks'
  | 'authorship'
  | null

const BUTTON_HINTS: [string, string][] = [
  ['edit-button', 'page-options.hint.edit'],
  ['pagerate-button', 'page-options.hint.rate'],
  ['favourite-button', 'page-options.hint.favourite'],
  ['tags-button', 'page-options.hint.tags'],
  ['discuss-button', 'page-options.hint.discuss'],
  ['history-button', 'page-options.hint.history'],
  ['files-button', 'page-options.hint.files'],
  ['more-options-button', 'page-options.hint.more'],
  ['backlinks-button', 'page-options.hint.backlinks'],
  ['view-source-button', 'page-options.hint.source'],
  ['view-authorship-button', 'page-options.hint.authorship'],
  ['parent-page-button', 'page-options.hint.parent'],
  ['child-page-button', 'page-options.hint.new-child'],
  ['page-block-button', 'page-options.hint.lock'],
  ['rename-move-button', 'page-options.hint.rename'],
  ['delete-button', 'page-options.hint.delete'],
]

const PageOptions: React.FC<Props> = ({
  pageId,
  optionsEnabled,
  editable,
  lockable,
  tagable,
  rating,
  ratingVotes,
  ratingMode,
  favourites,
  isFavourited,
  isForm,
  editForbiddenHint,
  requiredTags,
  pathParams,
  canRate,
  canDelete,
  canComment,
  canViewComments,
  commentThread,
  commentCount,
  canCreateTags,
  canManageFiles,
  canRename,
  canCreateHere,
  canManageAuthors,
  canResetVotes,
  canWatch,
  isWatching,
  preferences,
  pageInfo,
}: Props) => {
  const [subView, setSubView] = useState<SubViewType>(null)
  const [extOptions, setExtOptions] = useState(false)
  const [isNewEditor, setIsNewEditor] = useState(false)
  const [isNowWatching, setIsNowWatching] = useState(isWatching)
  const [favouriteCount, setFavouriteCount] = useState(favourites ?? 0)
  const [isNowFavourited, setIsNowFavourited] = useState(Boolean(isFavourited))
  const [isSaving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [showForbiddenHint, setShowForbiddenHint] = useState(false)
  const [onCancelNewEditor, setOnCancelNewEditor] = useState<() => void>()

  useEffect(() => {
    ;(window as any)._openNewEditor = (func?: () => void) => {
      if (!(optionsEnabled ? editable : canCreateHere)) {
        if (editForbiddenHint) setShowForbiddenHint(true)
        else setError(t('page-options.edit-forbidden'))
        func?.()
        return
      }
      setTimeout(() => window.scrollTo(0, document.body.scrollHeight), 0)
      setOnCancelNewEditor(func)
      if (optionsEnabled) {
        setSubView('edit')
      } else {
        setIsNewEditor(true)
      }
    }
    if (pathParams?.['edit']) (window as any)._openNewEditor()
  }, [])

  // Runs on every render because the second row of buttons only exists once the
  // reader expands it.
  useEffect(() => {
    for (const [id, key] of BUTTON_HINTS) {
      const button = document.getElementById(id)
      if (button) attachHovertip(button, t(key))
    }
  })

  const onEdit = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('edit')
  })

  const onFavourite = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('favourite')
  })

  const onRate = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('rating')
  })

  const onTags = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('tags')
  })

  const onCancelSubView = useConstCallback(() => {
    if (isNewEditor && onCancelNewEditor) {
      onCancelNewEditor()
    }
    setSubView(null)
    setIsNewEditor(false)
  })

  const onHistory = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('history')
  })

  const onFiles = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('files')
  })

  const onSource = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('source')
  })

  const onParent = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('parent')
  })

  const onChild = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('child')
  })

  const onLock = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('lock')
  })

  const onRename = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('rename')
  })

  const onDelete = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('delete')
  })

  const onBacklinks = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('backlinks')
  })

  const onAuthorship = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('authorship')
  })

  const onWatch = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()

    let request: NotificationSubscriptionData = {}

    if (e.target.id === 'watchPage') request = { pageId }
    else if (e.target.id === 'watchThread') request = { forumThreadId: +(pathParams?.t ?? '-1') }

    const action = isNowWatching ? unsubscribeFromNotifications : subscribeToNotifications

    let loadDelay = setTimeout(() => {
      setSaving(true)
    }, 1000)
    action(request)
      .then(() => {
        setIsNowWatching(!isNowWatching)
      })
      .catch(e => {
        setError(e.error || t('common.server-unreachable'))
      })
      .finally(() => {
        clearTimeout(loadDelay)
        setSaving(false)
      })
  })

  const onCloseError = useConstCallback(() => {
    setError('')
  })

  const toggleExtOptions = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setExtOptions(!extOptions)
  })

  const renderRating = useConstCallback(() => {
    if (ratingMode === 'updown') {
      return sprintf('%+d', rating)
    } else if (ratingMode === 'stars') {
      return ratingVotes ? sprintf('%.1f', rating) : '—'
    } else {
      return 'n/a'
    }
  })

  const renderSubView = useConstCallback(() => {
    return ReactDOM.createPortal(pickSubView(), document.getElementById('action-area')!)
  })

  const pickSubView = useConstCallback(() => {
    switch (subView) {
      case 'edit':
        return (
          <ArticleEditor
            pageId={pageId}
            pathParams={pathParams}
            useAdvancedEditor={preferences?.['qol__advanced_source_editor_enabled'] === true}
            onClose={onCancelSubView}
            previewTitleElement={document.getElementById('page-title') ?? undefined}
            previewBodyElement={document.getElementById('page-content') ?? undefined}
            previewStyleElements={() => Array.from(document.querySelectorAll<HTMLStyleElement>('style.computed-style'))}
          />
        )

      case 'rating':
        return (
          <ArticleRating
            pageId={pageId}
            rating={rating ?? 0}
            canEdit={Boolean(editable)}
            canResetVotes={Boolean(canResetVotes)}
            onClose={onCancelSubView}
          />
        )

      case 'favourite':
        return (
          <ArticleFavourite
            pageId={pageId}
            favourites={favouriteCount}
            favourited={isNowFavourited}
            onChange={(count, mine) => {
              setFavouriteCount(count)
              setIsNowFavourited(mine)
            }}
            onClose={onCancelSubView}
          />
        )

      case 'tags':
        return <ArticleTags pageId={pageId} onClose={onCancelSubView} canCreateTags={canCreateTags} />

      case 'history':
        return <ArticleHistory pageId={pageId} pathParams={pathParams} onClose={onCancelSubView} />

      case 'source':
        return <ArticleSource pageId={pageId} onClose={onCancelSubView} />

      case 'parent':
        return <ArticleParent pageId={pageId} onClose={onCancelSubView} />

      case 'child':
        return <ArticleChild pageId={pageId} onClose={onCancelSubView} />

      case 'lock':
        return <ArticleLock pageId={pageId} onClose={onCancelSubView} />

      case 'rename':
        return <ArticleRename pageId={pageId} onClose={onCancelSubView} />

      case 'files':
        return <ArticleFiles pageId={pageId} onClose={onCancelSubView} editable={Boolean(canManageFiles)} />

      case 'delete':
        return <ArticleDelete pageId={pageId} canDelete={canDelete} canRename={canRename} onClose={onCancelSubView} />

      case 'backlinks':
        return <ArticleBacklinksView pageId={pageId} onClose={onCancelSubView} />

      case 'authorship':
        return <ArticleAuthorship user={null} pageId={pageId} onClose={onCancelSubView} editable={canManageAuthors} />

      default:
        return null
    }
  })

  if (isNewEditor) {
    return (
      <ArticleEditor
        pageId={pageId}
        isNew
        requiredTags={requiredTags}
        pathParams={pathParams}
        useAdvancedEditor={preferences?.['qol__advanced_source_editor_enabled'] === true}
        onClose={onCancelSubView}
        previewTitleElement={document.getElementById('page-title') ?? undefined}
        previewBodyElement={document.getElementById('page-content') ?? undefined}
      />
    )
  }

  // fix as wikidot
  const info = pageInfo !== undefined ? <div id="page-info" dangerouslySetInnerHTML={{ __html: pageInfo }} /> : null

  const notices = (
    <>
      {showForbiddenHint && editForbiddenHint && (
        <WikidotModal buttons={[{ title: t('page-options.error-dismiss'), onClick: () => setShowForbiddenHint(false) }]}>
          <div dangerouslySetInnerHTML={{ __html: editForbiddenHint }} />
        </WikidotModal>
      )}
      {error && (
        <WikidotModal buttons={[{ title: t('page-options.error-dismiss'), onClick: onCloseError }]} isError>
          <p>
            <strong>{t('page-options.error-label')}</strong> {error}
          </p>
        </WikidotModal>
      )}
    </>
  )

  if (!optionsEnabled) {
    return (
      <>
        {info}
        {notices}
      </>
    )
  }

  return (
    <>
      {info}
      {canWatch && (
        <div className="page-watch-options">
          {pageId === 'forum:thread' && (
            <a href="#" id="watchThread" onClick={onWatch}>
              {isNowWatching ? t('page-options.watch-stop') : t('page-options.watch-start')}
            </a>
          )}
          {!pageId.startsWith('forum:') && (
            <a href="#" id="watchPage" onClick={onWatch}>
              {isNowWatching ? t('page-options.watch-stop') : t('page-options.watch-start')}
            </a>
          )}
          {!pageId.startsWith('forum:') && (
            <>
              {' | '}
              <a
                href="#"
                id="reportPage"
                onClick={e => {
                  e.preventDefault()
                  showReportModal({ page: pageId }, t('report.page'))
                }}
              >
                {t('report.action')}
              </a>
            </>
          )}
        </div>
      )}
      {isSaving && (
        <WikidotModal isLoading>
          <p>{t('page-options.saving')}</p>
        </WikidotModal>
      )}
      {notices}
      <div id="page-options-bottom" className="page-options-bottom">
        {editable && (
          <a id="edit-button" className="btn btn-default" href="#" onClick={onEdit}>
            {t('page-options.edit')}
          </a>
        )}
        {ratingMode != 'disabled' && (
          <a id="pagerate-button" className="btn btn-default" href="#" onClick={onRate}>
            {t('page-options.rate')} ({renderRating()})
          </a>
        )}
        {!isForm && (
          <a id="favourite-button" className="btn btn-default" href="#" onClick={onFavourite}>
            {t('page-options.favourite')} ({favouriteCount})
          </a>
        )}
        {tagable && !isForm && (
          <a id="tags-button" className="btn btn-default" href="#" onClick={onTags}>
            {t('page-options.tags')}
          </a>
        )}
        {canViewComments && (
          <a id="discuss-button" className="btn btn-default" href={commentThread || '/forum/start'}>
            {t('page-options.discuss')} ({commentCount || 0})
          </a>
        )}
        <a id="history-button" className="btn btn-default" href="#" onClick={onHistory}>
          {t('page-options.history')}
        </a>
        {!isForm && (
          <a id="files-button" className="btn btn-default" href="#" onClick={onFiles}>
            {t('page-options.files')}
          </a>
        )}
        <a id="more-options-button" className="btn btn-default" href="#" onClick={toggleExtOptions}>
          {extOptions ? '-' : '+'} {t('page-options.more')}
        </a>
      </div>
      {extOptions && (
        <div id="page-options-bottom-2" className="page-options-bottom form-actions">
          <a id="backlinks-button" className="btn btn-default" href="#" onClick={onBacklinks}>
            {t('page-options.backlinks')}
          </a>
          <a id="view-source-button" className="btn btn-default" href="#" onClick={onSource}>
            {t('page-options.source')}
          </a>
          {!isForm && (
            <a id="view-authorship-button" className="btn btn-default" href="#" onClick={onAuthorship}>
              {t('page-options.authorship')}
            </a>
          )}
          {editable && !isForm && (
            <a id="parent-page-button" className="btn btn-default" href="#" onClick={onParent}>
              {t('page-options.parent')}
            </a>
          )}
          {canCreateHere && !isForm && (
            <a id="child-page-button" className="btn btn-default" href="#" onClick={onChild}>
              {t('page-options.new-child')}
            </a>
          )}
          {lockable && (
            <a id="page-block-button" className="btn btn-default" href="#" onClick={onLock}>
              {t('page-options.lock')}
            </a>
          )}
          {canRename && !isForm && (
            <a id="rename-move-button" className="btn btn-default" href="#" onClick={onRename}>
              {t('page-options.rename')}
            </a>
          )}
          {(canRename || canDelete) && (
            <a id="delete-button" className="btn btn-default" href="#" onClick={onDelete}>
              {t('page-options.delete')}
            </a>
          )}
        </div>
      )}
      {renderSubView()}
    </>
  )
}

export default PageOptions
