import { Button, Input, Typography } from 'antd'
import { useCallback, useEffect, useRef, useState } from 'react'
import { formatThaiPhone } from '../lib/phone'

type Props = {
  /** Phone the OTP was sent to (E.164 or local) — shown formatted. */
  phone: string
  /** Controlled 6-digit code value. */
  code: string
  onChange: (code: string) => void
  /** Re-send the OTP. Resets the cooldown on success. */
  onResend: () => Promise<void>
  /** Fired when all 6 digits are entered (auto-submit convenience). */
  onComplete?: (code: string) => void
  /** Cooldown before the resend link re-enables (seconds). */
  resendSeconds?: number
}

// OtpStep renders the 6-digit code entry + a resend link that's disabled during a
// cooldown (the SMS provider rate-limits sends, so we don't let users spam it).
export function OtpStep({
  phone,
  code,
  onChange,
  onResend,
  onComplete,
  resendSeconds = 60,
}: Props) {
  const [remaining, setRemaining] = useState(resendSeconds)
  const [resending, setResending] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => {
    timer.current = window.setInterval(() => {
      setRemaining((s) => (s > 0 ? s - 1 : 0))
    }, 1000)
    return () => window.clearInterval(timer.current)
  }, [])

  const resend = useCallback(async () => {
    if (remaining > 0 || resending) return
    setResending(true)
    try {
      await onResend()
      setRemaining(resendSeconds)
    } finally {
      setResending(false)
    }
  }, [remaining, resending, onResend, resendSeconds])

  return (
    <div className="space-y-3">
      <Typography.Paragraph className="!mb-1 text-sm text-slate-600">
        เราได้ส่งรหัส OTP 6 หลักไปที่เบอร์{' '}
        <b className="text-slate-800">{formatThaiPhone(phone)}</b>
      </Typography.Paragraph>
      <Input.OTP
        length={6}
        value={code}
        size="large"
        onChange={(v) => {
          onChange(v)
          if (v.length === 6) onComplete?.(v)
        }}
      />
      <div className="text-sm text-slate-500">
        ไม่ได้รับรหัส?{' '}
        {remaining > 0 ? (
          <span className="text-slate-400">ขอรหัสใหม่ได้ใน {remaining} วินาที</span>
        ) : (
          <Button
            type="link"
            className="!h-auto !p-0"
            loading={resending}
            onClick={resend}
          >
            ส่งรหัสอีกครั้ง
          </Button>
        )}
      </div>
    </div>
  )
}
