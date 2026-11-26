import { t } from '~util/i18n'
import * as React from 'react'
import { Component } from 'react'
import styled from 'styled-components'
import { ArticleFile, deleteFile, fetchArticleFiles, renameFile, uploadFile } from '../api/files'
import Loader from '../util/loader'
import WikidotModal, { showErrorModal } from '../util/wikidot-modal'

interface Props {
  pageId: string
  onClose: () => void
  editable: boolean
}

interface UploadFileRecord {
  file: File
  name: string
  progress: number
  uploading: boolean
  error: string | null
  controller?: AbortController
}

interface State {
  loading: boolean
  files?: Array<ArticleFile>
  softLimit?: number
  hardLimit?: number
  softUsed?: number
  hardUsed?: number
  maxFile?: number
  siteQuota?: number
  siteUsed?: number
  error?: string
  uploadFiles: Array<UploadFileRecord>
  dragging?: boolean
  optionsIndex: number | null
  renameIndex: number | null
  renameName: string | null
}

const Styles = styled.div<{ loading?: boolean }>`
  min-height: 600px;

  .w-files-area.loading {
    position: relative;
    min-height: calc(32px + 16px + 16px);
    .loader {
      position: absolute;
      left: 0;
      right: 0;
      top: 0;
      z-index: 1;
    }
  }

  * {
    box-sizing: border-box;
  }

  .w-upload-files {
    margin-top: 32px;
    max-width: 600px;
    margin-left: auto;
    margin-right: auto;

    .w-upload-control {
      position: relative;
      border: 1px dashed #aab2bd;
      border-radius: 4px;
      padding: 20px 12px;
      background: #f7f8fa;
      color: #444;
      text-align: center;
      transition:
        border-color 0.15s,
        background-color 0.15s;

      &:hover,
      &.is-dragging {
        border-color: #3a6fd8;
        background: #eef3fd;
      }

      .w-upload-hint {
        display: block;
        font-size: 1.05em;
      }

      .w-upload-limit {
        display: block;
        margin-top: 4px;
        font-size: 0.9em;
        color: #777;
      }

      input[type='file'] {
        opacity: 0;
        z-index: 999;
        position: absolute;
        left: 0;
        right: 0;
        top: 0;
        bottom: 0;
        width: 100%;
        height: 100%;
        cursor: pointer;
      }
    }

    .w-upload-btn {
      display: inline-block;
      padding: 4px 8px;
      text-align: center;
    }

    .w-upload-all {
      margin-left: auto;
      margin-right: auto;
      max-width: 140px;
      display: block;
      margin-top: 16px;
    }

    .w-upload-rows {
      margin-top: 32px;
      .w-upload-row {
        padding: 8px 0;
        border-bottom: 1px dotted #ddd;
        &:last-of-type {
          border-bottom: 0;
        }
        .w-upload-info {
          display: flex;
          align-items: center;
          .w-upload-name {
            flex-basis: 40%;
            font-weight: bold;
            padding: 0 4px;
          }
          input.w-upload-name {
            box-sizing: border-box;
            min-width: 0;
            margin: 0 4px;
            font-weight: normal;
          }
          .w-upload-size,
          .w-upload-type {
            flex-basis: 20%;
            padding: 0 4px;
          }
          .w-upload-actions {
            margin-left: auto;
            display: flex;
            gap: 4px;
            flex-shrink: 0;
          }
        }
        .w-upload-progress {
          margin: 4px;
          margin-top: 8px;
          border: 2px solid #ddd;
          padding: 2px;
          border-radius: 999px;

          & > div {
            background: #000000;
            border-radius: 999px;
            height: 5px;
          }
        }
        .w-upload-progress-error {
          margin: 4px;
          margin-top: 8px;
          background: #fee;
          border: 1px dashed #f66;
          padding: 8px;
          color: #f33;
          font-weight: bold;
        }
      }
    }
  }
`

class ArticleFiles extends Component<Props, State> {
  constructor(props: Props) {
    super(props)
    this.state = {
      loading: false,
      uploadFiles: [],
      optionsIndex: null,
      renameIndex: null,
      renameName: null,
    }
  }

  componentDidMount() {
    this.loadFiles()
  }

