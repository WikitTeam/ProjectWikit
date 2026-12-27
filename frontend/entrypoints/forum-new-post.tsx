import * as React from 'react'
import { useState } from 'react'
import { t } from '~util/i18n'
import { createForumPost, ForumNewPostRequest } from '../api/forum'
import { UserData } from '../api/user'
import ForumPostEditor, { ForumPostPreviewData, ForumPostSubmissionData } from '../forum/forum-post-editor'
import ForumPostPreview from '../forum/forum-post-preview'
import useConstCallback from '../util/const-callback'

interface Props {
  user: UserData
  threadId: number | null
  threadName: string
  articleId?: number
  comments?: boolean
  preferences?: { [key: string]: any }
}

const ForumNewPost: React.FC<Props> = ({ user, threadId, threadName, articleId, comments, preferences }) => {
  const [preview, setPreview] = useState<ForumPostPreviewData>()
  const [open, setOpen] = useState(!!comments)

  const onOpen = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    const closeCurrent = (window as any)._closePostEditor
    if (closeCurrent) {
      closeCurrent()
    }
    setOpen(true)
    setPreview(undefined)
  })

  const onClose = useConstCallback(async () => {
    setOpen(false)
  })

  const onSubmit = useConstCallback(async (input: ForumPostSubmissionData) => {
    const request: ForumNewPostRequest = {
      ...(threadId ? { threadId } : { articleId }),
      name: input.name,
      source: input.source,
    }
    const { url, postId } = await createForumPost(request)
    if (comments) {
      window.location.hash = `post-${postId}`
      window.location.reload()
    } else {
      window.location.href = url
    }
    setOpen(false)
  })

  const onPreview = useConstCallback((input: ForumPostPreviewData) => {
    setPreview(input)
  })

  return !open ? (
    <div className="new-post">
      <a href="#" onClick={onOpen}>
        {t('forum-new-post.title')}
      </a>
    </div>
  ) : (
    <>
      {preview && <ForumPostPreview preview={preview} user={user} />}
      <ForumPostEditor
        isNew
        useAdvancedEditor={preferences?.['qol__advanced_source_editor_enabled'] === true}
        onClose={onClose}
        onSubmit={onSubmit}
        onPreview={onPreview}
        initialTitle={comments ? '' : 'Re: ' + threadName}
      />
    </>
  )
}

export default ForumNewPost
