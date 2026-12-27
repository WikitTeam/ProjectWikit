import * as React from 'react'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import formatDate from '../util/date-format'

interface Props {
  points: Array<[number, number]>
  stars: boolean
  caption?: (value: string) => string
  wide?: boolean
  bars?: boolean
}

const PAD = { top: 8, right: 44, left: 4 }
const MAIN_BOTTOM = 100
const STRIP_WIDE = { top: 112, bottom: 168 }
const STRIP_NARROW = { top: 108, bottom: 140 }
const GAIN = '#3f9a5c'
const LOSS = '#c4524a'
const DAY = 86400000
const BUCKETS = [DAY, 7 * DAY, 14 * DAY, 30 * DAY, 91 * DAY, 182 * DAY, 365 * DAY]
const TICK_MONTHS = [1, 2, 3, 4, 6, 12, 24, 60]

const Styles = styled.figure<{ $wide?: boolean }>`
  margin: 12px 0 4px;
  max-width: ${p => (p.$wide ? 'none' : '600px')};
  color: inherit;

  figcaption {
    font-size: 12px;
    opacity: 0.75;
    margin-bottom: 4px;
  }
  .w-trend-plot {
    position: relative;
  }
  svg {
    display: block;
    width: 100%;
    overflow: visible;
    touch-action: pan-y;
  }
  .w-trend-axis {
    font-size: 11px;
    fill: currentColor;
    opacity: 0.6;
  }
  .w-trend-tip {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    padding: 2px 6px;
    font-size: 12px;
    white-space: nowrap;
    background: Canvas;
    color: CanvasText;
    border: 1px solid currentColor;
    pointer-events: none;
  }
  .w-trend-tip strong {
    margin-right: 6px;
  }
  .w-trend-tip .w-trend-delta {
    margin-left: 8px;
  }
  .w-trend-tip i {
    display: inline-block;
    width: 8px;
    height: 8px;
    margin: 0 3px 0 6px;
    vertical-align: baseline;
  }
`

const curve = (pts: Array<[number, number]>) => {
  const p = pts.filter((q, i) => i === pts.length - 1 || pts[i + 1][0] > q[0])
  if (p.length < 2) return `M${p[0][0]},${p[0][1]}`
  const n = p.length
  const d: number[] = []
  for (let i = 0; i < n - 1; i++) d.push((p[i + 1][1] - p[i][1]) / (p[i + 1][0] - p[i][0]))
  const m: number[] = [d[0]]
  for (let i = 1; i < n - 1; i++) {
    if (d[i - 1] * d[i] <= 0) {
      m.push(0)
      continue
    }
    const h0 = p[i][0] - p[i - 1][0]
    const h1 = p[i + 1][0] - p[i][0]
    const mid = (d[i - 1] * h1 + d[i] * h0) / (h0 + h1)
    m.push(Math.sign(d[i]) * 2 * Math.min(Math.abs(d[i - 1]), Math.abs(d[i]), Math.abs(mid) / 2))
  }
  m.push(d[n - 2])
  let path = `M${p[0][0]},${p[0][1]}`
  for (let i = 0; i < n - 1; i++) {
    const h = (p[i + 1][0] - p[i][0]) / 3
    path += ` C${p[i][0] + h},${p[i][1] + m[i] * h} ${p[i + 1][0] - h},${p[i + 1][1] - m[i + 1] * h} ${p[i + 1][0]},${p[i + 1][1]}`
  }
  return path
}

const show = (value: number, stars: boolean) => (stars ? value.toFixed(1) : value > 0 ? `+${value}` : String(value))

const monthTicks = (t0: number, t1: number, room: number) => {
  const start = new Date(t0)
  const months = (new Date(t1).getFullYear() - start.getFullYear()) * 12 + new Date(t1).getMonth() - start.getMonth()
  const step = TICK_MONTHS.find(s => months / s <= room)
  if (!step || months < 2) return []
  const out: number[] = []
  const at = new Date(start.getFullYear(), start.getMonth() + 1, 1)
  while (at.getMonth() % step !== 0) at.setMonth(at.getMonth() + 1)
  for (; at.getTime() <= t1; at.setMonth(at.getMonth() + step)) out.push(at.getTime())
  return out
}

