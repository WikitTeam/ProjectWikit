import * as React from 'react'
import { StyleSheetManager } from 'styled-components'
import { makeRefForm } from './articles/ref-form'
import { makeTopBar } from './articles/top-bar'
import Chatroom from './chat/chatroom'
import PageLoginStatus from './entrypoints/page-login-status'
import { setLanguage } from './util/i18n'
import { renderTo } from './util/react-render-into'

const FRAME_PATH = '/-/site-frame'

const TARGET_ATTR = 'data-pwikit-target'

const LEAVING_ATTR = 'data-pwikit-leaving'

function longestTransition(node: Element): number {
  const style = getComputedStyle(node)
  const seconds = (list: string) => list.split(',').map(part => parseFloat(part) || 0)
  const durations = seconds(style.transitionDuration)
  const delays = seconds(style.transitionDelay)
  return Math.max(0, ...durations.map((d, i) => d + (delays[i % delays.length] ?? 0))) * 1000
}

function leave(node: Element) {
  const wait = longestTransition(node)
  if (!wait) return
  node.setAttribute(LEAVING_ATTR, '')
  window.setTimeout(() => node.removeAttribute(LEAVING_ATTR), wait + 50)
}

function isStyle(node: Node): boolean {
  return node instanceof HTMLStyleElement || (node instanceof HTMLLinkElement && node.rel === 'stylesheet')
}

function loaded(sheet: HTMLLinkElement): Promise<void> {
  return new Promise(resolve => {
    sheet.addEventListener('load', () => resolve(), { once: true })
    sheet.addEventListener('error', () => resolve(), { once: true })
  })
}

interface FoundRule {
  rule: CSSRule
  base: string
  media: string[]
}

