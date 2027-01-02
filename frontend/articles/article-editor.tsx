import { Editor } from '@monaco-editor/react'
import { editor } from 'monaco-editor'
import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import Trans from '~util/trans'
import {
  ArticleFormField,
  buildArticleFormSource,
  createArticle,
  fetchArticle,
  fetchArticleForm,
  fetchEditors,
  fetchPageFields,
  leaveEditing,
  markEditing,
  ArticleEditor as OtherEditor,
  PageField,
  pageFieldApplies,
  updateArticle,
} from '../api/articles'
import { makePreview } from '../api/preview'
import { UserData } from '../api/user'
import EditorToolbar, { monacoTarget, textareaTarget } from '../components/editor-toolbar'
import useConstCallback from '../util/const-callback'
import Loader from '../util/loader'
import { removeMessage, showPreviewMessage } from '../util/wikidot-message'
import WikidotModal from '../util/wikidot-modal'
import ArticleFormFields, { formInitialValues } from './article-form-fields'
import EditConflict, {
  conflictChoiceLabel,
  conflictChoices,
  ConflictHeads,
  EditConflictData,
  findConflicts,
  leftoverMarkers,
  markConflicts,
  resolveConflict,
  UserList,
} from './edit-conflict'

interface Props {
  pageId: string
  pathParams?: { [key: string]: string }
  isNew?: boolean
  useAdvancedEditor?: boolean
  onClose?: () => void
  previewTitleElement?: HTMLElement | (() => HTMLElement)
  previewBodyElement?: HTMLElement | (() => HTMLElement)
  previewStyleElements?: () => HTMLStyleElement[]
  requiredTags?: string[][]
}

function splitTags(raw: string) {
  return Array.from(
    new Set(
      raw
        .split(/[\s,+]+/)
        .filter(Boolean)
        .map(tag => tag.toLowerCase()),
    ),
  )
}

function guessTitle(pageId: string) {
  const pageIdSplit = pageId.split(':', 2)
  if (pageIdSplit.length === 2) pageId = pageIdSplit[1]
  else pageId = pageIdSplit[0]

  let result = ''
  let brk = true
  for (let i = 0; i < pageId.length; i++) {
    let char = pageId[i]
    if (char === '-') {
      if (!brk) {
        result += ' '
      }
      brk = true
      continue
    }
    if (brk) {
      char = char.toUpperCase()
      brk = false
    } else {
      char = char.toLowerCase()
    }
    result += char
  }
  return result
}

function getElement(e?: HTMLElement | (() => HTMLElement | undefined)) {
  if (!e) {
    return undefined
  }
  if (typeof e === 'function') {
    return e()
  }
  return e
}

const idleLimit = 15 * 60 * 1000

const EditorsNotice: React.FC<{ editors: OtherEditor[] }> = ({ editors }) => (
  <>
    {[true, false].map(changed => {
      const users = editors.filter(one => one.changed === changed).map(one => one.user)
      if (users.length === 0) return null
      return (
        <p key={String(changed)}>
          <Trans id={changed ? 'articles.editor.editing-now' : 'articles.editor.editing-opened'}>{{ users: <UserList users={users} /> }}</Trans>
        </p>
      )
    })}
  </>
)

const Styles = styled.div`
  .w-conflict-head-mine {
    background: rgba(64, 200, 174, 0.5);
  }
  .w-conflict-head-theirs {
    background: rgba(64, 166, 255, 0.5);
  }
  .w-conflict-sep {
    background: rgba(128, 128, 128, 0.25);
  }
  .w-conflict-mine {
    background: rgba(64, 200, 174, 0.2);
  }
  .w-conflict-theirs {
    background: rgba(64, 166, 255, 0.2);
  }
  .w-editing-notice {
    margin: 0.5em 0;
    padding: 0.5em 1em;
    border: 1px solid #e0c060;
    background: #fff8dc;
  }
  .w-required-tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-right: 14px;
    white-space: nowrap;
    cursor: pointer;
  }
  .editor-area {
    position: relative;

    &.loading {
      .loader {
        position: absolute;
        left: 0;
        right: 0;
        top: 0;
        z-index: 1;
      }
    }
  }
`

