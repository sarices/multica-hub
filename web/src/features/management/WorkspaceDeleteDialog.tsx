import { useState, type FormEvent } from 'react'
import type { ApiError } from '../../lib/api'
import { deleteWorkspace, type ManagedWorkspace } from './api'
import { ConfirmDialog } from './ConfirmDialog'
import { ManagementErrorAlert } from './ManagementErrorAlert'
import { TargetSummary } from './TargetSummary'
import { describeManagementError, toApiError } from './errors'
import {
  workspaceDisplayId,
  workspaceDisplayName,
  workspaceInstanceName,
} from './model'

const TITLE_ID = 'delete-workspace-dialog-title'
const FORM_ID = 'delete-workspace-form'

interface WorkspaceDeleteDialogProps {
  workspace: ManagedWorkspace
  onClose: () => void
  onSuccess: (result: {
    workspace: ManagedWorkspace
    requestId: string | null
  }) => void | Promise<void>
  onRefreshConfirm: (workspace: ManagedWorkspace) => void | Promise<void>
}

export function WorkspaceDeleteDialog({
  workspace,
  onClose,
  onSuccess,
  onRefreshConfirm,
}: WorkspaceDeleteDialogProps) {
  const [confirmInput, setConfirmInput] = useState('')
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)

  const workspaceName = workspaceDisplayName(workspace)
  const workspaceId = workspaceDisplayId(workspace)
  const confirmLabel = workspace.name?.trim() ? '工作区名称' : '工作区 ID'
  const confirmTarget = workspace.name?.trim() || workspace.id
  const matchesTarget = confirmInput.trim() === confirmTarget
  const unknownOutcome = error ? describeManagementError(error).isUnknownOutcome : false
  const canSubmit = matchesTarget && !isSubmitting && !unknownOutcome

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    try {
      const result = await deleteWorkspace({
        instanceId: workspace.instance_id,
        workspaceId: workspace.id,
      })
      await onSuccess({ workspace, requestId: result.requestId })
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <ConfirmDialog
      titleId={TITLE_ID}
      title="删除工作区"
      tone="danger"
      isBusy={isSubmitting}
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={onClose}
            disabled={isSubmitting}
          >
            取消
          </button>
          <button
            type="submit"
            form={FORM_ID}
            className="btn btn-danger"
            disabled={!canSubmit}
          >
            {isSubmitting ? '正在删除…' : '确认删除工作区'}
          </button>
        </>
      }
    >
      <form id={FORM_ID} className="mgmt-dialog-form" onSubmit={handleSubmit}>
        <TargetSummary
          fields={[
            { label: '工作区名称', value: workspaceName },
            { label: '工作区 ID', value: workspaceId, mono: true },
            { label: '所属实例', value: workspaceInstanceName(workspace) },
            { label: '成员数', value: workspace.member_count ?? 0 },
          ]}
        />

        <div className="mgmt-impact-box">
          <p className="mgmt-impact-title">影响说明</p>
          <ul>
            <li>
              将<strong>永久删除</strong>该工作区及其任务、文档、Agent、活动日志与附件等全部数据，
              <strong>不可恢复</strong>。
            </li>
            <li>
              若工作区仍有未取消的订阅，或 Qoder 清理尚未完成，上游 Multica 会拒绝本次删除并返回对应错误。
            </li>
            <li>操作会立即同步到 Multica 实例，并写入 Hub 审计日志。</li>
          </ul>
        </div>

        {error ? (
          <ManagementErrorAlert
            error={error}
            onRefresh={() => {
              void onRefreshConfirm(workspace)
            }}
          />
        ) : null}

        <div className="mgmt-field">
          <label htmlFor="workspace-delete-confirm">
            请输入{confirmLabel}「<strong>{confirmTarget}</strong>」以确认
          </label>
          <input
            id="workspace-delete-confirm"
            data-autofocus
            type="text"
            value={confirmInput}
            onChange={(event) => setConfirmInput(event.target.value)}
            disabled={isSubmitting || unknownOutcome}
            autoComplete="off"
            spellCheck={false}
            aria-invalid={confirmInput.length > 0 && !matchesTarget}
            aria-describedby="workspace-delete-confirm-hint"
          />
          <p
            id="workspace-delete-confirm-hint"
            className={`mgmt-field-hint${confirmInput.length > 0 && !matchesTarget ? ' is-error' : ''}`}
          >
            {confirmInput.length > 0 && !matchesTarget
              ? `输入与${confirmLabel}不一致，不会发送请求。`
              : `必须与${confirmLabel}完全一致才能提交；该操作不可恢复。`}
          </p>
        </div>
      </form>
    </ConfirmDialog>
  )
}
