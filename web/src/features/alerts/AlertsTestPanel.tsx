import { useEffect, useState, type FormEvent } from 'react'
import { StatusBadge } from '../../components/StatusBadge'
import type { ApiError } from '../../lib/api'
import { ManagementErrorAlert } from '../management/ManagementErrorAlert'
import { toApiError } from '../management/errors'
import {
  ALERT_CHANNELS,
  sendTestAlert,
  type AlertChannel,
  type AlertChannelsStatus,
  type TestAlertResponse,
} from './api'
import {
  alertChannelLabel,
  alertDeliveryStatusMeta,
  formatAlertDateTime,
} from './model'

const TITLE_MAX = 200
const DETAIL_MAX = 2000

interface AlertsTestPanelProps {
  channels: AlertChannelsStatus | null
  onSent: () => void
}

export function AlertsTestPanel({ channels, onSent }: AlertsTestPanelProps) {
  const [selectedChannels, setSelectedChannels] = useState<AlertChannel[]>([])
  const [channelsTouched, setChannelsTouched] = useState(false)
  const [title, setTitle] = useState('')
  const [detail, setDetail] = useState('')
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const [result, setResult] = useState<TestAlertResponse | null>(null)

  const sideChatConfigured = Boolean(channels?.side_chat?.configured)
  const emailConfigured = Boolean(channels?.email?.configured)
  const anyConfigured = sideChatConfigured || emailConfigured

  useEffect(() => {
    if (channelsTouched || !channels) {
      return
    }
    const configured = ALERT_CHANNELS.filter((channel) => channels[channel]?.configured)
    setSelectedChannels(configured)
  }, [channels, channelsTouched])

  function toggleChannel(channel: AlertChannel) {
    setChannelsTouched(true)
    setSelectedChannels((previous) =>
      previous.includes(channel)
        ? previous.filter((item) => item !== channel)
        : [...previous, channel],
    )
  }

  const titleLength = title.length
  const detailLength = detail.length
  const titleTooLong = titleLength > TITLE_MAX
  const detailTooLong = detailLength > DETAIL_MAX
  const needsSelection = anyConfigured && selectedChannels.length === 0
  const canSubmit = !isSubmitting && !titleTooLong && !detailTooLong && !needsSelection

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) {
      return
    }
    setIsSubmitting(true)
    setError(null)
    setResult(null)
    try {
      const response = await sendTestAlert({
        channels: selectedChannels.length > 0 ? selectedChannels : undefined,
        title: title.trim() || undefined,
        detail: detail.trim() || undefined,
      })
      setResult(response)
      onSent()
    } catch (caught) {
      setError(toApiError(caught))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <form className="alerts-test-form" onSubmit={handleSubmit} aria-label="发送测试告警">
      <fieldset className="alerts-channel-options" disabled={isSubmitting}>
        <legend>选择发送渠道</legend>
        <div className="alerts-channel-option-grid">
          {ALERT_CHANNELS.map((channel) => {
            const configured = Boolean(channels?.[channel]?.configured)
            const checked = selectedChannels.includes(channel)
            return (
              <label
                key={channel}
                className={`alerts-channel-option${checked ? ' is-checked' : ''}`}
              >
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={() => toggleChannel(channel)}
                  disabled={isSubmitting}
                />
                <span className="alerts-channel-option-copy">
                  <span className="alerts-channel-option-head">
                    <span className="alerts-channel-option-name">
                      {alertChannelLabel(channel)}
                    </span>
                    <StatusBadge
                      label={configured ? '已配置' : '未配置'}
                      tone={configured ? 'success' : 'neutral'}
                      dot
                    />
                  </span>
                  <span className="alerts-channel-option-hint">
                    {channel === 'side_chat'
                      ? configured
                        ? '向 Multica 聊天会话发送测试消息'
                        : '未配置；若选中发送，结果会标记为 skipped'
                      : configured
                        ? channels?.email?.provider
                          ? `通过 ${channels.email.provider} 发送测试邮件`
                          : '发送测试邮件'
                        : '未配置；若选中发送，结果会标记为 skipped'}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
        <p className="alerts-field-hint">
          {!channels
            ? '正在读取渠道配置状态…'
            : !anyConfigured
              ? '当前没有任何已配置的告警渠道；直接提交将由后端返回 409 alert_channels_not_configured。'
              : needsSelection
                ? '请至少选择一个渠道；未配置的渠道发送时会返回 skipped。'
                : '默认已勾选全部已配置渠道；可手动增删后发送。'}
        </p>
      </fieldset>

      <div className="alerts-test-fields">
        <div className="alerts-field">
          <div className="alerts-field-label-row">
            <label htmlFor="alerts-test-title">标题（可选）</label>
            <span className={`alerts-char-count${titleTooLong ? ' is-error' : ''}`}>
              {titleLength} / {TITLE_MAX}
            </span>
          </div>
          <input
            id="alerts-test-title"
            type="text"
            value={title}
            maxLength={TITLE_MAX}
            onChange={(event) => setTitle(event.target.value)}
            placeholder="例如：Multica Hub 告警通道测试"
            disabled={isSubmitting}
            autoComplete="off"
          />
        </div>

        <div className="alerts-field">
          <div className="alerts-field-label-row">
            <label htmlFor="alerts-test-detail">详情（可选）</label>
            <span className={`alerts-char-count${detailTooLong ? ' is-error' : ''}`}>
              {detailLength} / {DETAIL_MAX}
            </span>
          </div>
          <textarea
            id="alerts-test-detail"
            value={detail}
            maxLength={DETAIL_MAX}
            rows={3}
            onChange={(event) => setDetail(event.target.value)}
            placeholder="测试通知正文，会出现在 side chat 消息与邮件正文中"
            disabled={isSubmitting}
          />
        </div>
      </div>

      <div className="alerts-test-actions">
        <button type="submit" className="btn btn-primary" disabled={!canSubmit}>
          {isSubmitting ? '正在发送测试通知…' : '发送测试通知'}
        </button>
        <span className="alerts-field-hint">
          同步发送一次测试事件（kind=test）；失败不会自动重试，成功后立即刷新告警列表。
        </span>
      </div>

      {error ? (
        <div className="alerts-test-error">
          <ManagementErrorAlert error={error} />
        </div>
      ) : null}

      {result ? (
        <div
          className={`alerts-test-result ${result.ok ? 'is-ok' : 'is-warn'}`}
          role="status"
          aria-live="polite"
        >
          <div className="alerts-test-result-head">
            <p className="alerts-test-result-title">
              {result.ok ? '测试通知已全部送达' : '测试通知部分未送达'}
            </p>
            <span className="alerts-test-result-meta">
              事件 <code>{result.event?.id || '—'}</code> ·{' '}
              {formatAlertDateTime(result.event?.created_at)}
            </span>
          </div>
          {result.results?.length ? (
            <ul className="alerts-test-result-list">
              {result.results.map((item, index) => {
                const statusMeta = alertDeliveryStatusMeta(item.status)
                return (
                  <li key={`${item.channel}-${index}`} className="alerts-test-result-item">
                    <span className="alerts-test-result-channel">
                      {alertChannelLabel(item.channel)}
                    </span>
                    <StatusBadge label={statusMeta.label} tone={statusMeta.tone} dot />
                    <code className="alerts-mono">{item.channel}</code>
                    {item.error ? (
                      <span className="alerts-test-result-error">{item.error}</span>
                    ) : null}
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="alerts-field-hint">后端未返回任何渠道结果。</p>
          )}
        </div>
      ) : null}
    </form>
  )
}
