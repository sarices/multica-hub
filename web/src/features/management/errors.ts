import { ApiError } from '../../lib/api'

export interface ManagementErrorDetail {
  label: string
  value: string
}

export interface ManagementErrorInfo {
  title: string
  description: string
  backendMessage: string
  tone: 'danger' | 'warning'
  isUnknownOutcome: boolean
  details: ManagementErrorDetail[]
}

export function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error
  }
  if (error instanceof Error && error.message) {
    return new ApiError(error.message, 0, 'unknown_error')
  }
  return new ApiError('请求失败，请稍后重试', 0, 'unknown_error')
}

function mergeDetail(
  details: ManagementErrorDetail[],
  label: string,
  value: string | null | undefined,
): void {
  if (!value) {
    return
  }
  details.push({ label, value })
}

export function describeManagementError(error: unknown): ManagementErrorInfo {
  const apiError = toApiError(error)
  const fields = apiError.fields ?? {}
  const code = apiError.code || 'request_failed'
  const upstreamCode = fields.upstream_code?.trim() ?? ''
  const outcome = fields.outcome?.trim().toLowerCase() ?? ''
  const isUnknownOutcome =
    outcome === 'unknown' ||
    code === 'upstream_timeout' ||
    code === 'upstream_unavailable' ||
    code === 'instance_db_timeout'
  const tone: ManagementErrorInfo['tone'] = isUnknownOutcome ? 'warning' : 'danger'

  let title = '操作失败'
  let description = '请求未能完成，请查看下方详情后重试。'

  switch (code) {
    case 'management_disabled_in_demo_mode':
      title = 'Demo 模式禁止写操作'
      description =
        '当前 Hub 运行在 Demo 模式（HUB_DEMO_MODE 与 HUB_ALLOW_DEMO_MODE 均为 true），所有管理写接口均已禁用。请切换为非 Demo 模式并登录后再操作。'
      break
    case 'alerts_test_disabled_in_demo_mode':
      title = 'Demo 模式禁止发送测试告警（403）'
      description =
        '当前 Hub 运行在 Demo 模式（HUB_DEMO_MODE 与 HUB_ALLOW_DEMO_MODE 均为 true），测试发送接口已禁用。请关闭 Demo 模式并登录后再发送测试通知。'
      break
    case 'alert_channels_not_configured':
      title = '未配置任何告警渠道（409）'
      description =
        'side chat 与邮件渠道均未配置，无法发送测试通知。请在 Hub 的 .env 中配置至少一个告警渠道并重启服务后再试。'
      break
    case 'unauthorized':
      title = '登录已失效'
      description = '当前会话未通过认证（401），请重新登录后再操作。'
      break
    case 'instance_not_found':
      title = '实例不存在'
      description = 'Hub 中未找到目标实例，可能已被移除。请刷新页面后重试。'
      break
    case 'instance_pat_missing':
      title = '实例未配置 owner PAT'
      description = '该实例没有可用的 owner PAT，服务端无法向上游发起管理写操作。'
      break
    case 'instance_credentials_invalid':
      title = '实例凭据无法解密'
      description =
        '服务端无法读取该实例的凭据（owner PAT 或数据库密码），请检查 Hub 的加密密钥配置。'
      break
    case 'instance_unsupported':
      title = '实例版本不支持（409）'
      description = '当前实例的 Multica 版本不在支持范围内，未执行任何操作。请升级实例版本后再试。'
      break
    case 'instance_db_unavailable':
      title = '实例数据库不可用（503）'
      description = '无法连接该实例的 PostgreSQL 数据库，操作未完成。请稍后重试或检查实例数据库状态。'
      break
    case 'upstream_forbidden':
      title = '上游拒绝该操作（403）'
      description =
        'Multica 实例返回 403。当前 owner PAT 或操作对象可能不满足权限要求（如删除工作区仅限 owner，非 owner 不能修改或移除 owner）。'
      break
    case 'member_not_found':
      title = '成员不存在（404）'
      description = '该成员可能已被移除，或成员行 ID 已变更。请刷新列表确认最新数据。'
      break
    case 'workspace_not_found':
      title = '工作区不存在（404）'
      description = '该工作区可能已被删除。请刷新列表确认最新数据。'
      break
    case 'autopilot_not_found':
      title = 'Autopilot 不存在（404）'
      description = '该 Autopilot 可能已被删除，或不属于当前工作区。请刷新列表确认最新数据。'
      break
    case 'upstream_not_found':
      title = '上游目标不存在（404）'
      description = 'Multica 实例未找到目标资源，请刷新列表确认最新数据。'
      break
    case 'workspace_subscription_active':
      title = '工作区仍有未取消的订阅（409）'
      description = '请先在 Multica 取消该工作区的订阅，再回到这里删除工作区。'
      break
    case 'workspace_delete_qoder_pending':
      title = 'Qoder 清理尚未完成（409）'
      description = '该工作区的 Qoder 清理仍在进行中，请稍等片刻后再重试删除工作区。'
      break
    case 'upstream_conflict':
      title = '上游状态冲突（409）'
      description = '实例当前状态不允许执行该操作，请刷新确认后再决定是否重试。'
      break
    case 'upstream_quota_exceeded':
      title = 'Autopilot 配额已用尽（429）'
      description = apiError.retryAfterSeconds
        ? `当前 Autopilot 配额不足，本次未创建新 run。约 ${apiError.retryAfterSeconds} 秒后可重试。`
        : '当前 Autopilot 配额不足，本次未创建新 run。请等待配额重置后再试。'
      break
    case 'upstream_rate_limited':
      title = '请求过于频繁（429）'
      description = apiError.retryAfterSeconds
        ? `上游对请求进行了限流，约 ${apiError.retryAfterSeconds} 秒后可重试。`
        : '上游对请求进行了限流，请稍后重试。'
      break
    case 'upstream_invalid_request':
      title = '上游拒绝该请求（400）'
      description =
        'Multica 实例拒绝了请求参数，常见原因包括不能移除或降级最后一位 Owner、Autopilot 非 active 状态或角色无效；请查看服务端信息后调整操作。'
      break
    case 'confirmation_failed':
      title = '二次确认未通过（422）'
      description =
        '确认载荷缺失或与当前目标不匹配，后端已拒绝请求且未执行操作。请根据下方字段错误核对后重新发起。'
      break
    case 'account_not_found':
      title = '账号不存在（404）'
      description = '该账号可能已被移除，或用户 ID 已变更。请刷新账号列表确认最新数据。'
      break
    case 'account_already_deleted':
      title = '账号已被删除（409）'
      description = '该账号已处于 deleted 状态，无需重复删除。请刷新账号列表确认最新状态。'
      break
    case 'validation_failed':
      title = '参数校验失败（422）'
      description = '请求参数不符合后端要求，请根据下方字段错误修正后重试。'
      break
    case 'upstream_route_not_found':
      title = '实例版本不支持该接口（502）'
      description = '上游未找到对应路由，当前实例版本可能不支持该管理操作。'
      break
    case 'upstream_unauthorized':
      title = '实例凭据无效（502）'
      description = 'Multica 实例拒绝了该 owner PAT（401），请更新或重新配置实例凭据。'
      break
    case 'upstream_invalid_response':
      title = '上游响应无法解析（502）'
      description = '上游已接受操作但返回了无法解析的响应，请刷新确认操作结果。'
      break
    case 'workspace_subscription_check_failed':
      title = '订阅状态检查失败（503）'
      description = '上游暂时无法确认工作区订阅状态，请稍后重试。'
      break
    case 'upstream_service_unavailable':
      title = '上游服务暂不可用（503）'
      description = 'Multica 实例暂时不可用，请稍后重试。'
      break
    case 'audit_unavailable':
      title = '审计日志写入失败（500）'
      description = 'Hub 无法写入审计日志，因此操作未发送到实例。请稍后重试或联系管理员。'
      break
    case 'internal_error':
      title = 'Hub 服务端错误（500）'
      description = 'Hub 处理请求时发生内部错误，请稍后重试；若持续出现请查看服务端日志。'
      break
    case 'upstream_timeout':
    case 'upstream_unavailable':
      title = '结果未知'
      description = '请求可能已发送到实例，但未收到完整响应。结果未知，请刷新确认后再决定是否重试。'
      break
    case 'instance_db_timeout':
      title = '结果未知'
      description =
        '实例数据库请求超时，结果未知，请刷新确认后再决定是否重试；前端不会自动重试。'
      break
    case 'upstream_error':
      title = '上游服务异常（502）'
      description = isUnknownOutcome
        ? '请求可能已发送到实例，但未收到完整响应。结果未知，请刷新确认后再决定是否重试。'
        : 'Multica 实例返回异常状态，请刷新确认结果后再决定是否重试。'
      break
    case 'invalid_json':
      title = '请求格式错误（400）'
      description = '请求体格式不符合接口要求，请关闭弹窗后重新发起操作。'
      break
    case 'network_error':
      title = '无法连接 Hub 后端'
      description = '请检查网络连接或 Hub 服务状态后重试。'
      break
    case 'invalid_response':
      title = '响应解析失败'
      description = '后端返回的数据无法解析，请稍后刷新重试。'
      break
    default:
      title = `操作失败（${apiError.status || '网络'}）`
      description = '请求未能完成，请查看下方服务端信息与错误字段。'
      break
  }

  const details: ManagementErrorDetail[] = []
  mergeDetail(details, '错误码', code)
  mergeDetail(details, 'upstream_code', upstreamCode)
  mergeDetail(details, 'outcome', outcome || (isUnknownOutcome ? 'unknown' : undefined))
  mergeDetail(details, 'upstream_status', fields.upstream_status)
  mergeDetail(details, 'request_id', apiError.requestId)
  if (apiError.retryAfterSeconds) {
    mergeDetail(details, 'Retry-After', `${apiError.retryAfterSeconds}s`)
  }

  const shownFields = new Set(['upstream_code', 'outcome', 'upstream_status'])
  for (const key of Object.keys(fields).sort()) {
    if (shownFields.has(key)) {
      continue
    }
    mergeDetail(details, `fields.${key}`, fields[key])
  }

  return {
    title,
    description,
    backendMessage: apiError.message,
    tone,
    isUnknownOutcome,
    details,
  }
}
