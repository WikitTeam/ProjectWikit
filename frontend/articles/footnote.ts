import { t } from '~util/i18n'
import { hovertipContainer, show, hide } from '~util/hovertip'
// Two posts on one page can each have a footnote-1, so the lookup starts at the
// reference and widens until it meets one.
function nearestById(from: HTMLElement, id: string): HTMLElement | null {
  const selector = `[id="${CSS.escape(id)}"]`
  for (let el = from.parentElement; el; el = el.parentElement) {
    const found = el.querySelector<HTMLElement>(selector)
    if (found) return found
  }
  return null
}

let openRef: HTMLElement | null = null
let closeOpen = () => {}
let touchBound = false

function bindTouch() {
  if (touchBound) return
  touchBound = true
  document.addEventListener('pointerdown', e => {
    if (e.pointerType !== 'touch' || !openRef) return
    const target = e.target as Node
    const tip = document.querySelector('.hovertip.w-footnote-hovertip')
    if (openRef.contains(target) || tip?.contains(target)) return
    closeOpen()
  })
  document.addEventListener(
    'click',
    e => {
      const ref = (e.target as Element | null)?.closest?.('a.footnoteref') as any
      if (ref?._footnoteTap?.(e)) {
        e.preventDefault()
        e.stopPropagation()
      }
    },
    true,
  )
}

export function makeFootnote(node: HTMLElement) {
  // hack: mark node as already processed because it was
  if ((node as any)._footnote) {
    return
  }
  ;(node as any)._footnote = true
  // end hack

  const el = nearestById(node, node.id.replace(/^footnoteref-(\d+)(?:-\d+)?$/, 'footnote-$1'))

  if (!el) {
    return
  }

  const footnoteContainer = hovertipContainer()

  let footnoteHovertip: HTMLElement | null = footnoteContainer.querySelector('.hovertip.w-footnote-hovertip')
  if (!footnoteHovertip) {
    footnoteHovertip = document.createElement('div')
    footnoteHovertip.setAttribute('class', 'hovertip w-footnote-hovertip')
    Object.assign(footnoteHovertip.style, {
      width: 'auto',
      backgroundColor: 'white',
      position: 'fixed',
      display: 'none',
    })
    footnoteHovertip.innerHTML =
      `<div class="content"><div class="footnote"><div class="f-heading"></div><div class="f-content"></div><div class="f-footer">${t('articles.footnote.hint')}</div></div></div>`
    footnoteContainer.appendChild(footnoteHovertip)
  }

  const footnoteHeading: HTMLElement = footnoteHovertip.querySelector('.f-heading')!
  const footnoteContent: HTMLElement = footnoteHovertip.querySelector('.f-content')!

  const shouldBeHeading = t('articles.footnote.heading', { number: (node.textContent ?? '').trim() })
  const shouldBeContent: HTMLElement = el.cloneNode(true) as HTMLElement

  // drop the initial link and dot from shouldBeContent
  const linkToRemove = shouldBeContent.querySelector('a')
  if (linkToRemove?.parentNode) {
    linkToRemove.parentNode.removeChild(linkToRemove)
  }

  // find first text node with the dot and remove the dot
  const textNodeToProcess = document.createNodeIterator(shouldBeContent, NodeFilter.SHOW_TEXT).nextNode()
  if (textNodeToProcess) {
    textNodeToProcess.nodeValue = (textNodeToProcess.nodeValue ?? '').substring(2)
  }

  const enableAndPosition = (x: number, y: number) => {
    show(footnoteHovertip)
    footnoteHeading.textContent = shouldBeHeading
    footnoteContent.innerHTML = shouldBeContent.innerHTML
    position(x, y)
  }

  const position = (x: number, y: number) => {
    // add explicit max width
    const maxWidth = document.getElementById('content-wrap')!.getBoundingClientRect().width

    footnoteHovertip.style.maxWidth = `min(100vw, ${maxWidth}px)`
    footnoteHovertip.style.left = '0'
    footnoteHovertip.style.top = '0'
    const r = footnoteHovertip.getBoundingClientRect()
    const centeredX = x - r.width / 2 + 4
    if (centeredX + r.width > window.innerWidth) {
      x = Math.max(0, window.innerWidth - r.width)
    } else if (centeredX < 0) {
      x = 0
    } else {
      x = centeredX
    }
    if (y + r.height + 8 > window.innerHeight && y - 8 > r.height) {
      y = Math.max(0, y - r.height - 8)
    } else {
      y += 8
    }
    footnoteHovertip.style.left = `${x}px`
    footnoteHovertip.style.top = `${y}px`
  }

  const disable = () => {
    hide(footnoteHovertip)
    footnoteHeading.textContent = ''
    footnoteContent.innerHTML = ''
    if (openRef === node) openRef = null
  }

  let touched = false
  node.addEventListener('pointerdown', e => {
    touched = e.pointerType === 'touch'
  })

  node.addEventListener('pointerover', e => {
    if (e.pointerType !== 'touch') enableAndPosition(e.clientX, e.clientY)
  })

  node.addEventListener('pointerout', e => {
    if (e.pointerType !== 'touch') disable()
  })

  node.addEventListener('pointermove', e => {
    if (e.pointerType !== 'touch') position(e.clientX, e.clientY)
  })

  ;(node as any)._footnoteTap = (e: MouseEvent) => {
    if (!touched) return false
    if (openRef === node) {
      disable()
      return false
    }
    closeOpen()
    enableAndPosition(e.clientX, e.clientY)
    openRef = node
    closeOpen = disable
    return true
  }
  bindTouch()
}
