import React from 'react'
import { setLanguage } from '~util/i18n'
import { renderTo } from '~util/react-render-into'
import { showErrorModal, showInfoModal } from '~util/wikidot-modal'
import { makeButtons } from './articles/buttons'
import { makeCodeBlock } from './articles/codeblock'
import { makeDate } from './articles/date'
import { makeFootnote } from './articles/footnote'
import { makeInputState, keepInputState } from './articles/input-state'
import Chatroom from './chat/chatroom'
import Poll from './poll/poll'
import { makeLightbox } from './articles/lightbox'
import { makeListPages } from './articles/list-pages'
import { makeNewPageModule } from './articles/newpage'
import { makeStarsRateModule } from './articles/rate-stars'
import { makeUpDownRateModule } from './articles/rate-updown'
import { makeRefForm } from './articles/ref-form'
import { makeSiteChanges } from './articles/site-changes'
import { makeTopBar } from './articles/top-bar'
import { makeWantedPages } from './articles/wanted-pages'
import AdminSusUsers from './entrypoints/admin-sus-users'
import ForumNewPost from './entrypoints/forum-new-post'
import ForumNewThread from './entrypoints/forum-new-thread'
import ForumPostOptions from './entrypoints/forum-post-options'
import ForumThreadOptions from './entrypoints/forum-thread-options'
import { attachApiMessageListener } from './entrypoints/messages-api-interface'
import Page404 from './entrypoints/page-404'
import PageLoginStatus from './entrypoints/page-login-status'
import PageOptions from './entrypoints/page-options'
import { attachProfileActivity } from './entrypoints/profile-activity'
import SearchModule from './entrypoints/search'
import { attachUserActions } from './entrypoints/user-actions'
import PostLikes from './forum/post-likes'
import { makeRecentPosts } from './forum/recent-posts-pagination'
import { makeForumThread } from './forum/thread-pagination'
import ReactivePage from './reactive/router'
import { makePasswordToggle } from './util/password'

// The page already declares its language for the browser, so the bundle reads
// the same attribute instead of being told a second time.
setLanguage(document.documentElement.lang)

attachApiMessageListener()
keepInputState()
makeButtons()
makeLightbox()

// Posts also arrive after the first load, when a thread changes page or a reply
// is saved, so the like widget is mounted wherever one appears, once.
function makePostLikes(node: HTMLElement) {
  if ((node as any)._postLikes) return
  ;(node as any)._postLikes = true
  const props = { postId: Number(node.dataset.postId), liked: node.dataset.liked === 'true', count: Number(node.dataset.count) }
  node.innerHTML = ''
  renderTo(node, <PostLikes {...props} />)
}

// A link is refused when clicked, and anything else is the signup page itself,
// which says so as soon as it opens.
function makeSignupClosed() {
  document.querySelectorAll('.w-signup-closed').forEach((node: HTMLElement) => {
    const message = node.dataset.message!
    if (node.tagName !== 'A') {
      showErrorModal(message)
      return
    }
    node.addEventListener('click', e => {
      e.preventDefault()
      showErrorModal(message)
    })
  })
}

function makeSubmittedPopup() {
  document.querySelectorAll('.success-block[data-popup], .error-block[data-popup]').forEach((node: HTMLElement) => {
    const suffix = '/' + node.dataset.popup + '/' + (node.dataset.outcome || 'ok')
    const text = node.textContent!.trim()
    if (node.classList.contains('error-block')) showErrorModal(text)
    else showInfoModal(text)
    node.remove()
    const path = location.pathname.replace(/\/$/, '')
    if (path.endsWith(suffix)) {
      history.replaceState(history.state, '', (path.slice(0, -suffix.length) || '/') + location.search + location.hash)
    }
  })
}