  async loadFiles() {
    const { pageId } = this.props
    this.setState({ loading: true, error: undefined })
    try {
      const { files, softLimit, hardLimit, softUsed, hardUsed, maxFile, siteQuota, siteUsed } = await fetchArticleFiles(pageId)
      this.setState({
        loading: false,
        error: undefined,
        files,
        softLimit,
        hardLimit,
        softUsed,
        hardUsed,
        maxFile,
        siteQuota,
        siteUsed,
        optionsIndex: null,
        renameIndex: null,
      })
    } catch (e) {
      this.setState({ loading: false, error: e.error || t('common.server-unreachable') })
    }
  }

  onClose = (e?: React.UIEvent) => {
    if (e) {
      e.preventDefault()
      e.stopPropagation()
    }
    if (this.props.onClose) this.props.onClose()
  }

  onCloseError = () => {
    this.setState({ error: undefined })
    this.onClose()
  }

  formatSize(size: number) {
    const sizeKb = 1024
    const sizeMb = 1024 * 1024
    const sizeGb = 1024 * 1024 * 1024

    const roundTo2 = (value: number) => Math.round(value * 100) / 100

    if (size < sizeKb) {
      return t('articles.files.size-bytes', { size })
    }
    if (size < sizeMb) {
      return `${roundTo2(size / sizeKb)} KB`
    }
    if (size < sizeGb) {
      return `${roundTo2(size / sizeMb)} MB`
    }
    return `${roundTo2(size / sizeGb)} GB`
  }

  onFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const uploadFiles = [...this.state.uploadFiles]
    ;[...(e.target.files ?? [])].forEach(file => {
      uploadFiles.push({
        file,
        name: file.name,
        progress: 0,
        uploading: false,
        error: null,
      })
    })
    e.target.value = ''
    this.setState({ uploadFiles })
  }

  updateFile(file: UploadFileRecord, props: Partial<UploadFileRecord>) {
    this.state.uploadFiles.forEach(f => {
      if (file.file === f.file) {
        Object.assign(file, props)
      }
    })
    this.setState({ uploadFiles: this.state.uploadFiles })
  }

  removeUpload(file: UploadFileRecord) {
    this.setState({ uploadFiles: this.state.uploadFiles.filter(x => x.file !== file.file) })
  }

  onRemoveUpload = (e: React.UIEvent, file: UploadFileRecord) => {
    e.preventDefault()
    e.stopPropagation()
    file.controller?.abort()
    this.removeUpload(file)
  }

  async doUpload(file: UploadFileRecord) {
    const { pageId } = this.props
    const controller = new AbortController()
    file.controller = controller
    try {
      await uploadFile(
        pageId,
        file.file,
        file.name,
        (_, total, loaded) => {
          this.updateFile(file, { progress: loaded / total })
        },
        controller.signal,
      )
      // 文件上传成功
      const uploadFiles = this.state.uploadFiles.filter(x => x.file !== file.file)
      this.setState({ uploadFiles })
      this.loadFiles()
    } catch (e) {
      if (controller.signal.aborted) return
      const error = e.error || t('articles.files.upload-failed')
      this.updateFile(file, { error, uploading: false })
      showErrorModal(error)
    }
  }

  onUploadFile = (e: React.UIEvent | null, file: UploadFileRecord) => {
    if (e) {
      e.preventDefault()
      e.stopPropagation()
    }
    if (file.uploading) {
      return
    }
    if (!file.name.trim()) {
      const error = t('articles.files.upload-name-empty')
      this.updateFile(file, { error })
      showErrorModal(error)
      return
    }
    const { maxFile = 0 } = this.state
    if (maxFile > 0 && file.file.size > maxFile) {
      const error = t('articles.files.too-large', { limit: this.formatSize(maxFile) })
      this.updateFile(file, { error })
      showErrorModal(error)
      return
    }
    this.updateFile(file, { uploading: true, error: null })
    this.doUpload(file)
  }

  onUploadAll = (e: React.UIEvent) => {
    e.preventDefault()
    e.stopPropagation()
    this.state.uploadFiles.forEach(file => {
      if (!file.uploading) {
        this.onUploadFile(null, file)
      }
    })
  }

  renderUpload() {
    const { uploadFiles, dragging, maxFile = 0 } = this.state
    return (
      <>
        <div className="w-upload-files">
          <div className={`w-upload-control${dragging ? ' is-dragging' : ''}`}>
            <span className="w-upload-hint">{t('articles.files.drop-hint')}</span>
            {maxFile > 0 && <span className="w-upload-limit">{t('articles.files.drop-limit', { limit: this.formatSize(maxFile) })}</span>}
            <input
              type="file"
              onChange={e => {
                this.setState({ dragging: false })
                this.onFileChange(e)
              }}
              onDragEnter={() => this.setState({ dragging: true })}
              onDragLeave={() => this.setState({ dragging: false })}
              multiple
            />
          </div>
          {uploadFiles.length ? (
            <div className="w-upload-rows">
              {uploadFiles.map((file, i) => {
                return (
                  <div key={i} className="w-upload-row">
                    <div className="w-upload-info">
                      {file.uploading ? (
                        <span className="w-upload-name">{file.name}</span>
                      ) : (
                        <input
                          type="text"
                          className="w-upload-name"
                          value={file.name}
                          title={t('articles.files.upload-name')}
                          aria-label={t('articles.files.upload-name')}
                          onChange={e => this.updateFile(file, { name: e.target.value })}
                        />
                      )}
                      <span className="w-upload-type">{file.file.type}</span>
                      <span className="w-upload-size">{this.formatSize(file.file.size)}</span>
                      <span className="w-upload-actions">
                        {!file.uploading ? (
                          <a href="#" className="button" onClick={e => this.onUploadFile(e, file)}>
                            {t('articles.files.upload')}
                          </a>
                        ) : null}
                        <a href="#" className="button" onClick={e => this.onRemoveUpload(e, file)}>
                          {file.uploading ? t('articles.files.upload-cancel') : t('articles.files.upload-remove')}
                        </a>
                      </span>
                    </div>
                    {file.uploading ? (
                      <>
                        <div className="w-upload-progress">
                          <div style={{ width: `${file.progress * 100}%` }} />
                        </div>
                      </>
                    ) : null}
                    {file.error ? <div className="w-upload-progress-error">{t('articles.files.not-uploaded-label')} {file.error}</div> : null}
                  </div>
                )
              })}
              <a href="#" className="button w-upload-btn w-upload-all" onClick={this.onUploadAll}>
                {t('articles.files.upload-all')}
              </a>
            </div>
          ) : null}
        </div>
      </>
    )
  }

  onOptions = (e: React.UIEvent, i: number) => {
    e.preventDefault()
    e.stopPropagation()
    if (i === this.state.optionsIndex) {
      this.setState({ optionsIndex: null })
    } else {
      this.setState({ optionsIndex: i })
    }
  }

  onOptionsRename = async (e: React.UIEvent, i: number) => {
    const { pageId } = this.props
    e.preventDefault()
    e.stopPropagation()
    if (!this.state.files?.[i]) {
      return
    }
    this.setState({ renameIndex: i, renameName: this.state.files[i].name })
  }

  onOptionsDelete = async (e: React.UIEvent, i: number) => {
    const { pageId } = this.props
    e.preventDefault()
    e.stopPropagation()
    if (!this.state.files?.[i]) {
      return
    }
    const file = this.state.files[i]
    try {
      this.setState({ loading: true })
      await deleteFile(file.id)
      this.setState({ optionsIndex: null })
      this.loadFiles()
    } catch (e) {
      this.setState({ loading: false, error: e.error || t('articles.files.delete-failed') })
    }
  }

  onCancelRename = () => {
    this.setState({ renameIndex: null, renameName: null })
  }

  onRename = async () => {
    const { files, renameIndex, renameName } = this.state
    if (renameName === null || renameIndex === null || !files?.[renameIndex]) {
      return
    }
    try {
      this.setState({ loading: true })
      await renameFile(files[renameIndex].id, renameName)
      this.setState({ optionsIndex: null })
      this.loadFiles()
    } catch (e) {
      this.setState({ loading: false, error: e.error || t('articles.files.rename-failed') })
    }
  }

  onRenameChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    this.setState({ renameName: e.target.value })
  }

  render() {
    const { editable, pageId } = this.props
    const {
      error,
      loading,
      files,
      optionsIndex,
      hardLimit = 0,
      hardUsed = 0,
      softLimit = 0,
      softUsed = 0,
      maxFile = 0,
      siteQuota = 0,
      siteUsed = 0,
      renameIndex,
      renameName,
    } = this.state
    return (
      <Styles>
        {error && (
          <WikidotModal buttons={[{ title: t('articles.files.error-dismiss'), onClick: this.onCloseError }]} isError>
            <p>
              <strong>{t('articles.files.error-label')}</strong> {error}
            </p>
          </WikidotModal>
        )}
        {renameIndex != null && (
          <WikidotModal
            buttons={[
              { title: t('articles.files.rename-confirm'), onClick: this.onRename },
              { title: t('articles.files.rename-cancel'), onClick: this.onCancelRename },
            ]}
          >
            <h1>{t('articles.files.rename-title')}</h1>
            <div className="w-rename-modal">
              <table className="form">
                <tbody>
                  <tr>
                    <td>{t('articles.files.current-name-label')}</td>
                    <td>{files?.[renameIndex].name}</td>
                  </tr>
                  <tr>
                    <td>{t('articles.files.new-name-label')}</td>
                    <td>
                      <input type="text" value={renameName ?? ''} onChange={this.onRenameChange} />
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </WikidotModal>
        )}
        <a className="action-area-close btn btn-danger" href="#" onClick={this.onClose}>
          {t('articles.files.close')}
        </a>
        <h1>{t('articles.files.title')}</h1>
        <div className={`w-files-area ${loading ? 'loading' : ''}`}>
          {loading && <Loader className="loader" />}
          {!!files ? (
            <>
              <p>
                {t('articles.files.count-label')} {files.length}
                <br />
                {t('articles.files.total-size-label')} {this.formatSize(files.reduce((v, f) => v + f.size, 0))}
                {(softLimit > 0 || hardLimit > 0) && (
                  <>
                    <br />
                    {t('articles.files.site-usage-label')}
                    {softLimit > 0 && (
                      <>
                        {' '}
                        {this.formatSize(softUsed)} / {this.formatSize(softLimit)}
                      </>
                    )}
                    {hardLimit > 0 && (
                      <>
                        {` ${softLimit > 0 ? '(' : ''}`}
                        {this.formatSize(hardUsed)} / {this.formatSize(hardLimit)}
                        {`${softLimit > 0 ? ')' : ''}`}
                      </>
                    )}
                  </>
                )}
                {siteQuota > 0 && (
                  <>
                    <br />
                    {t('articles.files.site-quota-label')} {this.formatSize(siteUsed)} / {this.formatSize(siteQuota)}
                  </>
                )}
                {maxFile > 0 && (
                  <>
                    <br />
                    {t('articles.files.max-file-label')} {this.formatSize(maxFile)}
                  </>
                )}
              </p>
              <table className="table table-striped table-hover page-files">
                <thead>
                  <tr>
                    <th>{t('articles.files.column-name')}</th>
                    <th>{t('articles.files.column-type')}</th>
                    <th>{t('articles.files.column-size')}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {files.map((file, i) => {
                    return (
                      <React.Fragment key={i}>
                        <tr id={`file-row-${i}`}>
                          {/* BHL的CSS选择器针对id包含"file-row"的tr元素 */}
                          <td>
                            <a href={`/local--files/${pageId}/${encodeURIComponent(file.name)}`} target="_blank">
                              {file.name}
                            </a>
                          </td>
                          <td>{file.mimeType}</td>
                          <td>{this.formatSize(file.size)}</td>
                          <td>
                            <a className="btn btn-primary btn-sm btn-small" href="#" onClick={e => this.onOptions(e, i)}>
                              {t('articles.files.options')}
                            </a>
                          </td>
                        </tr>
                        {optionsIndex === i ? (
                          <tr className="highlight" id={`file-options-${i}`}>
                            {/* ID的用途同上 */}
                            <td />
                            <td />
                            <td />
                            <td colSpan={4} className="options">
                              <a className="btn btn-primary btn-sm btn-small" href="#" onClick={e => this.onOptionsRename(e, i)}>
                                {t('articles.files.rename')}
                              </a>
                              &nbsp;
                              <a className="btn btn-primary btn-sm btn-small" href="#" onClick={e => this.onOptionsDelete(e, i)}>
                                {t('articles.files.delete')}
                              </a>
                            </td>
                          </tr>
                        ) : null}
                      </React.Fragment>
                    )
                  })}
                </tbody>
              </table>
              {editable ? this.renderUpload() : null}
            </>
          ) : null}
        </div>
      </Styles>
    )
  }
}

export default ArticleFiles