const RatingTrend: React.FC<Props> = ({ points, stars, caption, wide, bars }) => {
  const [hover, setHover] = useState<number | null>(null)
  const [pointer, setPointer] = useState<number | null>(null)
  const [W, setW] = useState(600)
  const box = useRef<SVGSVGElement>(null)
  const fillId = 'w-trend-fill' + useId().replace(/:/g, '')
  const withBars = !!bars && !stars
  const STRIP = wide ? STRIP_WIDE : STRIP_NARROW
  const H = withBars ? STRIP.bottom + 20 : 120
  const bottom = withBars ? MAIN_BOTTOM : H - 20

  useEffect(() => {
    const node = box.current
    if (!node) return
    const measure = () => setW(Math.max(200, Math.round(node.getBoundingClientRect().width)))
    measure()
    const watch = new ResizeObserver(measure)
    watch.observe(node)
    return () => watch.disconnect()
  }, [])

  const geometry = useMemo(() => {
    if (points.length < 2) return null
    const now = Date.now()
    const series = [...points, [Math.max(now, points[points.length - 1][0]), points[points.length - 1][1]] as [number, number]]
    const t0 = series[0][0]
    const t1 = series[series.length - 1][0]
    const values = series.map(p => p[1])
    let lo = stars ? 0 : Math.min(0, ...values)
    let hi = stars ? 5 : Math.max(0, ...values)
    if (hi === lo) hi = lo + 1
    const plotW = W - PAD.left - PAD.right
    const x = (ts: number) => PAD.left + ((ts - t0) / Math.max(t1 - t0, 1)) * plotW
    const y = (v: number) => PAD.top + (1 - (v - lo) / (hi - lo)) * (bottom - PAD.top)
    const path = curve(series.map(([ts, v]) => [x(ts), y(v)] as [number, number]))

    const size = BUCKETS.find(b => (t1 - t0) / b <= plotW / 5) ?? BUCKETS[BUCKETS.length - 1]
    const count = Math.max(1, Math.ceil((t1 - t0) / size))
    const gains = new Array<number>(count).fill(0)
    const losses = new Array<number>(count).fill(0)
    if (withBars) {
      for (let i = 1; i < points.length; i++) {
        const delta = points[i][1] - points[i - 1][1]
        const k = Math.min(count - 1, Math.floor((points[i][0] - t0) / size))
        if (delta > 0) gains[k] += delta
        else losses[k] -= delta
      }
    }
    const topGain = Math.max(0, ...gains)
    const topLoss = Math.max(0, ...losses)
    const stripZero = STRIP.top + ((STRIP.bottom - STRIP.top) * topGain) / Math.max(topGain + topLoss, 1)
    const barH = (v: number) => ((STRIP.bottom - STRIP.top) * v) / Math.max(topGain + topLoss, 1)

    const ticks = monthTicks(t0, t1, Math.floor(plotW / 80))
    return { series, x, y, lo, hi, path, t0, t1, size, count, gains, losses, topGain, topLoss, stripZero, barH, ticks }
  }, [points, stars, W, withBars, bottom, STRIP])

  if (!geometry) return null
  const { series, x, y, lo, hi, path, t0, t1, size, count, gains, losses, topGain, topLoss, stripZero, barH, ticks } = geometry
  const current = series[series.length - 1][1]

  const label = (caption ?? (value => t('articles.rating.trend', { value })))(show(current, stars))

  const onMove = (e: React.PointerEvent<SVGSVGElement>) => {
    const rect = box.current!.getBoundingClientRect()
    const at = ((e.clientX - rect.left) / rect.width) * W
    let found = 0
    for (let i = 0; i < series.length; i++) {
      if (x(series[i][0]) <= at) found = i
    }
    setHover(found)
    setPointer(t0 + ((at - PAD.left) / (W - PAD.left - PAD.right)) * (t1 - t0))
  }

  const bucketOf = (ts: number) => Math.min(count - 1, Math.max(0, Math.floor((ts - t0) / size)))
  const hoverBucket = hover !== null && pointer !== null && withBars ? bucketOf(pointer) : null
  const bucketX = (k: number) => x(t0 + k * size)
  const bucketEnd = (k: number) => x(Math.min(t1, t0 + (k + 1) * size))
  const area = `${path} L${x(t1)},${y(0)} L${x(t0)},${y(0)} Z`
  const gridBottom = withBars ? STRIP.bottom : bottom

  return (
    <Styles className="w-rating-trend" $wide={wide}>
      <figcaption>{label}</figcaption>
      <div className="w-trend-plot">
        <svg
          ref={box}
          viewBox={`0 0 ${W} ${H}`}
          style={{ height: H }}
          role="img"
          aria-label={label}
          onPointerMove={onMove}
          onPointerDown={onMove}
          onPointerLeave={e => {
            if (e.pointerType !== 'mouse') return
            setHover(null)
            setPointer(null)
          }}
        >
          {withBars && (
            <defs>
              <linearGradient id={fillId} x1="0" x2="0" y1="0" y2="1">
                <stop offset="0" stopColor="currentColor" stopOpacity={0.16} />
                <stop offset="1" stopColor="currentColor" stopOpacity={0.02} />
              </linearGradient>
            </defs>
          )}
          {withBars &&
            ticks.map(ts => <line key={ts} x1={x(ts)} x2={x(ts)} y1={PAD.top} y2={gridBottom} stroke="currentColor" strokeOpacity={0.08} />)}
          {hoverBucket !== null && (
            <rect
              x={bucketX(hoverBucket)}
              y={PAD.top}
              width={Math.max(1, bucketEnd(hoverBucket) - bucketX(hoverBucket))}
              height={gridBottom - PAD.top}
              fill="currentColor"
              fillOpacity={0.06}
            />
          )}
          {withBars && <path d={area} fill={`url(#${fillId})`} stroke="none" />}
          {!stars && <line x1={PAD.left} x2={W - PAD.right} y1={y(0)} y2={y(0)} stroke="currentColor" strokeOpacity={0.25} strokeDasharray="3 3" />}
          <path d={path} fill="none" stroke="currentColor" strokeWidth={2} strokeLinejoin="round" />
          <text className="w-trend-axis" x={W - PAD.right + 6} y={y(hi) + 4}>
            {show(hi, stars)}
          </text>
          <text className="w-trend-axis" x={W - PAD.right + 6} y={y(lo) + 4}>
            {show(lo, stars)}
          </text>
          {withBars && (
            <>
              <line x1={PAD.left} x2={W - PAD.right} y1={stripZero} y2={stripZero} stroke="currentColor" strokeOpacity={0.25} />
              {gains.map((g, k) => {
                const left = bucketX(k)
                const width = bucketEnd(k) - left
                const gap = width > 4 ? 1 : 0
                return (
                  <React.Fragment key={k}>
                    {g > 0 && <rect x={left + gap / 2} y={stripZero - barH(g)} width={Math.max(1, width - gap)} height={barH(g)} fill={GAIN} />}
                    {losses[k] > 0 && <rect x={left + gap / 2} y={stripZero} width={Math.max(1, width - gap)} height={barH(losses[k])} fill={LOSS} />}
                  </React.Fragment>
                )
              })}
              {topGain > 0 && (
                <text className="w-trend-axis" x={W - PAD.right + 6} y={STRIP.top + 8}>
                  +{topGain}
                </text>
              )}
              {topLoss > 0 && (
                <text className="w-trend-axis" x={W - PAD.right + 6} y={STRIP.bottom}>
                  -{topLoss}
                </text>
              )}
            </>
          )}
          {withBars && ticks.length > 0 ? (
            ticks.map(ts => (
              <text key={ts} className="w-trend-axis" x={x(ts)} y={H - 4} textAnchor="middle">
                {formatDate(new Date(ts), '%Y.%m')}
              </text>
            ))
          ) : (
            <>
              <text className="w-trend-axis" x={PAD.left} y={H - 4}>
                {formatDate(new Date(t0))}
              </text>
              <text className="w-trend-axis" x={W - PAD.right} y={H - 4} textAnchor="end">
                {formatDate(new Date(t1))}
              </text>
            </>
          )}
          {hover !== null && (
            <>
              <line x1={x(series[hover][0])} x2={x(series[hover][0])} y1={PAD.top} y2={bottom} stroke="currentColor" strokeOpacity={0.35} />
              <circle cx={x(series[hover][0])} cy={y(series[hover][1])} r={4} fill="currentColor" stroke="Canvas" strokeWidth={2} />
            </>
          )}
        </svg>
        {hover !== null && (
          <div className="w-trend-tip" style={{ left: `${(x(series[hover][0]) / W) * 100}%` }}>
            <strong>{show(series[hover][1], stars)}</strong> <span>{formatDate(new Date(series[hover][0]))}</span>
            {hoverBucket !== null && (
              <span className="w-trend-delta">
                <i style={{ background: GAIN }} />+{gains[hoverBucket]}
                <i style={{ background: LOSS }} />-{losses[hoverBucket]}
              </span>
            )}
          </div>
        )}
      </div>
    </Styles>
  )
}

export default RatingTrend