const StyledEditor = styled(Editor)<{ isFullscreen: boolean }>`
  border: 1px solid #ccc;
  ${p =>
    p.isFullscreen &&
    `
    width: 100vw;
    height: 100vh;
    position: fixed;
    top: 0;
    left: 0;
    `}
`

const ArticleEditor: React.FC<Props> = ({
  pageId,
  pathParams,
  isNew,
  useAdvancedEditor,
  onClose,
  previewTitleElement,
  previewBodyElement,
  previewStyleElements,
  requiredTags,
}) => {
  const [title, setTitle] = useState('')
  const presetTags = isNew ? splitTags(pathParams?.['tags'] ?? '') : []
  const [pickedTags, setPickedTags] = useState<string[]>(presetTags)
  const [extraTags, setExtraTags] = useState(presetTags.filter(tag => !requiredTags?.some(group => group.includes(tag))).join(' '))
  const askTags = Boolean(isNew && requiredTags && requiredTags.length > 0)
  const [pageFields, setPageFields] = useState<PageField[]>([])
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({})
  const [savedTags, setSavedTags] = useState<string[]>([])
  const newTags = () => {
    if (askTags) return Array.from(new Set([...pickedTags, ...splitTags(extraTags)]))
    return presetTags.length > 0 ? presetTags : undefined
  }
  const shownFields = pageFields.filter(field => pageFieldApplies(field, pageId, isNew ? (newTags() ?? []) : savedTags))
  const [source, setSource] = useState('')
  const [comment, setComment] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [savingSuccess, setSavingSuccess] = useState(false)
  const [error, setError] = useState('')
  const [fatalError, setFatalError] = useState(false)
  const [saved, setSaved] = useState(false)
  const [fullscreenEditor, setFullScreenEditor] = useState(false)
  const [formFields, setFormFields] = useState<ArticleFormField[]>()
  const [formErrors, setFormErrors] = useState<Record<string, string>>({})
  const [formValues, setFormValues] = useState<Record<string, string>>({})
  const [formChecked, setFormChecked] = useState(false)
  const [previewOriginalTitle, setPreviewOriginalTitle] = useState<string>()
  const [previewOriginalTitleDisplay, setPreviewOriginalTitleDisplay] = useState<string>()
  const [previewOriginalBody, setPreviewOriginalBody] = useState<string>()
  const [otherEditors, setOtherEditors] = useState<OtherEditor[]>([])
  const [askToEnter, setAskToEnter] = useState<OtherEditor[]>()
  const [entered, setEntered] = useState(false)
  const [mergedWith, setMergedWith] = useState<UserData[]>()
  const baseRevision = useRef<number>()
  const loadedTitle = useRef<string>()
  const lastActivity = useRef(Date.now())
  const changed = useRef(false)
  const [conflict, setConflict] = useState<EditConflictData>()
  const previewOriginalStyles = useRef<HTMLStyleElement[]>([])
  const previewStyles = useRef<HTMLStyleElement[]>([])

  const editorRef = useRef<any>(null)
  const monacoRef = useRef<any>(null)
  const conflictDecorations = useRef<any>(null)
  const activeHeads = useRef<ConflictHeads>()
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const toolbarTarget = () =>
    useAdvancedEditor ? monacoTarget(editorRef.current, monacoRef.current) : textareaTarget(textareaRef.current, onSourceChange)

  const monacoOptions: editor.IStandaloneEditorConstructionOptions = {
    wordWrap: 'on',
    readOnly: loading || saving,
  }

  useEffect(() => {
    setTitle(isNew ? (pathParams?.['title'] ?? guessTitle(pageId)) : '')
    setPreviewOriginalTitle(getElement(previewTitleElement)?.innerText)
    setPreviewOriginalTitleDisplay(getElement(previewTitleElement)?.style?.display)
    setPreviewOriginalBody(getElement(previewBodyElement)?.innerHTML)
    previewOriginalStyles.current = previewStyleElements?.() ?? []

    window.addEventListener('beforeunload', handleRefresh)

    fetchPageFields(pageId)
      .then(found => {
        setPageFields(found.fields)
        setSavedTags(found.tags)
        setFieldValues(Object.fromEntries(found.fields.map(field => [field.key, field.value])))
      })
      .catch(() => {})

    fetchArticleForm(pageId)
      .then(form => {
        if (form.fields.length > 0 && !form.broken) {
          setFormValues(formInitialValues(form.fields, form.values))
          setFormFields(form.fields)
        }
      })
      .catch(() => {})
      .finally(() => setFormChecked(true))

    if (!isNew) {
      setLoading(true)
      fetchArticle(pageId)
        .then(data => {
          setSource(data.source ?? '')
          setTitle(data.title ?? '')
          baseRevision.current = data.revision
          loadedTitle.current = data.title ?? ''
        })
        .catch(e => {
          setFatalError(true)
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setLoading(false)
        })
    }

    if (!isNew) {
      fetchEditors(pageId)
        .then(found => {
          if (found.length > 0) setAskToEnter(found)
          else setEntered(true)
        })
        .catch(() => setEntered(true))
    }

    return () => {
      window.removeEventListener('beforeunload', handleRefresh)
    }
  }, [])

  useEffect(() => {
    if (isNew || !entered) return
    let present = false
    const leave = () => leaveEditing(pageId)
    const active = () => {
      const wasIdle = Date.now() - lastActivity.current > idleLimit
      lastActivity.current = Date.now()
      if (wasIdle) ping()
    }
    const ping = () => {
      if (Date.now() - lastActivity.current > idleLimit) {
        if (present) leave()
        present = false
        return
      }
      present = true
      markEditing(pageId, changed.current)
        .then(setOtherEditors)
        .catch(() => {})
    }
    ping()
    const presence = window.setInterval(ping, 60000)
    window.addEventListener('pagehide', leave)
    window.addEventListener('keydown', active)
    window.addEventListener('pointerdown', active)

    return () => {
      window.clearInterval(presence)
      window.removeEventListener('pagehide', leave)
      window.removeEventListener('keydown', active)
      window.removeEventListener('pointerdown', active)
      leave()
    }
  }, [entered])

  const handleRefresh = useConstCallback(event => {
    if (!saved) {
      event.preventDefault()
      event.returnValue = ''
    }
  })

  const onEditorDidMount = useConstCallback((editor, monaco) => {
    editorRef.current = editor
    monacoRef.current = monaco

    editor.addAction({
      id: 'toggle-fullscreen',
      label: 'Toggle fullscreen',

      keybindings: [monaco.KeyCode.F11],

      precondition: null,
      keybindingContext: null,
      contextMenuGroupId: 'navigation',
      contextMenuOrder: 1.5,

      run: () => {
        setFullScreenEditor(prevFullScreenEditor => !prevFullScreenEditor)
      },
    })

    conflictDecorations.current = editor.createDecorationsCollection()
    const command = editor.addCommand(0, (_: unknown, start: number, choice: string) => {
      const heads = activeHeads.current
      const block = heads && findConflicts(editor.getModel().getValue(), heads).find(one => one.start === start)
      const target = monacoTarget(editor, monaco)
      if (block && target) resolveConflict(target, block, choice as any)
    })
    const lenses = monaco.languages.registerCodeLensProvider(editor.getModel().getLanguageId(), {
      provideCodeLenses: (model: any) => {
        const heads = activeHeads.current
        const blocks = model === editor.getModel() && heads ? findConflicts(model.getValue(), heads) : []
        return {
          lenses: blocks.flatMap(block =>
            conflictChoices.map(choice => ({
              range: new monaco.Range(block.start + 1, 1, block.start + 1, 1),
              command: { id: command, title: conflictChoiceLabel(choice), arguments: [block.start, choice] },
            })),
          ),
          dispose: () => {},
        }
      },
    })
    editor.onDidDispose(() => lenses.dispose())
  })

  useEffect(() => {
    activeHeads.current = conflict?.heads
    const monaco = monacoRef.current
    if (!conflictDecorations.current || !monaco) return
    const line = (from: number, to: number, className: string) => ({
      range: new monaco.Range(from + 1, 1, to + 1, 1),
      options: { isWholeLine: true, className },
    })
    conflictDecorations.current.set(
      conflict
        ? findConflicts(source, conflict.heads).flatMap(block => [
            line(block.start, block.start, 'w-conflict-head-mine'),
            ...(block.sep > block.start + 1 ? [line(block.start + 1, block.sep - 1, 'w-conflict-mine')] : []),
            line(block.sep, block.sep, 'w-conflict-sep'),
            ...(block.end > block.sep + 1 ? [line(block.sep + 1, block.end - 1, 'w-conflict-theirs')] : []),
            line(block.end, block.end, 'w-conflict-head-theirs'),
          ])
        : [],
    )
  }, [source, conflict])

  useEffect(() => {
    const bodyEl = getElement(previewBodyElement)
    if (!formFields || !bodyEl) return
    const display = bodyEl.style.display
    bodyEl.style.display = 'none'
    return () => {
      bodyEl.style.display = display
    }
  }, [formFields])

  const revealOffset = (offset: number) => {
    const editor = editorRef.current
    if (useAdvancedEditor && editor) editor.revealLineInCenter(editor.getModel().getPositionAt(offset).lineNumber)
  }

  const currentSource = () => (formFields ? buildArticleFormSource(pageId, formValues) : Promise.resolve(source))

  const onSubmit = useConstCallback(async () => {
    setSaving(true)
    setError('')
    setSavingSuccess(false)
    setFormErrors({})

    let built: string
    try {
      built = await currentSource()
    } catch (e) {
      setSaving(false)
      setFatalError(false)
      if (formFields && e.fields) {
        setFormErrors(e.fields)
        return
      }
      setError(e.error || t('common.server-unreachable'))
      return
    }

    const unresolved = conflict ? findConflicts(built, conflict.heads).length : 0
    const leftover = conflict ? leftoverMarkers(built, conflict.heads) : 0
    if (unresolved > 0 || leftover > 0) {
      setSaving(false)
      setFatalError(false)
      setError(unresolved > 0 ? t('articles.editor.conflict-unresolved', { count: unresolved }) : t('articles.editor.conflict-leftover'))
      return
    }

    const tags = newTags()
    if (askTags) {
      const missing = requiredTags!.filter(group => !group.some(tag => tags!.includes(tag)))
      if (missing.length > 0) {
        setSaving(false)
        setFatalError(false)
        setError(t('articles.editor.tags-missing', { groups: missing.map(group => `[${group.join(' / ')}]`).join(' ') }))
        return
      }
    }

    const input = {
      pageId: pageId,
      title: isNew || title !== loadedTitle.current ? title : undefined,
      source: built,
      comment: comment,
      parent: pathParams?.['parent'],
      tags,
      fields: shownFields.length > 0 ? Object.fromEntries(shownFields.map(field => [field.key, fieldValues[field.key] ?? ''])) : undefined,
      baseRevision: isNew ? undefined : baseRevision.current,
    }

    if (isNew) {
      createArticle(input)
        .then(() => {
          setSavingSuccess(true)
          setSaved(true)
          setTimeout(() => {
            setSavingSuccess(false)
            window.location.href = `/${pageId}`
          }, 1000)
        })
        .catch(e => {
          setSaved(false)
          setFatalError(false)
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setSaving(false)
        })
    } else {
      updateArticle(pageId, input)
        .then(resp => {
          setMergedWith(resp.mergedWith)
          setSavingSuccess(true)
          setSaved(true)
          setTimeout(
            () => {
              setSavingSuccess(false)
              window.scrollTo(window.scrollX, 0)
              if (pathParams?.['edit']) {
                window.location.href = `/${pageId}`
              } else {
                window.location.reload()
              }
            },
            resp.mergedWith ? 3000 : 1000,
          )
        })
        .catch(e => {
          setSavingSuccess(false)
          setFatalError(false)
          setSaved(false)
          if (e.status === 409 && Array.isArray(e.data?.conflict)) {
            if (formFields) {
              setError(t('articles.editor.conflict-form'))
              return
            }
            baseRevision.current = e.data.revision
            changed.current = true
            const theirs: UserData[] = e.data.theirs ?? []
            const marked = markConflicts(e.data.conflict, theirs)
            setSource(marked.text)
            setConflict({ theirs, revision: e.data.revision, heads: marked.heads })
            return
          }
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setSaving(false)
        })
    }
  })

  const dropPreviewStyles = () => {
    previewStyles.current.forEach(el => el.remove())
    previewStyles.current = []
  }

  const onPreview = useConstCallback(async () => {
    let built: string
    try {
      built = await currentSource()
    } catch (e) {
      setFatalError(false)
      setError(e.error || t('common.server-unreachable'))
      return
    }
    const data = {
      pageId: pageId,
      title: title,
      source: built,
      pathParams: pathParams,
    }

    makePreview(data).then(function (resp) {
      showPreviewMessage()
      const titleEl = getElement(previewTitleElement)
      if (titleEl) {
        titleEl.innerText = resp.title
        titleEl.style.display = ''
      }
      const bodyEl = getElement(previewBodyElement)
      if (bodyEl) {
        bodyEl.innerHTML = resp.content
      }
      if (previewStyleElements) {
        dropPreviewStyles()
        previewOriginalStyles.current.forEach(el => (el.disabled = true))
        previewStyles.current = resp.styles.map(css => {
          const el = document.createElement('style')
          el.textContent = css
          document.head.appendChild(el)
          return el
        })
      }
    })
  })

  const onCancel = useConstCallback(e => {
    if (e) {
      e.preventDefault()
      e.stopPropagation()
    }
    removeMessage()
    const titleEl = getElement(previewTitleElement)
    if (typeof previewOriginalTitle === 'string' && titleEl) {
      titleEl.innerText = previewOriginalTitle
    }
    if (typeof previewOriginalTitleDisplay === 'string' && titleEl) {
      titleEl.style.display = previewOriginalTitleDisplay
    }
    const bodyEl = getElement(previewBodyElement)
    if (typeof previewOriginalBody === 'string' && bodyEl) {
      bodyEl.innerHTML = previewOriginalBody
    }
    dropPreviewStyles()
    previewOriginalStyles.current.forEach(el => (el.disabled = false))
    if (onClose) onClose()
  })

  const onInputChange = useConstCallback(e => {
    const { name, value } = e.target
    if (name === 'title') {
      changed.current = true
      setTitle(value)
    } else if (name === 'comment') {
      setComment(value)
    }
  })

  const onSourceChange = useConstCallback((value: string) => {
    changed.current = true
    setSource(value || '')
  })

  const onFormChange = useConstCallback((name: string, value: string) => {
    changed.current = true
    setFormValues(prev => ({ ...prev, [name]: value }))
    setFormErrors(prev => {
      if (!(name in prev)) return prev
      const next = { ...prev }
      delete next[name]
      return next
    })
  })

  const onFormTitleChange = useConstCallback((value: string) => {
    changed.current = true
    setTitle(value)
  })

  const onCloseError = useConstCallback(() => {
    setError('')
    if (fatalError) {
      onCancel(null)
    }
  })

  return (
    <Styles>
      {saving && (
        <WikidotModal isLoading>
          <p>{t('articles.editor.saving')}</p>
        </WikidotModal>
      )}
      {savingSuccess && (
        <WikidotModal>
          <p>{t('articles.editor.saved')}</p>
          {mergedWith && (
            <p>
              <Trans id="articles.editor.merged">{{ users: <UserList users={mergedWith} /> }}</Trans>
            </p>
          )}
        </WikidotModal>
      )}
      {error && (
        <WikidotModal buttons={[{ title: t('articles.editor.error-dismiss'), onClick: onCloseError }]} isError>
          <p>
            <strong>{t('articles.editor.error-label')}</strong> {error}
          </p>
        </WikidotModal>
      )}
      {!formChecked && <Loader className="loader" />}
      {formChecked && !formFields && <h1>{isNew ? t('articles.editor.title-new') : t('articles.editor.title-edit')}</h1>}
      {askToEnter && (
        <WikidotModal
          buttons={[
            { title: t('articles.editor.cancel'), onClick: () => onCancel(null) },
            {
              title: t('articles.editor.enter'),
              type: 'primary',
              onClick: () => {
                setAskToEnter(undefined)
                setEntered(true)
              },
            },
          ]}
        >
          <EditorsNotice editors={askToEnter} />
        </WikidotModal>
      )}
      {otherEditors.length > 0 && (
        <div className="w-editing-notice">
          <EditorsNotice editors={otherEditors} />
        </div>
      )}
      <form id="edit-page-form" className={formFields ? 'data-form' : undefined} onSubmit={onSubmit} hidden={!formChecked}>
        <table className="form" style={{ margin: '0.5em auto 1em 0' }} hidden={!!formFields && shownFields.length === 0}>
          <tbody>
            {!formFields && (
              <tr>
                <td>{t('articles.editor.page-title-label')}</td>
                <td>
                  <input
                    id="edit-page-title"
                    value={title}
                    onChange={onInputChange}
                    name="title"
                    type="text"
                    size={35}
                    maxLength={128}
                    style={{ fontWeight: 'bold', fontSize: '130%' }}
                    disabled={loading || saving}
                  />
                </td>
              </tr>
            )}
            {shownFields.map(field => (
              <tr key={field.key} className="w-page-field">
                <td>{t('articles.editor.field-label', { label: field.label })}</td>
                <td>
                  <input
                    type="text"
                    value={fieldValues[field.key] ?? ''}
                    onChange={e => setFieldValues({ ...fieldValues, [field.key]: e.target.value })}
                    size={35}
                    maxLength={500}
                    disabled={loading || saving}
                  />
                </td>
              </tr>
            ))}
            {askTags &&
              requiredTags!.map((group, i) => (
                <tr key={i} className="w-required-tags">
                  <td>{i === 0 ? t('articles.editor.required-tags-label') : ''}</td>
                  <td>
                    {group.map(tag => (
                      <label key={tag} className="w-required-tag">
                        <input
                          type="checkbox"
                          checked={pickedTags.includes(tag)}
                          disabled={loading || saving}
                          onChange={e => setPickedTags(e.target.checked ? [...pickedTags, tag] : pickedTags.filter(one => one !== tag))}
                        />
                        {tag}
                      </label>
                    ))}
                  </td>
                </tr>
              ))}
            {askTags && (
              <tr>
                <td>{t('articles.editor.other-tags-label')}</td>
                <td>
                  <input
                    type="text"
                    value={extraTags}
                    onChange={e => setExtraTags(e.target.value)}
                    size={35}
                    disabled={loading || saving}
                    placeholder={t('articles.editor.other-tags-placeholder')}
                  />
                </td>
              </tr>
            )}
          </tbody>
        </table>
        {conflict && <EditConflict conflict={conflict} source={source} disabled={saving} target={toolbarTarget} reveal={revealOffset} />}
        {!formFields && <EditorToolbar target={toolbarTarget} disabled={loading || saving} />}
        <div className={`editor-area ${loading ? 'loading' : ''}`}>
          {formFields && (
            <ArticleFormFields
              fields={formFields}
              values={formValues}
              errors={formErrors}
              title={title}
              disabled={loading || saving}
              onChange={onFormChange}
              onTitleChange={onFormTitleChange}
            />
          )}
          {!formFields && !useAdvancedEditor && (
            <textarea
              id="edit-page-textarea"
              ref={textareaRef}
              value={source}
              onChange={e => onSourceChange(e.target.value)}
              name="source"
              rows={20}
              cols={60}
              style={{ width: '95%' }}
              disabled={loading || saving}
            />
          )}
          {!formFields && useAdvancedEditor && (
            <StyledEditor
              loading={t('articles.editor.loading')}
              height="350px"
              value={source}
              isFullscreen={fullscreenEditor}
              onChange={onSourceChange}
              onMount={onEditorDidMount}
              options={monacoOptions}
            />
          )}
          {!formFields && (
            <>
              <p>{t('articles.editor.comment-label')}</p>
              <textarea
                id="edit-page-comments"
                value={comment}
                onChange={onInputChange}
                name="comment"
                rows={3}
                cols={20}
                style={{ width: '35%' }}
                disabled={loading || saving}
              />
            </>
          )}
          {loading && <Loader className="loader" />}
        </div>
        <div className="buttons alignleft">
          <input
            id="edit-cancel-button"
            className="btn btn-danger"
            type="button"
            name="cancel"
            value={t('articles.editor.cancel')}
            onClick={onCancel}
            disabled={loading || saving}
          />
          {!formFields && (
            <input
              id="edit-preview-button"
              className="btn btn-primary"
              type="button"
              name="preview"
              value={t('articles.editor.preview')}
              onClick={onPreview}
              disabled={loading || saving}
            />
          )}
          <input
            id="edit-save-button"
            className="btn btn-primary"
            type="button"
            name="save"
            value={t('articles.editor.save')}
            onClick={onSubmit}
            disabled={loading || saving}
          />
        </div>
      </form>
    </Styles>
  )
}

export default ArticleEditor