function absolute(text: string, base: string): string {
  return text.replace(/url\(\s*(['"]?)([^'")]+)\1\s*\)/g, (whole, _quote, url: string) => {
    try {
      return `url("${new URL(url, base).href}")`
    } catch {
      return whole
    }
  })
}

async function fetchedRules(href: string, out: FoundRule[], media: string[], seen: Set<string>) {
  if (seen.has(href)) return
  seen.add(href)
  let text: string
  try {
    const response = await fetch(href)
    if (!response.ok) return
    text = await response.text()
  } catch {
    return
  }
  for (const match of Array.from(text.matchAll(/@import\s+(?:url\(\s*)?['"]?([^'")\s;]+)/g))) {
    await fetchedRules(new URL(match[1], href).href, out, media, seen)
  }
  const sheet = new CSSStyleSheet()
  try {
    sheet.replaceSync(text.replace(/@import[^;]*;/g, ''))
  } catch {
    return
  }
  await walkRules(sheet.cssRules, href, out, media, seen)
}

async function walkRules(list: CSSRuleList, base: string, out: FoundRule[], media: string[], seen: Set<string>) {
  for (const rule of Array.from(list)) {
    if (rule instanceof CSSImportRule) {
      const href = new URL(rule.href, base).href
      const inner = rule.styleSheet
      let rules: CSSRuleList | null = null
      try {
        rules = inner ? inner.cssRules : null
      } catch {
        rules = null
      }
      if (rules) await walkRules(rules, href, out, media, seen)
      else await fetchedRules(href, out, media, seen)
    } else if (rule instanceof CSSMediaRule) {
      await walkRules(rule.cssRules, base, out, [...media, rule.conditionText], seen)
    } else {
      out.push({ rule, base, media })
    }
  }
}

async function frameRules(root: ShadowRoot): Promise<FoundRule[]> {
  const out: FoundRule[] = []
  const seen = new Set<string>()
  for (const sheet of Array.from(root.styleSheets)) {
    const base = sheet.href || location.href
    let list: CSSRuleList | null = null
    try {
      list = sheet.cssRules
    } catch {
      list = null
    }
    if (list) await walkRules(list, base, out, [], seen)
    else if (sheet.href) await fetchedRules(sheet.href, out, [], seen)
  }
  return out
}

function inMedia(text: string, media: string[]): string {
  return media.reduceRight((inner, condition) => `@media ${condition} { ${inner} }`, text)
}

function shareFonts(found: FoundRule[]) {
  const rules = found
    .filter(f => f.rule instanceof CSSFontFaceRule)
    .map(f => inMedia(absolute(f.rule.cssText, f.base), f.media))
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

  const body = document.createElement('body')
  body.id = 'html-body'
  const sheets: Node[] = []
  for (const node of Array.from(template.content.childNodes)) {
    if (isStyle(node)) sheets.push(node)
    else body.appendChild(node)
  }
  const ready = sheets.filter((node): node is HTMLLinkElement => node instanceof HTMLLinkElement).map(loaded)
  const after: Node[] = body.querySelector('slot') ? [] : [document.createElement('slot')]
  root.prepend(...sheets)
  await Promise.all(ready)
  Array.from(root.children).forEach(child => child instanceof HTMLSlotElement && child.remove())
  root.append(body, ...after)
  await finish(root)
}

async function adopt(root: ShadowRoot, holder: HTMLElement) {
  setLanguage(holder.dataset.lang || document.documentElement.lang)
  const body = document.createElement('body')
  body.id = 'html-body'
  body.append(...Array.from(holder.childNodes))
  holder.replaceWith(body)
  await finish(root)
}

async function finish(root: ShadowRoot) {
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
  root.querySelectorAll<HTMLElement>('.w-chatroom').forEach(node => {
    renderTo(
      node,
      <StyleSheetManager target={root}>
        <Chatroom roomId={Number(node.dataset.roomId)} page={node.dataset.page || ''} />
      </StyleSheetManager>,
    )
  })

  const found = await frameRules(root)
  shareFonts(found)
  followTarget(root, found)
}

function followTarget(root: ShadowRoot, found: FoundRule[]) {
  const rules = found
    .filter(f => f.rule instanceof CSSStyleRule && f.rule.selectorText.includes(':target'))
    .map(f => inMedia(absolute(f.rule.cssText, f.base).replace(/:target\b/g, `[${TARGET_ATTR}]`), f.media))
  if (!rules.length) return
  const style = document.createElement('style')
  style.textContent = rules.join('\n')
  root.appendChild(style)

  const mark = (id: string) => {
    root.querySelectorAll(`[${TARGET_ATTR}]`).forEach(node => {
      node.removeAttribute(TARGET_ATTR)
      if (node.id !== id) leave(node)
    })
    if (id) root.getElementById(id)?.setAttribute(TARGET_ATTR, '')
  }
  window.addEventListener('hashchange', () => mark(decodeURIComponent(location.hash.slice(1))))
  root.addEventListener('click', e => {
    const origin = e.composedPath()[0]
    if (!(origin instanceof Element)) return
    if (origin.closest('.close-menu')) {
      mark('')
      return
    }
    const href = origin.closest('a')?.getAttribute('href')
    if (href?.startsWith('#') && href.length > 1) mark(decodeURIComponent(href.slice(1)))
  })
  mark(decodeURIComponent(location.hash.slice(1)))
}

const started = new WeakSet<Element>()

class SiteFrame extends HTMLElement {
  connectedCallback() {
    if (started.has(this)) return
    started.add(this)
    const holder = this.shadowRoot?.querySelector<HTMLElement>('div#html-body')
    if (holder) {
      adopt(this.shadowRoot!, holder).catch(e => console.error('Failed to load the site frame', e))
      return
    }
    if (this.shadowRoot) return
    const root = this.attachShadow({ mode: 'open' })
    root.appendChild(document.createElement('slot'))
    fill(root, this.getAttribute('side')).catch(e => console.error('Failed to load the site frame', e))
  }
}

if (!customElements.get('pwikit-site-frame')) {
  customElements.define('pwikit-site-frame', SiteFrame)
}
