import { useState, type FormEvent } from 'react'
import type { ApiError } from '../../lib/api'
import { ConfirmDialog } from '../management/ConfirmDialog'
import { ManagementErrorAlert } from '../management/ManagementErrorAlert'
import { TargetSummary } from '../management/TargetSummary'
import { describeManagementError, toApiError } from '../management/errors'
import { deleteAccount, type Account } from './api'
import { accountDisplayName, accountStatusMeta } from './model'

const TITLE_ID = 'delete-account-dialog-title'
const FORM_ID = 'delete-account-form'

interface AccountDeleteDialogProps {
  account: Account
  onClose: () => void
  onSuccess: (result: {
    account: Account
    requestId: string | null
  }) => void | Promise<void>
  onRefreshConfirm: (account: Account) => void | Promise<void>
}

export function AccountDeleteDialog({
  account,
  onClose,
  onSuccess,
  onRefreshConfirm,
}: AccountDeleteDialogProps) {
  const [confirmInput, setConfirmInput] = useState('')
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)

  const targetEmail = account.email?.trim() ?? ''
  const matchesEmail =
    targetEmail !== '' && confirmInput.trim().toLowerCase() === targetEmail.toLowerCase()
  const unknownOutcome = error ? describeManagementError(error).isUnknownOutcome : false
  const canSubmit = matchesEmail && !isSubmitting && !unknownOutcome

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    try {
      const result = await deleteAccount({
        instanceId: account.instance_id,
        userId: account.id,
        email: targetEmail,
      })
      await onSuccess({ account, requestId: result.requestId })
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <ConfirmDialog
      titleId={TITLE_ID}
      title="软删除账号"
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
            {isSubmitting ? '正在删除…' : '确认软删除账号'}
          </button>
        </>
      }
    >
      <form id={FORM_ID} className="mgmt-dialog-form" onSubmit={handleSubmit}>
        <TargetSummary
          fields={[
            { label: '账号', value: accountDisplayName(account) },
            { label: '当前邮箱', value: targetEmail || '—' },
            { label: '用户 ID（user_id）', value: account.id, mono: true },
            { label: '所属实例', value: account.instance_name?.trim() || account.instance_id },
            { label: '当前状态', value: accountStatusMeta(account.status).label },
            { label: '工作区成员关系', value: `${account.memberships?.length ?? 0} 个工作区` },
          ]}
        />
        <p className="mgmt-inline-note">
          请求会回填 <code>confirm.action=delete_account</code>、<code>confirm.user_id</code>（
          <code>{account.id}</code>）与 <code>confirm.email</code>（当前账号邮箱）。
        </p>

        <div className="mgmt-impact-box">
          <p className="mgmt-impact-title">软删除影响说明</p>
          <ul>
            <li>
              该账号<strong>将无法登录</strong>：<code>deleted_at</code>{' '}
              会被置位，个人资料字段被清空，邮箱替换为{' '}
              <code>deleted-&lt;id&gt;@deleted.invalid</code>。
            </li>
            <li>
              该用户的凭证会被<strong>立即撤销</strong>：个人访问令牌（PAT）、task token、daemon
              token、CLI 登录码与 MCP OAuth 凭证。
            </li>
            <li>
              <strong>历史内容保留</strong>：user 行、历史内容与工作区成员关系不会被硬删（软删除）。
            </li>
            <li>操作不可撤销，并会写入 Hub 审计日志。</li>
          </ul>
        </div>

        {error ? (
          <ManagementErrorAlert
            error={error}
            onRefresh={() => {
              void onRefreshConfirm(account)
            }}
          />
        ) : null}

        <div className="mgmt-field">
          <label htmlFor="account-delete-confirm">
            请输入当前账号邮箱「<strong>{targetEmail || '—'}</strong>」以确认
          </label>
          <input
            id="account-delete-confirm"
            data-autofocus
            type="text"
            value={confirmInput}
            onChange={(event) => setConfirmInput(event.target.value)}
            disabled={isSubmitting || unknownOutcome}
            autoComplete="off"
            spellCheck={false}
            placeholder="手动输入当前账号邮箱（不会预填）"
            aria-invalid={confirmInput.length > 0 && !matchesEmail}
            aria-describedby="account-delete-confirm-hint"
          />
          <p
            id="account-delete-confirm-hint"
            className={`mgmt-field-hint${confirmInput.length > 0 && !matchesEmail ? ' is-error' : ''}`}
          >
            {confirmInput.length > 0 && !matchesEmail
              ? '输入与当前账号邮箱不一致，不会发送请求。'
              : '必须手动输入与当前账号邮箱一致的邮箱才能提交（不区分大小写）；取消或输入不匹配时不会发送任何请求。'}
          </p>
        </div>
      </form>
    </ConfirmDialog>
  )
}
