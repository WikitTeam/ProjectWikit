import hljs from 'highlight.js'

export function makeCodeBlock(node: HTMLElement) {
  // hack: mark node as already processed because it was
  if ((node as any)._blockcode) {
    return
  }
  ;(node as any)._blockcode = true
  // end hack

  const language = node.closest('div.code')?.className.match(/\blanguage-([\w+#-]+)/)?.[1]
  if (!language || !hljs.getLanguage(language)) return
  node.classList.add(`language-${language}`)
  hljs.highlightElement(node)
}
