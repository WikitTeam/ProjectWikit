import * as React from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { ArticleFormField } from '../api/articles'

interface Props {
  fields: ArticleFormField[]
  values: Record<string, string>
  errors?: Record<string, string>
  title: string
  disabled?: boolean
  onChange: (name: string, value: string) => void
  onTitleChange: (value: string) => void
}

const Styles = styled.table`
  :where(&) {
    width: 100%;
    border-collapse: collapse;
  }

  :where(&) :where(td) {
    vertical-align: top;
    padding: 0.3em 0.5em 0.3em 0;
  }

  :where(&) :where(td.form-labels) {
    width: 20%;
    padding-top: 0.4em;
    font-weight: bold;
  }

  :where(&) :where(input.form-control:not([size]), textarea.form-control:not([cols])) {
    width: 100%;
    box-sizing: border-box;
  }

  :where(&) :where(.form-radio) {
    display: inline-block;
    margin-right: 1em;
    white-space: nowrap;
  }

  :where(&) :where(.form-message:not(:empty)) {
    display: block;
    margin-top: 0.2em;
    font-size: 87%;
  }

  @media (max-width: 767px) {
    :where(&) :where(tr, td, td.form-labels) {
      display: block;
      width: auto;
    }
  }
`

export function isChecked(value?: string) {
  return ['1', 'true', 'yes', 'on'].includes((value ?? '').trim().toLowerCase())
}

export function formInitialValues(fields: ArticleFormField[], stored: Record<string, string>) {
  const values = { ...stored }
  for (const field of fields) {
    if (!(field.name in values)) {
      values[field.name] = field.default ?? ''
    }
  }
  return values
}

const hintText = (hint: string) => hint.replace(/\\#/g, '#') || undefined

const fieldClass = (name: string) => 'field-' + name.replace(/[^A-Za-z0-9_-]/g, '')

const ArticleFormFields: React.FC<Props> = ({ fields, values, errors, title, disabled, onChange, onTitleChange }) => {
  const control = (field: ArticleFormField, error: boolean) => {
    const mark = error ? ' form-error' : ''
    const value = values[field.name] ?? ''
    const id = `form-field-${field.name}`
    const name = `field-${field.name}`
    const set = (next: string) => onChange(field.name, next)
    const placeholder = hintText(field.hint)
    const size = field.width > 0 ? field.width : undefined
    switch (field.type) {
      case 'static':
        return <span className="form-static">{field.value}</span>
      case 'checkbox':
        return (
          <input
            id={id}
            name={name}
            className={`form-checkbox${mark}`}
            type="checkbox"
            checked={isChecked(value)}
            disabled={disabled}
            onChange={e => set(e.target.checked ? '1' : '0')}
          />
        )
      case 'select':
        if (field.options.length >= 2 && field.options.length <= 4) {
          return (
            <span className={`form-select${mark}`}>
              {field.options.map(option => (
                <label key={option.key} className="form-radio">
                  <input
                    type="radio"
                    name={name}
                    value={option.key}
                    checked={value === option.key}
                    disabled={disabled}
                    onChange={() => set(option.key)}
                  />{' '}
                  {option.label}
                </label>
              ))}
            </span>
          )
        }
        return (
          <select
            id={id}
            name={name}
            className={`form-select form-control${mark}`}
            value={value}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          >
            {!field.options.some(option => option.key === value) && <option value={value}>{value}</option>}
            {field.options.map(option => (
              <option key={option.key} value={option.key}>
                {option.label}
              </option>
            ))}
          </select>
        )
      case 'wiki':
        return (
          <textarea
            id={id}
            name={name}
            className={`form-wiki form-control${mark}`}
            value={value}
            rows={field.height > 0 ? field.height : 10}
            cols={size}
            placeholder={placeholder}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          />
        )
      case 'password':
        return (
          <input
            id={id}
            name={name}
            className={`form-password form-control${mark}`}
            type="password"
            value={value}
            size={size}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          />
        )
      case 'date':
        return (
          <input
            id={id}
            name={name}
            className={`form-date form-control${mark}`}
            type="date"
            value={value}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          />
        )
      case 'url':
        return (
          <input
            id={id}
            name={name}
            className={`form-url form-control${mark}`}
            type="text"
            value={value}
            size={size}
            placeholder={placeholder}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          />
        )
      default:
        if (field.height > 1) {
          return (
            <textarea
              id={id}
              name={name}
              className={`form-text form-control${mark}`}
              value={value}
              rows={field.height}
              cols={size}
              placeholder={placeholder}
              disabled={disabled}
              onChange={e => set(e.target.value)}
            />
          )
        }
        return (
          <input
            id={id}
            name={name}
            className={`form-text form-control${mark}`}
            type="text"
            value={value}
            size={size}
            placeholder={placeholder}
            disabled={disabled}
            onChange={e => set(e.target.value)}
          />
        )
    }
  }

  const value = (field: ArticleFormField) => {
    const Wrap = field.type === 'wiki' || field.type === 'static' ? 'div' : 'span'
    const error = errors?.[field.name]
    return (
      <Wrap key={field.name} className={`form-value ${fieldClass(field.name)}`}>
        {field.before && <span className="form-before">{field.before} </span>}
        {control(field, !!error)}
        {field.after && <span className="form-after"> {field.after}</span>}
        <span className="form-message">{error}</span>
      </Wrap>
    )
  }

  const rows: ArticleFormField[][] = []
  for (const field of fields) {
    if (field.type === 'hidden') continue
    if (field.join && rows.length > 0) rows[rows.length - 1].push(field)
    else rows.push([field])
  }

  return (
    <Styles className="form-table">
      <tbody>
        <tr className="form-row row-0 form-group">
          <td className="form-labels">
            <span className="form-label">{t('articles.editor.form-title-label')}</span>
          </td>
          <td className="form-values">
            <span className="form-value">
              <input
                id="edit-page-title"
                className="form-text form-control"
                name="title"
                type="text"
                maxLength={128}
                value={title}
                disabled={disabled}
                onChange={e => onTitleChange(e.target.value)}
              />
            </span>
          </td>
        </tr>
        {rows.map((row, i) => (
          <tr key={row[0].name} className={`form-row row-${i + 1} form-group${row.some(f => errors?.[f.name]) ? ' has-error' : ''}`}>
            <td className="form-labels">{row[0].label && <span className="form-label">{row[0].label}</span>}</td>
            <td className="form-values">
              {row.map((field, j) => (
                <React.Fragment key={field.name}>
                  {j > 0 && field.label && <span className="form-label"> {field.label} </span>}
                  {value(field)}
                </React.Fragment>
              ))}
            </td>
          </tr>
        ))}
      </tbody>
    </Styles>
  )
}

export default ArticleFormFields
