import { useState, type FormEvent } from 'react'
import type { ApiError } from '../../lib/api'
import { removeMember, type ManagedMember } from './api'
import { ConfirmDialog } from './ConfirmDialog'
import { ManagementErrorAlert } from './ManagementErrorAlert'
import { TargetSummary } from './TargetSummary'
import { describeManagementError, toApiError } from './errors'
import { memberDisplayName, memberRoleLabel } from './model'

const TITLE_ID = 'remove-member-dialog-title'
const FORM_ID = 'remove-member-form'

interface MemberRemoveDialogProps {
  member: ManagedMember
  onClose: () => void
  onSuccess: (result: {
    member: ManagedMember
    requestId: string | null
  }) => void | Promise<void>
  onRefreshConfirm: (member: ManagedMember) => void | Promise<void>
}

export function MemberRemoveDialog({
  member,
  onClose,
  onSuccess,
  onRefreshConfirm,
}: MemberRemoveDialogProps) {
  const [confirmed, setConfirmed] = useState(false)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)

  const unknownOutcome = error ? describeManagementError(error).isUnknownOutcome : false
  const canSubmit = confirmed && !isSubmitting && !unknownOutcome

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    try {
      const result = await removeMember({
        instanceId: member.instance_id,
        workspaceId: member.workspace_id,
        memberId: member.id,
      })
      await onSuccess({ member, requestId: result.requestId })
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <ConfirmDialog
      titleId={TITLE_ID}
      title="移除成员"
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
            {isSubmitting ? '正在移除…' : '确认移除成员'}
          </button>
        </>
      }
    >
      <form id={FORM_ID} className="mgmt-dialog-form" onSubmit={handleSubmit}>
        <TargetSummary
          fields={[
            { label: '成员', value: memberDisplayName(member) },
            { label: '邮箱', value: member.email?.trim() || '—' },
            { label: '成员行 ID', value: member.id, mono: true },
            { label: '当前角色', value: memberRoleLabel(member.role) },
            {
              label: '工作区',
              value: member.workspace_name?.trim() || member.workspace_id,
            },
            { label: '所属实例', value: member.instance_name || member.instance_id },
          ]}
        />
        <p className="mgmt-inline-note">
          移除请求中的 <code>member_id</code> 使用成员行 ID（<code>{member.id}</code>），
          不是 <code>user_id</code>（<code>{member.user_id || '—'}</code>）。
        </p>

        <div className="mgmt-impact-box">
          <p className="mgmt-impact-title">影响说明</p>
          <ul>
            <li>
              移除后该成员将<strong>立即失去</strong>该工作区的访问权限；相关邀请与会话会被吊销，实时连接会断开。
            </li>
            <li>工作区最后一位 Owner 不能被移除（上游会返回 400）。</li>
            <li>操作不可撤销，并会立即同步到 Multica 实例、写入 Hub 审计日志。</li>
          </ul>
        </div>

        {error ? (
          <ManagementErrorAlert
            error={error}
            onRefresh={() => {
              void onRefreshConfirm(member)
            }}
          />
        ) : null}

        <label className="mgmt-checkbox">
          <input
            data-autofocus
            type="checkbox"
            checked={confirmed}
            onChange={(event) => setConfirmed(event.target.checked)}
            disabled={isSubmitting || unknownOutcome}
          />
          <span>
            我已确认移除成员 <strong>{memberDisplayName(member)}</strong>，并了解此操作不可撤销
          </span>
        </label>
      </form>
    </ConfirmDialog>
  )
}
