import { Component, type ErrorInfo, type ReactNode } from 'react'
import { Button, Result, Typography } from 'antd'

const { Paragraph, Text } = Typography

type Props = {
  children: ReactNode
  /** Shown in the error card so the owner can tell us WHERE it broke. */
  area?: string
}

type State = { error: Error | null }

/**
 * Catches render-time exceptions so one broken component can't blank the app.
 *
 * Why this exists: React unmounts the ENTIRE tree when a render throws and
 * nothing catches it — the user gets a white screen with no message, no
 * navigation, and no way back. Every crash we've hit came from the same place:
 * a Go zero value (an `omitempty` field omitted from JSON → undefined, or a nil
 * slice → null) reaching a TypeScript type that declared it non-nullable, then
 * being dereferenced with `.length` / `.trim()` / `.map()`. Those reads happen
 * during render, so they took down the whole app rather than one page.
 *
 * Guarding each read is still the real fix — this is the seatbelt, not a
 * substitute for it. What it buys: the rest of the app keeps working, the user
 * can navigate away, and the error is on screen instead of in a console the
 * owner never opens.
 *
 * Must be a class component: there is no hook equivalent of
 * componentDidCatch / getDerivedStateFromError.
 */
export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    // Keep the component stack — it names the component that threw, which the
    // minified production stack alone does not.
    console.error(
      `[ErrorBoundary${this.props.area ? ` · ${this.props.area}` : ''}]`,
      error,
      info.componentStack,
    )
  }

  private reset = () => this.setState({ error: null })

  render() {
    const { error } = this.state
    if (!error) return this.props.children

    return (
      <div className="flex min-h-[60vh] items-center justify-center p-4">
        <Result
          status="warning"
          title="หน้านี้เกิดข้อผิดพลาด"
          subTitle={
            <div className="mx-auto max-w-md text-left">
              <Paragraph className="!mb-2">
                ส่วนอื่นของระบบยังใช้งานได้ตามปกติ — ลองโหลดหน้านี้ใหม่
                หรือกลับไปหน้าก่อนหน้าได้เลยค่ะ
              </Paragraph>
              <Paragraph className="!mb-0">
                <Text type="secondary" className="text-xs">
                  {this.props.area ? `[${this.props.area}] ` : ''}
                  {error.message || String(error)}
                </Text>
              </Paragraph>
            </div>
          }
          extra={[
            <Button key="retry" type="primary" onClick={this.reset}>
              ลองใหม่
            </Button>,
            <Button key="reload" onClick={() => window.location.reload()}>
              โหลดหน้าใหม่
            </Button>,
            <Button key="home" onClick={() => { window.location.href = '/apartments' }}>
              กลับหน้าหอพัก
            </Button>,
          ]}
        />
      </div>
    )
  }
}
