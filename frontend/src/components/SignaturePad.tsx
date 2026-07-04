import { useEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import { DeleteOutlined } from '@ant-design/icons'

type Props = {
  /** Existing signature (PNG data URL) to preload, e.g. when re-editing. */
  value?: string
  /** Fires with the PNG data URL after every stroke; '' when cleared. */
  onChange: (dataUrl: string) => void
  height?: number
}

/**
 * Hand-rolled canvas signature pad (no deps). Pointer events cover mouse,
 * touch, and stylus; `touch-action: none` stops the page scrolling while the
 * tenant draws on mobile — the primary use case is signing from LINE's
 * in-app browser on a phone.
 */
export function SignaturePad({ value, onChange, height = 180 }: Props) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const wrapRef = useRef<HTMLDivElement>(null)
  const drawingRef = useRef(false)
  const lastRef = useRef<{ x: number; y: number } | null>(null)
  const [empty, setEmpty] = useState(!value)

  // Size the canvas to its container at devicePixelRatio so strokes stay
  // crisp; preload an existing signature when provided.
  useEffect(() => {
    const canvas = canvasRef.current
    const wrap = wrapRef.current
    if (!canvas || !wrap) return

    const dpr = window.devicePixelRatio || 1
    const w = wrap.clientWidth
    canvas.width = Math.max(1, Math.floor(w * dpr))
    canvas.height = Math.max(1, Math.floor(height * dpr))
    canvas.style.width = `${w}px`
    canvas.style.height = `${height}px`
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.scale(dpr, dpr)
    ctx.lineWidth = 2.5
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.strokeStyle = '#1f2937'

    if (value) {
      const img = new Image()
      img.onload = () => {
        ctx.drawImage(img, 0, 0, w, height)
        setEmpty(false)
      }
      img.src = value
    }
    // Sized once on mount — a resize mid-signature would wipe the drawing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  function pos(e: React.PointerEvent<HTMLCanvasElement>) {
    const rect = e.currentTarget.getBoundingClientRect()
    return { x: e.clientX - rect.left, y: e.clientY - rect.top }
  }

  function handleDown(e: React.PointerEvent<HTMLCanvasElement>) {
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    drawingRef.current = true
    lastRef.current = pos(e)
  }

  function handleMove(e: React.PointerEvent<HTMLCanvasElement>) {
    if (!drawingRef.current) return
    const ctx = e.currentTarget.getContext('2d')
    const last = lastRef.current
    if (!ctx || !last) return
    const p = pos(e)
    ctx.beginPath()
    ctx.moveTo(last.x, last.y)
    ctx.lineTo(p.x, p.y)
    ctx.stroke()
    lastRef.current = p
    if (empty) setEmpty(false)
  }

  function handleUp(e: React.PointerEvent<HTMLCanvasElement>) {
    if (!drawingRef.current) return
    // A tap without movement still leaves a dot — draw it so a single tap
    // registers as ink rather than silently doing nothing.
    const ctx = e.currentTarget.getContext('2d')
    const last = lastRef.current
    if (ctx && last) {
      ctx.beginPath()
      ctx.arc(last.x, last.y, 1.2, 0, Math.PI * 2)
      ctx.fillStyle = '#1f2937'
      ctx.fill()
    }
    drawingRef.current = false
    lastRef.current = null
    setEmpty(false)
    onChange(e.currentTarget.toDataURL('image/png'))
  }

  function clear() {
    const canvas = canvasRef.current
    const ctx = canvas?.getContext('2d')
    if (!canvas || !ctx) return
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.clearRect(0, 0, canvas.width, canvas.height)
    ctx.restore()
    setEmpty(true)
    onChange('')
  }

  return (
    <div ref={wrapRef} className="relative">
      <canvas
        ref={canvasRef}
        onPointerDown={handleDown}
        onPointerMove={handleMove}
        onPointerUp={handleUp}
        onPointerCancel={handleUp}
        className="w-full cursor-crosshair rounded-lg border border-dashed border-slate-300 bg-white"
        style={{ touchAction: 'none', height }}
      />
      {empty && (
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center text-sm text-slate-300">
          ✍️ เซ็นชื่อที่นี่
        </span>
      )}
      <div className="mt-1.5 flex justify-end">
        <Button size="small" icon={<DeleteOutlined />} onClick={clear}>
          ล้าง
        </Button>
      </div>
    </div>
  )
}
