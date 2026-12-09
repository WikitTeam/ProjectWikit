import * as React from 'react'
import { useState } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import Trans from '~util/trans'
import { UserData } from '../api/user'
import { EditorTarget } from '../components/editor-toolbar'
import UserView from '../util/user-view'

export type ConflictChunk = { lines: string[] } | { mine: string[]; theirs: string[]; by?: UserData[] }

export interface ConflictHeads {
  mine: string
  theirs: string[]
}

export interface EditConflictData {
  theirs: UserData[]
  revision: number
  heads: ConflictHeads
}

export interface ConflictBlock {
  start: number
  sep: number
  end: number
}

export type ConflictChoice = 'mine' | 'theirs' | 'both'

export const conflictChoices: ConflictChoice[] = ['mine', 'theirs', 'both']

export function conflictChoiceLabel(choice: ConflictChoice) {
  switch (choice) {
    case 'mine':
      return t('articles.editor.conflict-use-mine')
    case 'theirs':
      return t('articles.editor.conflict-use-theirs')
    case 'both':
      return t('articles.editor.conflict-both')
  }
}

export const UserList: React.FC<{ users: UserData[] }> = ({ users }) => (
  <>
    {users.map((user, i) => (
      <React.Fragment key={user.id ?? i}>
        {i > 0 && t('articles.editor.names-separator')}
        <UserView data={user} />
      </React.Fragment>
    ))}
  </>
)

function theirsHead(users: UserData[]) {
  const names = users.map(user => user.name).join(t('articles.editor.names-separator'))
  return '>>>>>>> ' + (names ? t('articles.editor.conflict-theirs', { name: names }) : t('articles.editor.conflict-theirs-anonymous'))
}

export function markConflicts(chunks: ConflictChunk[], theirs: UserData[]): { text: string; heads: ConflictHeads } {
  const heads: ConflictHeads = { mine: '<<<<<<< ' + t('articles.editor.conflict-mine'), theirs: [] }
  const lines: string[] = []
  for (const chunk of chunks) {
    if ('lines' in chunk) {
      lines.push(...chunk.lines)
    } else {
      const head = theirsHead(chunk.by && chunk.by.length > 0 ? chunk.by : theirs)
      if (!heads.theirs.includes(head)) heads.theirs.push(head)
      lines.push(heads.mine, ...chunk.mine, '=======', ...chunk.theirs, head)
    }
  }
  return { text: lines.join('\n'), heads }
}

export function findConflicts(text: string, heads: ConflictHeads): ConflictBlock[] {
  const found: ConflictBlock[] = []
  let start = -1
  let sep = -1
  text.split('\n').forEach((line, i) => {
    if (line === heads.mine) {
      start = i
      sep = -1
    } else if (start >= 0 && sep < 0 && line === '=======') {
      sep = i
    } else if (start >= 0 && sep >= 0 && heads.theirs.includes(line)) {
      found.push({ start, sep, end: i })
      start = -1
      sep = -1
    }
  })
  return found
}

export function leftoverMarkers(text: string, heads: ConflictHeads): number {
  return text.split('\n').filter(line => line === heads.mine || heads.theirs.includes(line)).length
}

function lineOffsets(text: string): number[] {
  const offsets = [0]
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '\n') offsets.push(i + 1)
  }
  return offsets
}

export function blockRange(text: string, block: ConflictBlock): [number, number] {
  const offsets = lineOffsets(text)
  const to = block.end + 1 < offsets.length ? offsets[block.end + 1] - 1 : text.length
  return [offsets[block.start], to]
}

export function resolveConflict(target: EditorTarget, block: ConflictBlock, choice: ConflictChoice) {
  const text = target.value()
  const lines = text.split('\n')
  const mine = lines.slice(block.start + 1, block.sep)
  const theirs = lines.slice(block.sep + 1, block.end)
  const kept = choice === 'mine' ? mine : choice === 'theirs' ? theirs : [...mine, ...theirs]
  let [from, to] = blockRange(text, block)
  if (kept.length === 0) {
    if (to < text.length) to += 1
    else if (from > 0) from -= 1
    target.replace(from, to, '', from, from)
    return
  }
  const replacement = kept.join('\n')
  target.replace(from, to, replacement, from, from + replacement.length)
}

interface Props {
  conflict: EditConflictData
  source: string
  disabled?: boolean
  target: () => EditorTarget | null
  reveal: (offset: number) => void
}

const Styles = styled.div`
  margin: 0.5em 0;
  padding: 0.5em 1em;
  border: 1px solid #e0c060;
  background: #fff8dc;

  p {
    margin: 0 0 0.4em;
  }
  .w-conflict-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .w-conflict-position {
    margin-right: 0.5em;
    font-weight: bold;
  }
  .w-conflict-gap {
    width: 1em;
  }
`

const EditConflict: React.FC<Props> = ({ conflict, source, disabled, target, reveal }) => {
  const [current, setCurrent] = useState(0)
  const blocks = findConflicts(source, conflict.heads)
  const index = Math.min(current, blocks.length - 1)

  if (blocks.length === 0) return null

  const go = (to: number) => {
    const where = target()
    if (!where) return
    const [from, end] = blockRange(where.value(), blocks[to])
    setCurrent(to)
    where.replace(from, from, '', from, end)
    reveal(from)
  }

  const resolve = (choice: ConflictChoice) => {
    const where = target()
    if (!where) return
    resolveConflict(where, blocks[index], choice)
  }

  return (
    <Styles>
      <p>
        {conflict.theirs.length > 0 ? (
          <Trans id="articles.editor.conflict-intro" values={{ revision: conflict.revision }}>
            {{ users: <UserList users={conflict.theirs} /> }}
          </Trans>
        ) : (
          t('articles.editor.conflict-intro-anonymous', { revision: conflict.revision })
        )}
      </p>
      <div className="w-conflict-actions">
        <span className="w-conflict-position">{t('articles.editor.conflict-position', { n: index + 1, count: blocks.length })}</span>
        <input
          id="edit-conflict-prev-button"
          type="button"
          className="btn btn-primary"
          value={t('articles.editor.conflict-prev')}
          disabled={disabled || index === 0}
          onClick={() => go(index - 1)}
        />
        <input
          id="edit-conflict-next-button"
          type="button"
          className="btn btn-primary"
          value={t('articles.editor.conflict-next')}
          disabled={disabled || index === blocks.length - 1}
          onClick={() => go(index + 1)}
        />
        <span className="w-conflict-gap" />
        {conflictChoices.map(choice => (
          <input
            key={choice}
            id={`edit-conflict-${choice}-button`}
            type="button"
            className="btn btn-primary"
            value={conflictChoiceLabel(choice)}
            disabled={disabled}
            onClick={() => resolve(choice)}
          />
        ))}
      </div>
    </Styles>
  )
}

export default EditConflict
