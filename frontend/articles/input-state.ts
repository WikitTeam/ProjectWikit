type Field = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement

const PREFIX = 'pwikit-input:'
const FIELDS = '.input-box input, .input-box textarea, .input-box select'

function read(name: string): string | null {
  try {
    return localStorage.getItem(PREFIX + name)
  } catch {
    return null
  }
}

function write(name: string, value: string) {
  try {
    localStorage.setItem(PREFIX + name, value)
  } catch {}
}

function valueOf(field: Field): string {
  if (field instanceof HTMLInputElement && field.type === 'checkbox') return field.checked ? '1' : '0'
  return field.value
}

function apply(field: Field, value: string) {
  if (field instanceof HTMLInputElement && field.type === 'checkbox') field.checked = value === '1'
  else field.value = value
}

function restoreField(field: Field) {
  if (!field.name || (field as any)._inputState) return
  ;(field as any)._inputState = true
  const saved = read(field.name)
  if (saved !== null) apply(field, saved)
}

function restore(root: Element | Document) {
  if (root instanceof Element && root.matches(FIELDS)) restoreField(root as Field)
  root.querySelectorAll<Field>(FIELDS).forEach(restoreField)
}

function save(e: Event) {
  const field = e.target as Field
  if (!field.name || !field.closest?.('.input-box')) return
  const value = valueOf(field)
  write(field.name, value)
  document.querySelectorAll<Field>(FIELDS).forEach(other => {
    if (other !== field && other.name === field.name) apply(other, value)
  })
}

export function keepInputState() {
  const observer = new MutationObserver(records => {
    records.forEach(record => record.addedNodes.forEach(node => node instanceof Element && restore(node)))
  })
  observer.observe(document.documentElement, { childList: true, subtree: true })
  window.addEventListener('DOMContentLoaded', () => {
    observer.disconnect()
    restore(document)
  })
  document.addEventListener('change', save)
  document.addEventListener('input', save)
}

export function makeInputState(node: HTMLElement) {
  restore(node)
}
