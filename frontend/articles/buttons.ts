import { t } from '~util/i18n'
import { fetchArticle, updateArticle } from '../api/articles'
import { showErrorModal } from '../util/wikidot-modal'

function currentPageId(): string | null {
  const node = document.getElementById('page-options-container') as HTMLElement | null
  if (!node || !node.dataset.config) return null
  try {
    return JSON.parse(node.dataset.config).pageId ?? null
  } catch {
    return null
  }
}

function applyOperations(tags: Array<string>, operations: string): Array<string> {
  const next = new Set(tags)
  for (const operation of operations.split(/\s+/).filter(Boolean)) {
    if (operation.startsWith('-')) {
      next.delete(operation.slice(1))
    } else {
      next.add(operation.replace(/^\+/, ''))
    }
  }
  return Array.from(next)
}

async function setTags(event: Event, operations: string) {
  event.preventDefault()
  const pageId = currentPageId()
  if (!pageId) return

  try {
    // The tags come back from the server rather than off the page, so a tag
    // block that did not render cannot turn one click into a wipe.
    const article = await fetchArticle(pageId)
    await updateArticle(pageId, { pageId, tags: applyOperations(article.tags ?? [], operations) })
  } catch (e) {
    showErrorModal(e.error || t('common.server-unreachable'))
    return
  }
  window.location.reload()
}

function edit(event: Event) {
  event.preventDefault()
  const button = document.getElementById('edit-button')
  if (button) {
    button.click()
    return
  }
  // A page that does not exist yet has no options bar to click through, so the
  // button opens the create editor the same way the 404 body does.
  ;(window as any)._openNewEditor?.()
}

// Most page tools sit behind the options toggle, so a button whose target is
// folded away opens the row first and clicks once it has rendered.
function option(id: string) {
  return (event: Event) => {
    event.preventDefault()
    const target = document.getElementById(id)
    if (target) {
      target.click()
      return
    }
    document.getElementById('more-options-button')?.click()
    window.setTimeout(() => document.getElementById(id)?.click())
  }
}

const files = option('files-button')

function toggleComments(event: Event, show: boolean) {
  event.preventDefault()
  const container = document.getElementById('thread-container')
  const options = document.getElementById('comments-options-hidden')
  if (container) container.style.display = show ? '' : 'none'
  if (options) options.style.display = show ? 'none' : ''
}

const comments = (event: Event) => toggleComments(event, true)
const hideComments = (event: Event) => toggleComments(event, false)

// The markup calls these by name from an inline onclick, because themes reach
// their buttons through [onclick*="..."] and a listener would leave no match.
export function makeButtons() {
  const wikitm = ((window as any).WIKITM ??= {})
  wikitm.page ??= {}
  Object.assign((wikitm.page.listeners ??= {}), {
    editClick: edit,
    append: edit,
    historyClick: option('history-button'),
    filesClick: files,
    editTags: option('tags-button'),
    viewSourceClick: option('view-source-button'),
    backlinksClick: option('backlinks-button'),
    deletePage: option('delete-button'),
    renamePage: option('rename-move-button'),
    parentClick: option('parent-page-button'),
    blockClick: option('page-block-button'),
    updateTagsByButton: setTags,
  })
  ;(window as any).pwikit = { ...((window as any).pwikit || {}), files, comments, hideComments }
}
