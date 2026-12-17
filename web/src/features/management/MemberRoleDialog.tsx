import { useState, type FormEvent } from 'react'
import type { ApiError } from '../../lib/api'
import {
  ASSIGNABLE_MEMBER_ROLES,
  changeMemberRole,
  type ManagedMember,
  type MemberRole,
} from './api'
import { ConfirmDialog } from './ConfirmDialog'
import { ManagementErrorAlert } from './ManagementErrorAlert'
import { TargetSummary } from './TargetSummary'
import { describeManagementError, toApiError } from './errors'
import {
  MEMBER_ROLE_OPTIONS,
  memberDisplayName,
  memberRoleLabel,
} from './model'

const TITLE_ID = 'change-member-role-dialog-title'
const FORM_ID = 'change-member-role-form'

interface MemberRoleDialogProps {
  member: ManagedMember
  onClose: () => void
  onSuccess: (result: {
    member: ManagedMember
    requestId: string
    newRole: MemberRole
  }) => void | Promise<void>
  onRefreshConfirm: (member: ManagedMember, expectedRole: string) => void | Promise<void>
}

export function MemberRoleDialog({
  member,
  onClose,
  onSuccess,
  onRefreshConfirm,
}: MemberRoleDialogProps) {
  const [selectedRole, setSelectedRole] = useState<MemberRole | ''>('')
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)

  const currentRole = (member.role ?? '').trim().toLowerCase()
  const selectedOption = MEMBER_ROLE_OPTIONS.find((option) => option.value === selectedRole)
  const roleUnchanged = selectedRole !== '' && selectedRole === currentRole
  const unknownOutcome = error ? describeManagementError(error).isUnknownOutcome : false
  const canSubmit =
    selectedRole !== '' && !roleUnchanged && !isSubmitting && !unknownOutcome

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    try {
      const response = await changeMemberRole({
        instanceId: member.instance_id,
        workspaceId: member.workspace_id,
        memberId: member.id,
        role: selectedRole,
      })
      await onSuccess({
        member,
        requestId: response.request_id,
        newRole: selectedRole,
      })
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <ConfirmDialog
      titleId={TITLE_ID}
      title="修改成员角色"
      tone="primary"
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
            className="btn btn-primary"
            disabled={!canSubmit}
          >
            {isSubmitting ? '正在修改…' : '确认修改角色'}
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
          修改请求中的 <code>member_id</code> 使用成员行 ID（<code>{member.id}</code>），
          不是 <code>user_id</code>（<code>{member.user_id || '—'}</code>）。
        </p>

        <div className="mgmt-impact-box">
          <p className="mgmt-impact-title">影响说明</p>
          <ul>
            <li>角色变更立即生效，并写入 Hub 审计日志。</li>
            <li>仅提供 Owner / Admin / Member 三种角色，不提供 Guest。</li>
            {currentRole === 'guest' ? (
              <li>该成员当前是 Guest，只能变更为 Owner / Admin / Member。</li>
            ) : null}
          </ul>
          <div className="mgmt-role-guide">
            {MEMBER_ROLE_OPTIONS.map((option) => (
              <div
                key={option.value}
                className={`mgmt-role-guide-item${selectedRole === option.value ? ' is-selected' : ''}`}
              >
                <span className="mgmt-role-guide-name">{option.label}</span>
                <span className="mgmt-role-guide-desc">{option.description}</span>
              </div>
            ))}
          </div>
        </div>

        {error ? (
          <ManagementErrorAlert
            error={error}
            onRefresh={() => {
              void onRefreshConfirm(member, selectedRole || currentRole)
            }}
          />
        ) : null}

        <div className="mgmt-field">
          <label htmlFor="member-role-select">新角色</label>
          <select
            id="member-role-select"
            data-autofocus
            value={selectedRole}
            onChange={(event) => setSelectedRole(event.target.value as MemberRole | '')}
            disabled={isSubmitting || unknownOutcome}
            aria-invalid={roleUnchanged}
            aria-describedby="member-role-hint"
          >
            <option value="">请选择新角色</option>
            {ASSIGNABLE_MEMBER_ROLES.map((role) => {
              const option = MEMBER_ROLE_OPTIONS.find((item) => item.value === role)
              return (
                <option key={role} value={role}>
                  {option?.label ?? role}
                  {role === currentRole ? '（当前）' : ''}
                </option>
              )
            })}
          </select>
          <p
            id="member-role-hint"
            className={`mgmt-field-hint${roleUnchanged ? ' is-error' : ''}`}
          >
            {roleUnchanged
              ? '新角色与当前角色相同，无需修改。'
              : selectedOption
                ? `将把角色变更为 ${selectedOption.label}：${selectedOption.description}。`
                : '请选择 Owner / Admin / Member 之一。'}
          </p>
        </div>
      </form>
    </ConfirmDialog>
  )
}