window.addEventListener('DOMContentLoaded', () => {
  document.querySelectorAll('#create-new-page').forEach((node: HTMLElement) => renderTo(node, <Page404 {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('#page-options-container')
    .forEach((node: HTMLElement) =>
      renderTo(node, <PageOptions {...JSON.parse(node.dataset.config!)} pageInfo={node.querySelector('#page-info')?.innerHTML} />),
    )
  document.querySelectorAll('#login-status').forEach((node: HTMLElement) => renderTo(node, <PageLoginStatus {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-new-thread')
    .forEach((node: HTMLElement) => renderTo(node, <ForumNewThread {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-new-post')
    .forEach((node: HTMLElement) => renderTo(node, <ForumNewPost {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-thread-options')
    .forEach((node: HTMLElement) => renderTo(node, <ForumThreadOptions {...JSON.parse(node.dataset.config!)} />))

  makePasswordToggle()
  attachUserActions()
  attachProfileActivity()
  makeTopBar()
  makeSignupClosed()
  makeSubmittedPopup()
  document.querySelectorAll('form.w-application-form, form.w-membership-password, form.w-membership-quiz').forEach((form: HTMLFormElement) => {
    form.addEventListener('submit', () => {
      form.querySelectorAll('input[type=submit], button[type=submit]').forEach((button: HTMLInputElement) => (button.disabled = true))
    })
  })

  // add new things here!
  const processNode = (node: HTMLElement) => {
    try {
      if (!node.classList || node.classList.contains('w-fake-node')) return
      if (node.classList.contains('w-rate-module')) {
        makeUpDownRateModule(node)
      } else if (node.classList.contains('w-stars-rate-module')) {
        makeStarsRateModule(node)
      } else if (node.classList.contains('w-list-pages')) {
        makeListPages(node)
      } else if (node.classList.contains('w-wanted-pages')) {
        makeWantedPages(node)
      } else if (node.classList.contains('w-post-likes')) {
        makePostLikes(node)
      } else if (node.classList.contains('w-forum-post-options')) {
        renderTo(node, <ForumPostOptions {...JSON.parse(node.dataset.config!)} />)
      } else if (node.classList.contains('w-forum-thread')) {
        makeForumThread(node)
      } else if (node.classList.contains('w-forum-recent-posts')) {
        makeRecentPosts(node)
      } else if (node.classList.contains('w-site-changes')) {
        makeSiteChanges(node)
      } else if (node.classList.contains('odate') && node.dataset.timestamp) {
        makeDate(node)
      } else if (node.tagName === 'A' && node.classList.contains('footnoteref')) {
        makeFootnote(node)
      } else if (node.tagName === 'CODE' && node.parentElement?.parentElement?.classList.contains('code')) {
        makeCodeBlock(node)
      } else if (node.classList.contains('foldable-list-container')) {
        ;(window as any).WIKITM?.page?.fixers?.foldableLists?.(node.parentElement)
      } else if (node.classList.contains('w-ref-form')) {
        makeRefForm(node)
      } else if (node.classList.contains('w-newpage-module')) {
        makeNewPageModule(node)
      } else if (node.classList.contains('input-box')) {
        makeInputState(node)
      } else if (node.classList.contains('w-admin-sus-users')) {
        renderTo(node, <AdminSusUsers />)
      } else if (node.classList.contains('w-chatroom')) {
        renderTo(node, <Chatroom roomId={Number(node.dataset.roomId)} page={node.dataset.page || ''} />)
      } else if (node.classList.contains('w-poll')) {
        renderTo(
          node,
          <Poll
            name={node.dataset.name || ''}
            page={node.dataset.page || ''}
            options={JSON.parse(node.dataset.options || '[]')}
            questionHTML={node.querySelector('.w-poll-question')?.innerHTML || ''}
            preview={node.dataset.preview === 'true'}
            votersKept={node.dataset.votersKept === 'true'}
            rulesKept={node.dataset.rulesKept || ''}
          />,
        )
      } else if (node.classList.contains('w-search-module')) {
        renderTo(node, <SearchModule {...JSON.parse(node.dataset.config!)} />)
      }
    } catch (e) {
      console.error('Failed to process node', node, e)
    }
  }

  // enable collapsibles that loaded with HTML
  document.querySelectorAll('*').forEach((node: HTMLElement) => {
    if (node.nodeType === Node.ELEMENT_NODE) {
      processNode(node)
    }
  })

  const reactiveRoot: HTMLElement | null = document.querySelector('#reactive-root')
  if (reactiveRoot) {
    renderTo(reactiveRoot, <ReactivePage />)
  }

  // establish watcher. will be used later for things like TabView too
  const observer = new MutationObserver(mutationList => {
    mutationList.forEach(record => {
      if (record.type === 'childList') {
        record.addedNodes.forEach((node: HTMLElement) => {
          if (node.nodeType !== Node.ELEMENT_NODE) {
            return
          }
          processNode(node)
          node.querySelectorAll('*').forEach((subnode: HTMLElement) => {
            if (subnode.nodeType === Node.ELEMENT_NODE) {
              processNode(subnode)
            }
          })
        })
      } else if (record.type === 'attributes') {
        if (record.attributeName === 'class' && record.target) {
          processNode(record.target as HTMLElement)
        }
      }
    })
  })

  observer.observe(document.body, {
    childList: true,
    subtree: true,
  })
})
