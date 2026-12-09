import * as React from 'react'
import { makeRefForm } from './articles/ref-form'
import { makeTopBar } from './articles/top-bar'
import PageLoginStatus from './entrypoints/page-login-status'
import { setLanguage } from './util/i18n'
import { renderTo } from './util/react-render-into'

const FRAME_PATH = '/-/site-frame'

const HOST_STYLE = ':host { display: block; position: relative; z-index: 1000; }'

function isStyle(node: Node): boolean {
  return node instanceof HTMLStyleElement || (node instanceof HTMLLinkElement && node.rel === 'stylesheet')
}

function loaded(sheet: HTMLLinkElement): Promise<void> {
  return new Promise(resolve => {
    sheet.addEventListener('load', () => resolve(), { once: true })
    sheet.addEventListener('error', () => resolve(), { once: true })
  })
}

function shareFonts(root: ShadowRoot) {
  const rules: string[] = []
  for (const sheet of Array.from(root.styleSheets)) {
    let list: CSSRuleList
    try {
      list = sheet.cssRules
    } catch {
      continue
    }
    for (const rule of Array.from(list)) {
      if (rule instanceof CSSFontFaceRule) rules.push(rule.cssText)
    }
  }
  if (!rules.length) return
  const style = document.createElement('style')
  style.dataset.pwikitSiteHeader = ''
  style.textContent = rules.join('\n')
  document.head.appendChild(style)
}

async function fill(root: ShadowRoot, side: string | null) {
  const query = side ? `?side=${encodeURIComponent(side)}` : ''
  const response = await fetch(FRAME_PATH + query, { credentials: 'same-origin' })
  if (!response.ok) {
    const fallback = document.createElement('slot')
    fallback.name = 'fallback'
    root.prepend(fallback)
    return
  }
  setLanguage(response.headers.get('Content-Language') || document.documentElement.lang)

  const template = document.createElement('template')
  template.innerHTML = await response.text()

  const host = document.createElement('style')
  host.textContent = HOST_STYLE
  const body = document.createElement('body')
  body.id = 'html-body'
  const sheets: Node[] = [host]
  for (const node of Array.from(template.content.childNodes)) {
    if (isStyle(node)) sheets.push(node)
    else body.appendChild(node)
  }
  const ready = sheets.filter((node): node is HTMLLinkElement => node instanceof HTMLLinkElement).map(loaded)
  const after: Node[] = body.querySelector('slot') ? [] : [document.createElement('slot')]
  root.replaceChildren(...sheets, body, ...after)

  if (!document.getElementById('w-modals')) {
    const modals = document.createElement('div')
    modals.id = 'w-modals'
    document.body.appendChild(modals)
  }

  makeTopBar(root)
  root.querySelectorAll<HTMLElement>('.w-ref-form').forEach(makeRefForm)
  const status = root.querySelector<HTMLElement>('#login-status')
  if (status?.dataset.config) {
    renderTo(status, <PageLoginStatus {...JSON.parse(status.dataset.config)} />)
  }

  await Promise.all(ready)
  shareFonts(root)
}

class SiteFrame extends HTMLElement {
  connectedCallback() {
    if (this.shadowRoot) return
    const root = this.attachShadow({ mode: 'open' })
    root.appendChild(document.createElement('slot'))
    fill(root, this.getAttribute('side')).catch(e => console.error('Failed to load the site frame', e))
  }
}

if (!customElements.get('pwikit-site-frame')) {
  customElements.define('pwikit-site-frame', SiteFrame)
}
